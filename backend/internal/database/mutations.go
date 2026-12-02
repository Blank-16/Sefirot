package database

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sefirot/internal/mathsearch"
	"sort"
	"strings"
	"time"
)

func joinHeadingsText(headings []DocumentHeading) string {
	if len(headings) == 0 {
		return ""
	}
	parts := make([]string, 0, len(headings))
	for _, h := range headings {
		if t := strings.TrimSpace(h.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

func compressRevisionHTML(html string) any {
	if len(html) < 256 {
		return html
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return html
	}
	if _, err := gw.Write([]byte(html)); err != nil {
		_ = gw.Close()
		return html
	}
	if err := gw.Close(); err != nil {
		return html
	}
	if buf.Len() < len(html) {
		return buf.Bytes()
	}
	return html
}

const maxRevisionBytes = 32 << 20

func decompressRevisionHTML(colType string, raw []byte) (string, error) {
	if colType == "blob" && len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return "", err
		}
		defer gr.Close()
		decoded, err := io.ReadAll(io.LimitReader(gr, maxRevisionBytes+1))
		if err != nil {
			return "", err
		}
		if len(decoded) > maxRevisionBytes {
			return "", fmt.Errorf("revision content exceeds maximum size of %d bytes", maxRevisionBytes)
		}
		return string(decoded), nil
	}
	return string(raw), nil
}

func isReindexRequiredTx(ctx context.Context, q execQuerier) (bool, error) {
	var v string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key='reindex_required'`).Scan(&v)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v == "1", nil
}

func (d *Database) Upsert(ctx context.Context, n IndexedNote) error {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	forceReindex, err := isReindexRequiredTx(ctx, tx)
	if err != nil {
		return err
	}
	changed, err := upsertNoteTx(ctx, tx, n, time.Now().UTC(), forceReindex)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if changed {
		d.invalidateLinkIndex()
	}
	return nil
}

func (d *Database) UpsertBatch(ctx context.Context, notes []IndexedNote) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(notes) == 0 {
		return nil
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	forceReindex, err := isReindexRequiredTx(ctx, tx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	anyChanged := false
	for _, n := range notes {
		changed, err := upsertNoteTx(ctx, tx, n, now, forceReindex)
		if err != nil {
			return fmt.Errorf("upsert %s: %w", n.Path, err)
		}
		if changed {
			anyChanged = true
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if anyChanged {
		d.invalidateLinkIndex()
	}
	return nil
}

func upsertNoteTx(ctx context.Context, tx *sql.Tx, n IndexedNote, now time.Time, forceReindex bool) (bool, error) {
	if n.DocType == "" {
		n.DocType = "note"
	}
	n.DocType = strings.ToLower(strings.TrimSpace(n.DocType))
	if n.Summary == "" {
		n.Summary = SummarizeDocument(n.PlainText)
	}
	if n.SummaryShort == "" {
		n.SummaryShort = SummarizeWords(n.Summary, 18)
	}
	if n.SummaryDetail == "" {
		n.SummaryDetail = SummarizeWords(n.PlainText, 120)
	}

	tagSet := map[string]bool{}
	cleanTags := make([]string, 0, len(n.Tags))
	for _, tag := range n.Tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag != "" && !tagSet[tag] {
			tagSet[tag] = true
			cleanTags = append(cleanTags, tag)
		}
	}
	sort.Strings(cleanTags)
	n.Tags = cleanTags

	if n.Headings == nil {
		n.Headings = []DocumentHeading{}
	}
	tagsJSON, err := json.Marshal(n.Tags)
	if err != nil {
		return false, err
	}
	headingsJSON, err := json.Marshal(n.Headings)
	if err != nil {
		return false, err
	}

	aliasSet := map[string]bool{}
	cleanAliases := make([]string, 0, len(n.Aliases))
	for _, alias := range n.Aliases {
		if slug := normalizeSlug(alias); slug != "" && slug != "." && !aliasSet[slug] {
			aliasSet[slug] = true
			cleanAliases = append(cleanAliases, slug)
		}
	}
	sort.Strings(cleanAliases)

	tagsText := strings.Join(n.Tags, " ")
	aliasesText := strings.Join(cleanAliases, " ")
	headingsText := joinHeadingsText(n.Headings)

	var (
		oldHash, oldHTML, oldTitle, oldSummary, oldSummaryShort, oldSummaryDetail string
		oldHeadingsJSON, oldDescription, oldDocType, oldTagsJSON                  string
		oldUpdatedAt                                                              string
		oldFileSize, oldMtimeNs                                                   int64
	)
	err = tx.QueryRowContext(ctx, `SELECT content_hash,content_html,title,summary,summary_short,summary_detail,headings_json,description,doc_type,tags_json,file_size,mtime_ns,updated_at FROM notes WHERE path=?`, n.Path).
		Scan(&oldHash, &oldHTML, &oldTitle, &oldSummary, &oldSummaryShort, &oldSummaryDetail, &oldHeadingsJSON, &oldDescription, &oldDocType, &oldTagsJSON, &oldFileSize, &oldMtimeNs, &oldUpdatedAt)
	exists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}

	updatedAt := n.UpdatedAt
	if updatedAt == "" {
		updatedAt = formatTimestamp(now)
	} else if t, perr := parseTimestamp(updatedAt); perr == nil {
		updatedAt = formatTimestamp(t)
	}

	if exists && !forceReindex && !n.Force && oldHash != "" && n.ContentHash != "" && oldHash == n.ContentHash &&
		oldTitle == n.Title &&
		oldSummary == n.Summary &&
		oldSummaryShort == n.SummaryShort &&
		oldSummaryDetail == n.SummaryDetail &&
		oldHeadingsJSON == string(headingsJSON) &&
		oldDescription == n.Description &&
		oldDocType == n.DocType &&
		oldTagsJSON == string(tagsJSON) {
		sameAliases, err := aliasesMatchTx(ctx, tx, n.Path, cleanAliases)
		if err != nil {
			return false, err
		}
		if sameAliases {
			if oldFileSize != n.FileSize || oldMtimeNs != n.MtimeNs || oldUpdatedAt != updatedAt {
				if _, err := tx.ExecContext(ctx, `UPDATE notes SET file_size=?, mtime_ns=?, updated_at=? WHERE path=?`, n.FileSize, n.MtimeNs, updatedAt, n.Path); err != nil {
					return false, err
				}
			}
			return false, nil
		}
	}

	if exists && oldHash != "" && n.ContentHash != "" && oldHash != n.ContentHash && oldHTML != "" {
		revStamp := now
		if t, perr := parseTimestamp(oldUpdatedAt); perr == nil {
			revStamp = t
		}
		if err = insertRevision(ctx, tx, n.Path, oldHash, oldHTML, revStamp, RevisionMinInterval); err != nil {
			return false, err
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO notes(
			path,title,plain_text,summary,summary_short,summary_detail,headings_json,description,doc_type,tags_json,tags_text,aliases_text,headings_text,content_hash,content_html,file_size,mtime_ns,updated_at,math_text
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET
			title=excluded.title,
			plain_text=excluded.plain_text,
			summary=excluded.summary,
			summary_short=excluded.summary_short,
			summary_detail=excluded.summary_detail,
			headings_json=excluded.headings_json,
			description=excluded.description,
			doc_type=excluded.doc_type,
			tags_json=excluded.tags_json,
			tags_text=excluded.tags_text,
			aliases_text=excluded.aliases_text,
			headings_text=excluded.headings_text,
			content_hash=excluded.content_hash,
			content_html=excluded.content_html,
			file_size=excluded.file_size,
			mtime_ns=excluded.mtime_ns,
			updated_at=excluded.updated_at,
			math_text=excluded.math_text`,
		n.Path, n.Title, n.PlainText, n.Summary, n.SummaryShort, n.SummaryDetail, string(headingsJSON), n.Description, n.DocType, string(tagsJSON), tagsText, aliasesText, headingsText, n.ContentHash, n.ContentHTML, n.FileSize, n.MtimeNs, updatedAt, mathsearch.Tokens(n.PlainText))
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM links WHERE source_path=?`, n.Path); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM relationships WHERE source_path=?`, n.Path); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM note_aliases WHERE path=?`, n.Path); err != nil {
		return false, err
	}
	for _, slug := range cleanAliases {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO note_aliases(path,alias_slug) VALUES(?,?)`, n.Path, slug); err != nil {
			return false, err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM note_tags WHERE path=?`, n.Path); err != nil {
		return false, err
	}
	for _, target := range n.Links {
		slug := normalizeSlug(target)
		if slug == "" || slug == "." {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO links(source_path,target_slug) VALUES(?,?)`, n.Path, slug); err != nil {
			return false, err
		}
	}
	for _, rel := range n.Relationships {
		slug := normalizeSlug(rel.Target)
		typ := strings.TrimSpace(rel.Type)
		if typ == "" {
			typ = "related-to"
		}
		if slug == "" || slug == "." {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO relationships(source_path,target_slug,relation_type) VALUES(?,?,?)`, n.Path, slug, typ); err != nil {
			return false, err
		}
	}
	for _, tag := range n.Tags {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO note_tags(path,tag) VALUES(?,?)`, n.Path, tag); err != nil {
			return false, err
		}
	}
	return true, nil
}

