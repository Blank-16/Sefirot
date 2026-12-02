package semantic

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"sefirot/internal/database"
)

const (
	defaultOllamaURL   = "http://127.0.0.1:11434"
	defaultEmbedModel  = "nomic-embed-text"
	defaultBaseBackoff = 5 * time.Second
	defaultMaxBackoff  = 5 * time.Minute
	defaultIdleWait    = 60 * time.Second
	defaultAvailTTL    = 60 * time.Second
	maxEmbedInputBytes = 12000
)

// EmbeddingService provides optional local semantic retrieval through Ollama.
// Only loopback endpoints are accepted unless SEFIROT_ALLOW_OLLAMA_HOST=1 is set.
type EmbeddingService struct {
	db          *database.Database
	base        string
	model       string
	client      *http.Client
	dirty       chan struct{}
	baseBackoff time.Duration
	maxBackoff  time.Duration
	idleWait    time.Duration
	availTTL    time.Duration

	mu           sync.Mutex
	availOK      bool
	availAt      time.Time
	cacheValid   bool
	cacheGen     uint64
	cacheModel   string
	cacheCount   int
	cacheDigest  uint64
	cacheEntries []cachedVector

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

type cachedVector struct {
	path    string
	title   string
	summary string
	vec     []float32
}

type ollamaEmbedRequest struct {
	Model string `json:"model"`
	Input any    `json:"input"`
}
type ollamaEmbedResponse struct {
	Embeddings [][]float64 `json:"embeddings"`
	Error      string      `json:"error"`
}
type ollamaTagsResponse struct {
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

type SemanticResult struct {
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	Similarity float64 `json:"similarity"`
}

func envWithLegacy(primary, legacy string) string {
	if value := strings.TrimSpace(os.Getenv(primary)); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv(legacy))
}

func resolveOllamaURL(raw string, allowHost bool) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return defaultOllamaURL, true
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return defaultOllamaURL, false
	}
	scheme := strings.ToLower(u.Scheme)
	if allowHost {
		if scheme != "http" && scheme != "https" {
			return defaultOllamaURL, false
		}
		return trimmed, true
	}
	if scheme != "http" {
		return defaultOllamaURL, false
	}
	host := u.Hostname()
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return defaultOllamaURL, false
		}
	}
	return trimmed, true
}

