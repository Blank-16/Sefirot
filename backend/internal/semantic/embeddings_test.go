package semantic

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"sefirot/internal/database"
)

func TestCosineSimilarity(t *testing.T) {
	if got := cosineSimilarity([]float64{1, 0}, []float64{1, 0}); math.Abs(got-1) > 1e-9 {
		t.Fatalf("identical vectors = %v", got)
	}
	if got := cosineSimilarity([]float64{1, 0}, []float64{0, 1}); math.Abs(got) > 1e-9 {
		t.Fatalf("orthogonal vectors = %v", got)
	}
	if got := cosineSimilarity([]float64{1}, []float64{1, 2}); got != 0 {
		t.Fatalf("mismatched vectors = %v", got)
	}
	if got := cosineSimilarity([]float64{0, 0}, []float64{1, 1}); got != 0 {
		t.Fatalf("zero vector = %v", got)
	}
}

func TestResolveOllamaURL(t *testing.T) {
	cases := []struct {
		raw       string
		allowHost bool
		want      string
		wantOK    bool
	}{
		{"", false, defaultOllamaURL, true},
		{"http://127.0.0.1:11434/", false, "http://127.0.0.1:11434", true},
		{"http://localhost:11434", false, "http://localhost:11434", true},
		{"http://[::1]:11434", false, "http://[::1]:11434", true},
		{"http://example.com:11434", false, defaultOllamaURL, false},
		{"https://127.0.0.1:11434", false, defaultOllamaURL, false},
		{"http://127.0.0.1:11434/sub", false, defaultOllamaURL, false},
		{"http://user:pass@127.0.0.1:11434", false, defaultOllamaURL, false},
		{"http://host.docker.internal:11434", false, defaultOllamaURL, false},
		{"http://host.docker.internal:11434", true, "http://host.docker.internal:11434", true},
		{"https://ollama.internal:11434", true, "https://ollama.internal:11434", true},
		{"ftp://ollama.internal:11434", true, defaultOllamaURL, false},
	}
	for _, tc := range cases {
		got, ok := resolveOllamaURL(tc.raw, tc.allowHost)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("resolveOllamaURL(%q, %v) = (%q, %v), want (%q, %v)", tc.raw, tc.allowHost, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestNewEmbeddingServiceBlocksRedirects(t *testing.T) {
	var targetHit atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	t.Setenv("SEFIROT_OLLAMA_URL", redirector.URL)
	t.Setenv("SEFIROT_ALLOW_OLLAMA_HOST", "")
	svc := NewEmbeddingService(nil)
	ok, err := svc.modelAvailable(t.Context())
	if ok || err == nil {
		t.Fatalf("expected redirect to fail availability, got ok=%v err=%v", ok, err)
	}
	if targetHit.Load() {
		t.Fatal("redirect target must never be requested")
	}
}

func TestTruncateUTF8(t *testing.T) {
	s := "abéçΩ"
	got := truncateUTF8(s, 3)
	if got != "ab" {
		t.Fatalf("truncateUTF8(%q, 3) = %q, want %q", s, got, "ab")
	}
	if got := truncateUTF8(s, 4); got != "abé" {
		t.Fatalf("truncateUTF8(%q, 4) = %q, want %q", s, got, "abé")
	}
}

func openTestDB(t *testing.T) *database.Database {
	t.Helper()
	db, err := database.OpenDatabase(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestEmbeddingServiceCachesTagsAndNormalizedVectors(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, n := range []database.IndexedNote{
		{Path: "a.html", Title: "Alpha", PlainText: "alpha note", Summary: "alpha", ContentHash: "h1", ContentHTML: "<p>alpha</p>", UpdatedAt: "2026-01-01T00:00:00.000000000Z"},
		{Path: "b.html", Title: "Beta", PlainText: "beta note", Summary: "beta", ContentHash: "h2", ContentHTML: "<p>beta</p>", UpdatedAt: "2026-01-01T00:00:00.000000000Z"},
		{Path: "c.html", Title: "Gamma", PlainText: "gamma note", Summary: "gamma", ContentHash: "h3", ContentHTML: "<p>gamma</p>", UpdatedAt: "2026-01-01T00:00:00.000000000Z"},
	} {
		if err := db.Upsert(ctx, n); err != nil {
			t.Fatal(err)
		}
	}

	var tagsCalls, embedCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			tagsCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "nomic-embed-text:latest"}}})
		case "/api/embed":
			embedCalls.Add(1)
			var req ollamaEmbedRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch v := req.Input.(type) {
			case []any:
				vecs := make([][]float64, len(v))
				for i := range v {
					switch i {
					case 0:
						vecs[i] = []float64{3, 0}
					case 1:
						vecs[i] = []float64{2, 2}
					default:
						vecs[i] = []float64{0, 5}
					}
				}
				_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Embeddings: vecs})
			default:
				_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Embeddings: [][]float64{{1, 0}}})
			}
		}
	}))
	defer srv.Close()

	t.Setenv("SEFIROT_OLLAMA_URL", srv.URL)
	svc := NewEmbeddingService(db)
	if n, err := svc.indexBatch(ctx, 8); err != nil || n != 3 {
		t.Fatalf("indexBatch = (%d, %v), want (3, nil)", n, err)
	}
	res1, err := svc.Search(ctx, "alpha", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res1) != 2 || res1[0].Path != "a.html" || res1[1].Path != "b.html" {
		t.Fatalf("unexpected search results: %+v", res1)
	}
	res2, err := svc.Search(ctx, "alpha", 2)
	if err != nil || len(res2) != 2 || res2[0].Path != "a.html" {
		t.Fatalf("cached search failed: %+v %v", res2, err)
	}
	if tagsCalls.Load() != 1 {
		t.Fatalf("expected /api/tags to be called once, got %d", tagsCalls.Load())
	}
	if embedCalls.Load() != 3 {
		t.Fatalf("expected 3 embed calls, got %d", embedCalls.Load())
	}
	svc.Invalidate()
	if svc.cacheValid {
		t.Fatal("Invalidate must clear cacheValid")
	}

	// Replacing vectors for the same content_hash must invalidate the cache fingerprint.
	if _, err := svc.Search(ctx, "alpha", 1); err != nil {
		t.Fatal(err)
	}
	genBefore := svc.cacheGen
	if err := db.StoreEmbeddingBatch(ctx, []database.EmbeddingRecord{
		{Path: "a.html", Model: svc.model, ContentHash: "h1", Vector: []float32{0, 10}},
		{Path: "c.html", Model: svc.model, ContentHash: "h3", Vector: []float32{10, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	res3, err := svc.Search(ctx, "alpha", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res3) != 1 || res3[0].Path != "c.html" {
		t.Fatalf("expected updated vector for c.html to refresh cache, got %+v", res3)
	}
	svc.Invalidate()
	if svc.cacheGen <= genBefore {
		t.Fatal("Invalidate must bump cacheGen")
	}
}

func TestEmbeddingServiceConcurrentStartClose(t *testing.T) {
	db := openTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	t.Setenv("SEFIROT_OLLAMA_URL", srv.URL)
	svc := NewEmbeddingService(db)
	svc.baseBackoff = 100 * time.Millisecond
	svc.Start(context.Background())
	svc.Notify()
	svc.Close()
}

func TestEmbeddingServiceBackoffAndNotify(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.Upsert(ctx, database.IndexedNote{
		Path: "a.html", Title: "Alpha", PlainText: "body", Summary: "s", ContentHash: "h1", ContentHTML: "<p>body</p>", UpdatedAt: "2026-01-01T00:00:00.000000000Z",
	}); err != nil {
		t.Fatal(err)
	}

	var tagsCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tagsCalls.Add(1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	t.Setenv("SEFIROT_OLLAMA_URL", srv.URL)
	svc := NewEmbeddingService(db)
	svc.baseBackoff = 40 * time.Millisecond
	svc.maxBackoff = 400 * time.Millisecond
	svc.idleWait = 200 * time.Millisecond

	svc.Start(ctx)
	time.Sleep(15 * time.Millisecond)
	svc.Notify()
	svc.Notify()
	time.Sleep(100 * time.Millisecond)
	svc.Close()
	if calls := tagsCalls.Load(); calls > 3 {
		t.Fatalf("expected exponential backoff to suppress polling, got %d calls", calls)
	}
}

func TestStatusReportsDBErrors(t *testing.T) {
	db := openTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "nomic-embed-text"}}})
	}))
	defer srv.Close()

	t.Setenv("SEFIROT_OLLAMA_URL", srv.URL)
	svc := NewEmbeddingService(db)
	db.Close()
	st := svc.Status(context.Background())
	if errMsg, _ := st["error"].(string); errMsg == "" {
		t.Fatalf("expected DB COUNT errors to be surfaced in status, got %#v", st)
	}
}