func deleteNoteTx(ctx context.Context, tx *sql.Tx, notePath string) error {
	deletes := []string{
		`DELETE FROM links WHERE source_path=?`,
		`DELETE FROM relationships WHERE source_path=?`,
		`DELETE FROM note_tags WHERE path=?`,
		`DELETE FROM note_aliases WHERE path=?`,
		`DELETE FROM embeddings WHERE path=?`,
		`DELETE FROM notes WHERE path=?`,
	}
	for _, stmt := range deletes {
		if _, err := tx.ExecContext(ctx, stmt, notePath); err != nil {
			return err
		}
	}
	return nil
}

func (d *Database) Delete(ctx context.Context, notePath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := deleteNoteTx(ctx, tx, notePath); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.invalidateLinkIndex()
	return nil
}

func aliasesMatchTx(ctx context.Context, tx *sql.Tx, notePath string, cleanAliases []string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT alias_slug FROM note_aliases WHERE path=? ORDER BY alias_slug`, notePath)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	existing := make([]string, 0, len(cleanAliases))
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return false, err
		}
		existing = append(existing, slug)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return strings.Join(existing, "\x00") == strings.Join(cleanAliases, "\x00"), nil
}

func slugSharedWithOtherNote(ctx context.Context, tx *sql.Tx, slug, excludePath string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT path FROM notes WHERE path <> ?`, excludePath)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return false, err
		}
		stem := strings.TrimSuffix(p, path.Ext(p))
		if normalizeSlug(stem) == slug || normalizeSlug(path.Base(stem)) == slug {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (d *Database) Rename(ctx context.Context, oldPath, newPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if oldPath == newPath {
		return nil
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE notes SET path=? WHERE path=?`, newPath, oldPath)
	if err != nil {
		return err
	}
	movedNotes, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if movedNotes == 0 {
		return sql.ErrNoRows
	}

	orphanCleanups := []string{
		`DELETE FROM links WHERE source_path=?`,
		`DELETE FROM relationships WHERE source_path=?`,
		`DELETE FROM note_tags WHERE path=?`,
		`DELETE FROM note_aliases WHERE path=?`,
		`DELETE FROM revisions WHERE path=?`,
		`DELETE FROM embeddings WHERE path=?`,
	}
	for _, stmt := range orphanCleanups {
		if _, err := tx.ExecContext(ctx, stmt, newPath); err != nil {
			return err
		}
	}

	moves := []string{
		`UPDATE links SET source_path=? WHERE source_path=?`,
		`UPDATE relationships SET source_path=? WHERE source_path=?`,
		`UPDATE note_tags SET path=? WHERE path=?`,
		`UPDATE note_aliases SET path=? WHERE path=?`,
		`UPDATE revisions SET path=? WHERE path=?`,
		`UPDATE embeddings SET path=? WHERE path=?`,
	}
	for _, stmt := range moves {
		if _, err := tx.ExecContext(ctx, stmt, newPath, oldPath); err != nil {
			return err
		}
	}

	oldFull := normalizeSlug(strings.TrimSuffix(oldPath, path.Ext(oldPath)))
	newFull := normalizeSlug(strings.TrimSuffix(newPath, path.Ext(newPath)))
	oldBase := normalizeSlug(strings.TrimSuffix(path.Base(oldPath), path.Ext(oldPath)))
	newBase := normalizeSlug(strings.TrimSuffix(path.Base(newPath), path.Ext(newPath)))

	moveSlug := func(oldSlug, newSlug string) error {
		if oldSlug == "" || oldSlug == "." || oldSlug == newSlug {
			return nil
		}
		shared, err := slugSharedWithOtherNote(ctx, tx, oldSlug, newPath)
		if err != nil {
			return err
		}
		if shared {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO links(source_path,target_slug) SELECT source_path,? FROM links WHERE target_slug=?`, newSlug, oldSlug); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE target_slug=?`, oldSlug); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO relationships(source_path,target_slug,relation_type) SELECT source_path,?,relation_type FROM relationships WHERE target_slug=?`, newSlug, oldSlug); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM relationships WHERE target_slug=?`, oldSlug)
		return err
	}

	if err := moveSlug(oldFull, newFull); err != nil {
		return err
	}
	if oldBase != oldFull {
		if err := moveSlug(oldBase, newBase); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.invalidateLinkIndex()
	return nil
}

// RevisionMinInterval coalesces rapid autosaves: a new snapshot of the previous
// content is stored only when the newest snapshot is at least this old.
const RevisionMinInterval = 5 * time.Minute

const maxRevisionsPerPath = 50

type execQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func insertRevision(ctx context.Context, q execQuerier, notePath, hash, html string, stamp time.Time, minInterval time.Duration) error {
	var newestAt, newestHash string
	err := q.QueryRowContext(ctx, `SELECT created_at,content_hash FROM revisions WHERE path=? ORDER BY id DESC LIMIT 1`, notePath).Scan(&newestAt, &newestHash)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil {
		if newestHash == hash {
			return nil
		}
		if minInterval > 0 {
			if at, perr := parseTimestamp(newestAt); perr == nil && stamp.Sub(at) < minInterval {
				return nil
			}
		}
	}
	if _, err = q.ExecContext(ctx, `INSERT INTO revisions(path,content_hash,content_html,created_at) VALUES(?,?,?,?)`, notePath, hash, compressRevisionHTML(html), formatTimestamp(stamp)); err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `DELETE FROM revisions WHERE path=? AND id NOT IN (SELECT id FROM revisions WHERE path=? ORDER BY id DESC LIMIT ?)`, notePath, notePath, maxRevisionsPerPath)
	return err
}

// SnapshotRevision stores the currently indexed content as a revision regardless
// of the coalescing interval. It is used before explicit, user-initiated rewrites.
func (d *Database) SnapshotRevision(ctx context.Context, notePath string) error {
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hash, html string
	err = tx.QueryRowContext(ctx, `SELECT content_hash,content_html FROM notes WHERE path=?`, notePath).Scan(&hash, &html)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if hash == "" || html == "" {
		return nil
	}
	if err = insertRevision(ctx, tx, notePath, hash, html, time.Now().UTC(), 0); err != nil {
		return err
	}
	return tx.Commit()
}

// PruneOrphanRevisions drops revisions of notes that no longer exist and were
// last captured before cutoff. Deleted notes keep their history until then.
func (d *Database) PruneOrphanRevisions(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := d.Writer.ExecContext(ctx, `DELETE FROM revisions WHERE path NOT IN (SELECT path FROM notes) AND created_at < ?`, formatTimestamp(cutoff))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