func NewEmbeddingService(db *database.Database) *EmbeddingService {
	rawURL := envWithLegacy("SEFIROT_OLLAMA_URL", "HTML_VAULT_OLLAMA_URL")
	allowHost := strings.TrimSpace(os.Getenv("SEFIROT_ALLOW_OLLAMA_HOST")) == "1"
	base, ok := resolveOllamaURL(rawURL, allowHost)
	if !ok {
		log.Printf("semantic: ignoring invalid SEFIROT_OLLAMA_URL %q; falling back to %s (set SEFIROT_ALLOW_OLLAMA_HOST=1 for non-loopback hosts)", rawURL, defaultOllamaURL)
	}
	model := envWithLegacy("SEFIROT_EMBED_MODEL", "HTML_VAULT_EMBED_MODEL")
	if model == "" {
		model = defaultEmbedModel
	}
	client := &http.Client{
		Timeout: 35 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &EmbeddingService{
		db:          db,
		base:        base,
		model:       model,
		client:      client,
		dirty:       make(chan struct{}, 1),
		baseBackoff: defaultBaseBackoff,
		maxBackoff:  defaultMaxBackoff,
		idleWait:    defaultIdleWait,
		availTTL:    defaultAvailTTL,
	}
}

// Notify wakes the background embedding worker when notes change.
func (s *EmbeddingService) Notify() {
	if s.dirty == nil {
		return
	}
	select {
	case s.dirty <- struct{}{}:
	default:
	}
}

// Invalidate clears the in-memory normalized vector cache.
func (s *EmbeddingService) Invalidate() {
	s.mu.Lock()
	s.cacheGen++
	s.cacheValid = false
	s.cacheEntries = nil
	s.cacheCount = 0
	s.cacheDigest = 0
	s.mu.Unlock()
}

func (s *EmbeddingService) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		backoff := s.baseBackoff
		if backoff <= 0 {
			backoff = defaultBaseBackoff
		}
		maxBackoff := s.maxBackoff
		if maxBackoff < backoff {
			maxBackoff = defaultMaxBackoff
		}
		idleWait := s.idleWait
		if idleWait <= 0 {
			idleWait = defaultIdleWait
		}
		for {
			const batchLimit = 8
			n, err := s.indexBatch(ctx, batchLimit)
			if ctx.Err() != nil {
				return
			}
			var wait time.Duration
			ignoreDirty := false
			switch {
			case errors.Is(err, errOllamaUnavailable):
				wait = backoff
				backoff *= 2
				if backoff > maxBackoff {
					backoff = maxBackoff
				}
				ignoreDirty = true
			case err != nil:
				log.Printf("semantic indexing: %v", err)
				wait = backoff
				backoff *= 2
				if backoff > maxBackoff {
					backoff = maxBackoff
				}
				ignoreDirty = true
			case n >= batchLimit:
				backoff = s.baseBackoff
				if backoff <= 0 {
					backoff = defaultBaseBackoff
				}
				continue
			default:
				backoff = s.baseBackoff
				if backoff <= 0 {
					backoff = defaultBaseBackoff
				}
				wait = idleWait
			}
			timer := time.NewTimer(wait)
			if ignoreDirty {
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			} else {
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-s.dirty:
					timer.Stop()
				case <-timer.C:
				}
			}
		}
	}()
}

func (s *EmbeddingService) Close() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

var errOllamaUnavailable = errors.New("Ollama is unavailable or the configured embedding model is not installed")

func (s *EmbeddingService) setAvailability(ok bool) {
	s.mu.Lock()
	s.availOK = ok
	if ok {
		s.availAt = time.Now()
	} else {
		s.availAt = time.Time{}
	}
	s.mu.Unlock()
}

func (s *EmbeddingService) ensureModelAvailable(ctx context.Context) (bool, error) {
	ttl := s.availTTL
	if ttl <= 0 {
		ttl = defaultAvailTTL
	}
	s.mu.Lock()
	if s.availOK && time.Since(s.availAt) < ttl {
		s.mu.Unlock()
		return true, nil
	}
	s.mu.Unlock()
	return s.modelAvailable(ctx)
}

func (s *EmbeddingService) modelAvailable(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/api/tags", nil)
	if err != nil {
		s.setAvailability(false)
		return false, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.setAvailability(false)
		return false, errOllamaUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.setAvailability(false)
		return false, errOllamaUnavailable
	}
	var tags ollamaTagsResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&tags); err != nil {
		s.setAvailability(false)
		return false, err
	}
	for _, m := range tags.Models {
		if m.Name == s.model || strings.HasPrefix(m.Name, s.model+":") {
			s.setAvailability(true)
			return true, nil
		}
	}
	s.setAvailability(false)
	return false, errOllamaUnavailable
}

func (s *EmbeddingService) embed(ctx context.Context, input string) ([]float64, error) {
	vectors, err := s.embedBatch(ctx, []string{input})
	if err != nil {
		return nil, err
	}
	if len(vectors) == 0 {
		return nil, errors.New("Ollama returned an empty embedding")
	}
	return vectors[0], nil
}

