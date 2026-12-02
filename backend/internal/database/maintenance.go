package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

type NoteDetails struct {
	Description   string            `json:"description"`
	Summary       string            `json:"summary"`
	SummaryShort  string            `json:"summaryShort"`
	SummaryDetail string            `json:"summaryDetail"`
	Headings      []DocumentHeading `json:"headings"`
	DocType       string            `json:"type"`
	Tags          []string          `json:"tags"`
	ContentHash   string            `json:"contentHash"`
	UpdatedAt     string            `json:"updatedAt"`
}

func (d *Database) Details(ctx context.Context, notePath string) (NoteDetails, error) {
	var out NoteDetails
	var tags, headings string
	err := d.Reader.QueryRowContext(ctx, `SELECT description,summary,summary_short,summary_detail,headings_json,doc_type,tags_json,content_hash,updated_at FROM notes WHERE path=?`, notePath).Scan(&out.Description, &out.Summary, &out.SummaryShort, &out.SummaryDetail, &headings, &out.DocType, &tags, &out.ContentHash, &out.UpdatedAt)
	if err != nil {
		return out, err
	}
	if tags != "" {
		if err := json.Unmarshal([]byte(tags), &out.Tags); err != nil {
			return out, fmt.Errorf("decode tags for %s: %w", notePath, err)
		}
	}
	if headings != "" {
		if err := json.Unmarshal([]byte(headings), &out.Headings); err != nil {
			return out, fmt.Errorf("decode headings for %s: %w", notePath, err)
		}
	}
	return out, nil
}

func (d *Database) HasHash(ctx context.Context, notePath, hash string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var existing string
	err := d.Reader.QueryRowContext(ctx, `SELECT content_hash FROM notes WHERE path=?`, notePath).Scan(&existing)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return existing == hash, nil
}

func (d *Database) NoteStats(ctx context.Context) (map[string]NoteStat, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT path, content_hash, file_size, mtime_ns FROM notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]NoteStat{}
	for rows.Next() {
		var p string
		var st NoteStat
		if err := rows.Scan(&p, &st.ContentHash, &st.FileSize, &st.MtimeNs); err != nil {
			return nil, err
		}
		out[p] = st
	}
	return out, rows.Err()
}

func (d *Database) PruneMissing(ctx context.Context, existing map[string]struct{}) error {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT path FROM notes`)
	if err != nil {
		return err
	}
	var missing []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			_ = rows.Close()
			return err
		}
		if _, ok := existing[p]; !ok {
			missing = append(missing, p)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range missing {
		if err := deleteNoteTx(ctx, tx, p); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.invalidateLinkIndex()
	return nil
}

func (d *Database) Close() {
	if d.Writer != nil {
		_, _ = d.Writer.Exec(`PRAGMA optimize`)
	}
	if d.Reader != nil {
		_ = d.Reader.Close()
	}
	if d.Writer != nil {
		_, _ = d.Writer.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		_ = d.Writer.Close()
	}
}

func normalizeSlug(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, `\`, `/`))
	if s == "" {
		return ""
	}
	if strings.EqualFold(path.Ext(s), ".html") {
		s = strings.TrimSuffix(s, path.Ext(s))
	}
	if s == "" {
		return ""
	}
	return strings.ToLower(path.Clean(s))
}
