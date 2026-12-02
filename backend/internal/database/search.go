package database

import (
	"context"
	"database/sql"
	"sefirot/internal/mathsearch"
	"sort"
	"strings"
	"unicode"
)

func splitQuotedTerms(raw string) []string {
	var terms []string
	var b strings.Builder
	quoted := false
	flush := func() {
		if b.Len() > 0 {
			terms = append(terms, b.String())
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
	return terms
}

func buildFTSQuery(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", false
	}
	terms := splitQuotedTerms(raw)
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		if strings.HasPrefix(term, `"`) {
			inner := strings.TrimSpace(strings.Trim(term, `"`))
			if inner != "" && strings.Trim(inner, `\`) != "" {
				quoted = append(quoted, `"`+strings.ReplaceAll(inner, `"`, `""`)+`"`)
			}
			continue
		}
		expanded := strings.TrimSpace(mathsearch.ExpandTerm(term))
		if expanded == "" || strings.Trim(expanded, `\`) == "" {
			continue
		}
		expanded = strings.ReplaceAll(expanded, `"`, `""`)
		quoted = append(quoted, `"`+expanded+`"*`)
	}
	return strings.Join(quoted, " AND "), true
}

func escapeLike(raw string) string {
	raw = strings.ReplaceAll(raw, `\`, `\\`)
	raw = strings.ReplaceAll(raw, `%`, `\%`)
	raw = strings.ReplaceAll(raw, `_`, `\_`)
	return raw
}

func makePlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (d *Database) Search(ctx context.Context, query string) ([]SearchResult, error) {
	return d.SearchFiltered(ctx, query, "", "", "")
}

func (d *Database) SearchFiltered(ctx context.Context, query, tag, docType, folder string) ([]SearchResult, error) {
	matchExpr, hasQuery := buildFTSQuery(query)
	if hasQuery && matchExpr == "" {
		return []SearchResult{}, nil
	}
	where := []string{"1=1"}
	args := []any{}
	if matchExpr != "" {
		where = append(where, "notes_fts MATCH ?")
		args = append(args, matchExpr)
	}
	if tag = strings.ToLower(strings.TrimSpace(tag)); tag != "" {
		where = append(where, "EXISTS(SELECT 1 FROM note_tags t WHERE t.path=n.path AND t.tag=?)")
		args = append(args, tag)
	}
	if docType = strings.ToLower(strings.TrimSpace(docType)); docType != "" {
		where = append(where, "n.doc_type=?")
		args = append(args, docType)
	}
	if folder = strings.Trim(folder, "/"); folder != "" {
		where = append(where, "(n.path LIKE ? ESCAPE '\\')")
		args = append(args, escapeLike(folder)+"/%")
	}
	selectSnippet := `snippet(notes_fts,-1,'<mark>','</mark>','…',24)`
	from := `notes n JOIN notes_fts ON notes_fts.rowid=n.id`
	order := `bm25(notes_fts,6.0,1.0,0.5,3.0,3.0,2.0,2.5)`
	if matchExpr == "" {
		selectSnippet = `substr(n.plain_text,1,180)`
		from = `notes n`
		order = `n.updated_at DESC`
	}
	querySQL := `SELECT n.path,n.title,` + selectSnippet + `,n.updated_at FROM ` + from + ` WHERE ` + strings.Join(where, " AND ") + ` ORDER BY ` + order + ` LIMIT 50`
	rows, err := d.Reader.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchResult{}
	for rows.Next() {
		var v SearchResult
		if err := rows.Scan(&v.Path, &v.Title, &v.Snippet, &v.Updated); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *Database) Backlinks(ctx context.Context, notePath string) ([]Backlink, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	idx, err := d.LinkIndex(ctx)
	if err != nil {
		return nil, err
	}
	candidates := idx.resolvingSlugs(notePath)
	if len(candidates) == 0 {
		return []Backlink{}, nil
	}
	const chunkSize = 500
	if len(candidates) <= chunkSize {
		args := make([]any, 0, len(candidates)+1)
		for _, slug := range candidates {
			args = append(args, slug)
		}
		args = append(args, notePath)
		querySQL := `SELECT DISTINCT l.source_path, n.title FROM links l JOIN notes n ON n.path=l.source_path WHERE l.target_slug IN (` + makePlaceholders(len(candidates)) + `) AND l.source_path <> ? ORDER BY n.title COLLATE NOCASE, l.source_path`
		rows, err := d.Reader.QueryContext(ctx, querySQL, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []Backlink{}
		for rows.Next() {
			var bl Backlink
			if err := rows.Scan(&bl.Path, &bl.Title); err != nil {
				return nil, err
			}
			out = append(out, bl)
		}
		return out, rows.Err()
	}
	tx, err := d.Reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	out := []Backlink{}
	for start := 0; start < len(candidates); start += chunkSize {
		end := start + chunkSize
		if end > len(candidates) {
			end = len(candidates)
		}
		chunk := candidates[start:end]
		args := make([]any, 0, len(chunk)+1)
		for _, slug := range chunk {
			args = append(args, slug)
		}
		args = append(args, notePath)
		querySQL := `SELECT DISTINCT l.source_path, n.title FROM links l JOIN notes n ON n.path=l.source_path WHERE l.target_slug IN (` + makePlaceholders(len(chunk)) + `) AND l.source_path <> ?`
		rows, err := tx.QueryContext(ctx, querySQL, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var bl Backlink
			if err := rows.Scan(&bl.Path, &bl.Title); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if !seen[bl.Path] {
				seen[bl.Path] = true
				out = append(out, bl)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		li := strings.ToLower(out[i].Title)
		lj := strings.ToLower(out[j].Title)
		if li != lj {
			return li < lj
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

func (d *Database) Titles(ctx context.Context) (map[string]string, error) {
	rows, err := d.Reader.QueryContext(ctx, `SELECT path,title FROM notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var p, t string
		if err := rows.Scan(&p, &t); err != nil {
			return nil, err
		}
		out[p] = t
	}
	return out, rows.Err()
}