func (s *EmbeddingService) embedBatch(ctx context.Context, inputs []string) ([][]float64, error) {
	body, err := json.Marshal(ollamaEmbedRequest{Model: s.model, Input: inputs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		s.setAvailability(false)
		return nil, errOllamaUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		s.setAvailability(false)
	}
	if resp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Ollama embedding request failed (%s): %s", resp.Status, strings.TrimSpace(string(payload)))
	}
	var result ollamaEmbedResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&result); err != nil {
		return nil, err
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	if len(result.Embeddings) != len(inputs) {
		return nil, fmt.Errorf("Ollama returned %d embeddings for %d inputs", len(result.Embeddings), len(inputs))
	}
	for _, v := range result.Embeddings {
		if len(v) == 0 {
			return nil, errors.New("Ollama returned an empty embedding")
		}
	}
	return result.Embeddings, nil
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func (s *EmbeddingService) indexBatch(ctx context.Context, limit int) (int, error) {
	docs, err := s.db.PendingEmbeddings(ctx, s.model, limit)
	if err != nil {
		return 0, err
	}
	if len(docs) == 0 {
		return 0, nil
	}
	available, err := s.ensureModelAvailable(ctx)
	if err != nil || !available {
		return 0, errOllamaUnavailable
	}
	inputs := make([]string, len(docs))
	for i, doc := range docs {
		inputs[i] = truncateUTF8(doc.Title+"\n"+doc.Summary+"\n"+doc.PlainText, maxEmbedInputBytes)
	}
	vectors, err := s.embedBatch(ctx, inputs)
	if err != nil {
		return 0, err
	}
	records := make([]database.EmbeddingRecord, 0, len(docs))
	for i, doc := range docs {
		if len(vectors[i]) == 0 {
			return 0, errors.New("Ollama returned an empty embedding")
		}
		vec32 := make([]float32, len(vectors[i]))
		for j, v := range vectors[i] {
			vec32[j] = float32(v)
		}
		records = append(records, database.EmbeddingRecord{
			Path:        doc.Path,
			Model:       s.model,
			ContentHash: doc.ContentHash,
			Vector:      vec32,
		})
	}
	if err := s.db.StoreEmbeddingBatch(ctx, records); err != nil {
		return 0, err
	}
	s.Invalidate()
	return len(records), nil
}

func (s *EmbeddingService) Status(ctx context.Context) map[string]any {
	available, err := s.modelAvailable(ctx)
	var errs []string
	if err != nil {
		errs = append(errs, err.Error())
	}
	var indexed, pending int
	if qerr := s.db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM embeddings WHERE model=?`, s.model).Scan(&indexed); qerr != nil {
		errs = append(errs, fmt.Sprintf("count indexed embeddings: %v", qerr))
	}
	if qerr := s.db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes n LEFT JOIN embeddings e ON e.path=n.path AND e.model=? AND e.content_hash=n.content_hash WHERE e.path IS NULL`, s.model).Scan(&pending); qerr != nil {
		errs = append(errs, fmt.Sprintf("count pending embeddings: %v", qerr))
	}
	return map[string]any{
		"enabled":  available,
		"provider": "ollama-local",
		"model":    s.model,
		"indexed":  indexed,
		"pending":  pending,
		"error":    strings.Join(errs, "; "),
	}
}

func (s *EmbeddingService) embeddingsFingerprint(ctx context.Context) (int, uint64, error) {
	rows, err := s.db.Reader.QueryContext(ctx, `SELECT n.path, e.content_hash, e.updated_at, LENGTH(e.vector_blob), LENGTH(e.vector_json) FROM embeddings e JOIN notes n ON n.path=e.path WHERE e.model=? AND e.content_hash=n.content_hash ORDER BY n.path`, s.model)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	h := fnv.New64a()
	count := 0
	for rows.Next() {
		var p, hash, updatedAt string
		var blobLen, jsonLen int
		if err := rows.Scan(&p, &hash, &updatedAt, &blobLen, &jsonLen); err != nil {
			return 0, 0, err
		}
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00%d\n", p, hash, updatedAt, blobLen, jsonLen)
		count++
	}
	return count, h.Sum64(), rows.Err()
}

