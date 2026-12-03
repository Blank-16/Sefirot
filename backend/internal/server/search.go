package server

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"sefirot/internal/database"
	"sefirot/internal/semantic"
)

type searchFilters struct {
	query   string
	tags    []string
	docType string
	folder  string
}

func (f searchFilters) empty() bool {
	return f.query == "" && len(f.tags) == 0 && f.docType == "" && f.folder == ""
}

func parseSearchFilters(raw string) searchFilters {
	var terms []string
	var b strings.Builder
	quoted := false
	parts := []string{}
	flush := func() {
		if b.Len() > 0 {
			parts = append(parts, b.String())
			b.Reset()
		}
	}
	for _, r := range strings.TrimSpace(raw) {
		if r == '"' {
			quoted = !quoted
			b.WriteRune(r)
			continue
		}
		if unicode.IsSpace(r) && !quoted {
			flush()
		} else {
			b.WriteRune(r)
		}
	}
	flush()
	seenTags := map[string]bool{}
	var f searchFilters
	for _, part := range parts {
		switch {
		case strings.HasPrefix(part, "tag:"):
			t := strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimPrefix(part, "tag:"), `"`)))
			if t != "" && !seenTags[t] {
				seenTags[t] = true
				f.tags = append(f.tags, t)
			}
		case strings.HasPrefix(part, "type:"):
			f.docType = strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimPrefix(part, "type:"), `"`)))
		case strings.HasPrefix(part, "folder:"):
			f.folder = strings.Trim(strings.TrimSpace(strings.Trim(strings.TrimPrefix(part, "folder:"), `"`)), "/")
		default:
			terms = append(terms, part)
		}
	}
	f.query = strings.Join(terms, " ")
	return f
}

func escapeLikePattern(raw string) string {
	raw = strings.ReplaceAll(raw, `\`, `\\`)
	raw = strings.ReplaceAll(raw, `%`, `\%`)
	raw = strings.ReplaceAll(raw, `_`, `\_`)
	return raw
}

func (a *App) matchingFilterPaths(ctx context.Context, f searchFilters) (map[string]struct{}, error) {
	where := []string{"1=1"}
	args := []any{}
	for _, tag := range f.tags {
		where = append(where, "EXISTS(SELECT 1 FROM note_tags t WHERE t.path=n.path AND t.tag=?)")
		args = append(args, tag)
	}
	if f.docType != "" {
		where = append(where, "n.doc_type=?")
		args = append(args, f.docType)
	}
	if f.folder != "" {
		where = append(where, "n.path LIKE ? ESCAPE '\\'")
		args = append(args, escapeLikePattern(f.folder)+"/%")
	}
	q := `SELECT n.path FROM notes n WHERE ` + strings.Join(where, " AND ")
	rows, err := a.db.Reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = struct{}{}
	}
	return out, rows.Err()
}

func (a *App) searchNotesWithFilters(ctx context.Context, f searchFilters) ([]database.SearchResult, error) {
	if len(f.tags) <= 1 {
		tag := ""
		if len(f.tags) == 1 {
			tag = f.tags[0]
		}
		return a.db.SearchFiltered(ctx, f.query, tag, f.docType, f.folder)
	}
	allowed, err := a.matchingFilterPaths(ctx, f)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return []database.SearchResult{}, nil
	}
	if f.query == "" {
		where := []string{"1=1"}
		args := []any{}
		for _, tag := range f.tags {
			where = append(where, "EXISTS(SELECT 1 FROM note_tags t WHERE t.path=n.path AND t.tag=?)")
			args = append(args, tag)
		}
		if f.docType != "" {
			where = append(where, "n.doc_type=?")
			args = append(args, f.docType)
		}
		if f.folder != "" {
			where = append(where, "n.path LIKE ? ESCAPE '\\'")
			args = append(args, escapeLikePattern(f.folder)+"/%")
		}
		q := `SELECT n.path,n.title,substr(n.plain_text,1,180),n.updated_at FROM notes n WHERE ` + strings.Join(where, " AND ") + ` ORDER BY n.updated_at DESC LIMIT 50`
		rows, err := a.db.Reader.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []database.SearchResult{}
		for rows.Next() {
			var v database.SearchResult
			if err := rows.Scan(&v.Path, &v.Title, &v.Snippet, &v.Updated); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, rows.Err()
	}
	base, err := a.db.SearchFiltered(ctx, f.query, f.tags[0], f.docType, f.folder)
	if err != nil {
		return nil, err
	}
	out := make([]database.SearchResult, 0, len(base))
	for _, item := range base {
		if _, ok := allowed[item.Path]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}

func (a *App) handleSearch(w http.ResponseWriter, r *http.Request) {
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = "notes"
	}
	rawQ := r.URL.Query().Get("q")
	f := parseSearchFilters(rawQ)

	switch scope {
	case "notes":
		if f.empty() {
			writeJSON(w, []database.SearchResult{})
			return
		}
		results, err := a.searchNotesWithFilters(r.Context(), f)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, results)
	case "research":
		if strings.TrimSpace(f.query) == "" {
			writeJSON(w, []database.ResearchPaper{})
			return
		}
		papers, err := a.db.SearchResearch(r.Context(), f.query, 20)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err)
			return
		}
		if papers == nil {
			papers = []database.ResearchPaper{}
		}
		writeJSON(w, papers)
	case "all":
		if f.empty() {
			writeJSON(w, map[string]any{"notes": []database.SearchResult{}, "research": []database.ResearchPaper{}})
			return
		}
		var (
			notes    = []database.SearchResult{}
			research = []database.ResearchPaper{}
			notesErr error
			resErr   error
			wg       sync.WaitGroup
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			notes, notesErr = a.searchNotesWithFilters(r.Context(), f)
		}()
		if strings.TrimSpace(f.query) != "" && len(f.tags) == 0 && f.docType == "" && f.folder == "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				research, resErr = a.db.SearchResearch(r.Context(), f.query, 20)
			}()
		}
		wg.Wait()
		if notesErr != nil {
			jsonError(w, http.StatusBadRequest, notesErr)
			return
		}
		if resErr != nil {
			research = []database.ResearchPaper{}
		}
		if notes == nil {
			notes = []database.SearchResult{}
		}
		if research == nil {
			research = []database.ResearchPaper{}
		}
		writeJSON(w, map[string]any{"notes": notes, "research": research})
	default:
		jsonError(w, http.StatusBadRequest, errors.New("scope must be notes, research, or all"))
	}
}

func (a *App) handleAISearch(w http.ResponseWriter, r *http.Request) {
	f := parseSearchFilters(r.URL.Query().Get("q"))
	if f.empty() {
		writeJSON(w, map[string]any{"query": f.query, "results": []database.SearchResult{}})
		return
	}
	results, err := a.searchNotesWithFilters(r.Context(), f)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]any{
		"protocol":    "html-vault-context-v1",
		"query":       f.query,
		"results":     results,
		"instruction": "Use snippets to shortlist notes. Fetch /api/ai/context for a selected note before opening full documents. Do not treat lexical matches as proof of semantic equivalence.",
	})
}

func (a *App) handleTags(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Reader.QueryContext(r.Context(), `SELECT tag,COUNT(*) FROM note_tags GROUP BY tag ORDER BY tag COLLATE NOCASE`)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	defer rows.Close()
	type tagCount struct {
		Tag   string `json:"tag"`
		Count int    `json:"count"`
	}
	out := []tagCount{}
	for rows.Next() {
		var v tagCount
		if err := rows.Scan(&v.Tag, &v.Count); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, out)
}

func (a *App) handleRecent(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Reader.QueryContext(r.Context(), `SELECT path,title,summary,updated_at FROM notes ORDER BY updated_at DESC LIMIT 12`)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	defer rows.Close()
	type item struct {
		Path      string `json:"path"`
		Title     string `json:"title"`
		Summary   string `json:"summary"`
		UpdatedAt string `json:"updatedAt"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.Path, &v.Title, &v.Summary, &v.UpdatedAt); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, out)
}

func (a *App) handleSemanticStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	writeJSON(w, a.embeddings.Status(ctx))
}

func (a *App) handleSemanticSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, []semantic.SemanticResult{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	results, err := a.embeddings.Search(ctx, q, 20)
	if err != nil {
		jsonError(w, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, map[string]any{"mode": "semantic", "model": a.embeddings.Model(), "results": results})
}

func (a *App) handleHybridSearch(w http.ResponseWriter, r *http.Request) {
	rawQ := strings.TrimSpace(r.URL.Query().Get("q"))
	f := parseSearchFilters(rawQ)
	if f.empty() {
		writeJSON(w, map[string]any{"mode": "hybrid", "results": []map[string]any{}, "lexicalAvailable": true, "semanticAvailable": false, "semanticNote": ""})
		return
	}

	var (
		lexical  []database.SearchResult
		lexErr   error
		semRes   []semantic.SemanticResult
		semErr   error
		allowed  map[string]struct{}
		allowErr error
		wg       sync.WaitGroup
	)
	hasFilters := len(f.tags) > 0 || f.docType != "" || f.folder != ""
	if hasFilters {
		allowed, allowErr = a.matchingFilterPaths(r.Context(), f)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		lexical, lexErr = a.searchNotesWithFilters(r.Context(), f)
	}()
	if f.query != "" && a.embeddings != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			semCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			semRes, semErr = a.embeddings.Search(semCtx, f.query, 50)
		}()
	}
	wg.Wait()

	type ranked struct {
		Path     string  `json:"path"`
		Title    string  `json:"title"`
		Snippet  string  `json:"snippet"`
		Score    float64 `json:"score"`
		Semantic float64 `json:"semanticSimilarity"`
	}
	byPath := map[string]*ranked{}
	for i, v := range lexical {
		x := byPath[v.Path]
		if x == nil {
			x = &ranked{Path: v.Path, Title: v.Title, Snippet: v.Snippet}
			byPath[v.Path] = x
		}
		x.Score += 1.0 / float64(60+i+1)
	}
	if allowErr == nil {
		for i, v := range semRes {
			if hasFilters {
				if _, ok := allowed[v.Path]; !ok {
					continue
				}
			}
			x := byPath[v.Path]
			if x == nil {
				x = &ranked{Path: v.Path, Title: v.Title, Snippet: v.Summary}
				byPath[v.Path] = x
			}
			x.Score += 1.0 / float64(60+i+1)
			x.Semantic = v.Similarity
		}
	}
	out := make([]ranked, 0, len(byPath))
	for _, v := range byPath {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > 30 {
		out = out[:30]
	}
	resp := map[string]any{
		"mode":              "hybrid",
		"results":           out,
		"lexicalAvailable":  lexErr == nil,
		"semanticAvailable": semErr == nil && f.query != "",
		"semanticNote":      errorString(semErr),
	}
	if strings.EqualFold(r.URL.Query().Get("scope"), "all") && f.query != "" && !hasFilters {
		research, rerr := a.db.SearchResearch(r.Context(), f.query, 15)
		if rerr == nil {
			if research == nil {
				research = []database.ResearchPaper{}
			}
			resp["research"] = research
		}
	}
	writeJSON(w, resp)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