func (s *EmbeddingService) loadCachedVectors(ctx context.Context) ([]cachedVector, error) {
	count, digest, err := s.embeddingsFingerprint(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	gen := s.cacheGen
	if s.cacheValid && s.cacheModel == s.model && s.cacheCount == count && s.cacheDigest == digest {
		entries := s.cacheEntries
		s.mu.Unlock()
		return entries, nil
	}
	s.mu.Unlock()

	items, err := s.db.LoadFloat32Embeddings(ctx, s.model)
	if err != nil {
		return nil, err
	}
	entries := make([]cachedVector, 0, len(items))
	for _, item := range items {
		norm := normalizeFloat32Slice(item.Vector)
		if len(norm) == 0 {
			continue
		}
		entries = append(entries, cachedVector{
			path:    item.Path,
			title:   item.Title,
			summary: item.Summary,
			vec:     norm,
		})
	}
	s.mu.Lock()
	if s.cacheGen == gen {
		s.cacheValid = true
		s.cacheModel = s.model
		s.cacheCount = count
		s.cacheDigest = digest
		s.cacheEntries = entries
	}
	s.mu.Unlock()
	return entries, nil
}

type resultMinHeap []SemanticResult

func (h resultMinHeap) Len() int           { return len(h) }
func (h resultMinHeap) Less(i, j int) bool { return h[i].Similarity < h[j].Similarity }
func (h resultMinHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *resultMinHeap) Push(x any)        { *h = append(*h, x.(SemanticResult)) }
func (h *resultMinHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func selectTopK(queryVec []float32, items []cachedVector, limit int) []SemanticResult {
	if limit < 1 || limit > 50 {
		limit = 20
	}
	if len(queryVec) == 0 || len(items) == 0 {
		return []SemanticResult{}
	}
	var h resultMinHeap
	for _, item := range items {
		sim := float64(dotFloat32(queryVec, item.vec))
		if sim <= 0 {
			continue
		}
		cand := SemanticResult{Path: item.path, Title: item.title, Summary: item.summary, Similarity: sim}
		if len(h) < limit {
			heap.Push(&h, cand)
		} else if sim > h[0].Similarity {
			h[0] = cand
			heap.Fix(&h, 0)
		}
	}
	results := make([]SemanticResult, len(h))
	for i := len(h) - 1; i >= 0; i-- {
		results[i] = heap.Pop(&h).(SemanticResult)
	}
	return results
}

func (s *EmbeddingService) Search(ctx context.Context, query string, limit int) ([]SemanticResult, error) {
	available, err := s.ensureModelAvailable(ctx)
	if err != nil || !available {
		return nil, errOllamaUnavailable
	}
	queryVector, err := s.embed(ctx, query)
	if err != nil {
		return nil, err
	}
	items, err := s.loadCachedVectors(ctx)
	if err != nil {
		return nil, err
	}
	return selectTopK(normalizeFloat32(queryVector), items, limit), nil
}

func normalizeFloat32Slice(v []float32) []float32 {
	if len(v) == 0 {
		return nil
	}
	var sum float64
	for _, x := range v {
		fx := float64(x)
		sum += fx * fx
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil
	}
	inv := 1.0 / math.Sqrt(sum)
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) * inv)
	}
	return out
}

func normalizeFloat32(v []float64) []float32 {
	if len(v) == 0 {
		return nil
	}
	var sum float64
	for _, x := range v {
		sum += x * x
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil
	}
	inv := 1.0 / math.Sqrt(sum)
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(x * inv)
	}
	return out
}

func dotFloat32(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot float32
	for i := range a {
		dot += a[i] * b[i]
	}
	return dot
}

func cosineSimilarity(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, aa, bb float64
	for i := range a {
		dot += a[i] * b[i]
		aa += a[i] * a[i]
		bb += b[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / (math.Sqrt(aa) * math.Sqrt(bb))
}

func (s *EmbeddingService) Model() string { return s.model }
