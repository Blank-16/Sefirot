package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type migration struct {
	version int
	name    string
	apply   func(ctx context.Context, tx *sql.Tx) error
}

func execAll(statements ...string) func(context.Context, *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error {
		for _, s := range statements {
			if _, err := tx.ExecContext(ctx, s); err != nil && !(strings.HasPrefix(s, "ALTER TABLE") && duplicateColumn(err)) {
				return err
			}
		}
		return nil
	}
}

var migrations = []migration{
	{1, "research provenance", execAll(
		`ALTER TABLE research_papers ADD COLUMN metadata_origin TEXT NOT NULL DEFAULT 'manual'`,
		`ALTER TABLE research_papers ADD COLUMN entry_type TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE research_papers ADD COLUMN cite_key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE research_papers ADD COLUMN source_record TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE research_citations ADD COLUMN origin TEXT NOT NULL DEFAULT 'manual'`,
		`ALTER TABLE research_annotations ADD COLUMN origin TEXT NOT NULL DEFAULT 'manual'`,
	)},
	{2, "note aliases and reindex flag", execAll(
		`CREATE TABLE IF NOT EXISTS note_aliases (path TEXT NOT NULL, alias_slug TEXT NOT NULL, PRIMARY KEY(path,alias_slug))`,
		`CREATE INDEX IF NOT EXISTS idx_note_aliases_slug ON note_aliases(alias_slug)`,
		`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`INSERT OR REPLACE INTO meta(key,value) VALUES('reindex_required','1')`,
	)},
	{3, "math-aware full-text column", execAll(
		`ALTER TABLE notes ADD COLUMN math_text TEXT NOT NULL DEFAULT ''`,
		`DROP TRIGGER IF EXISTS notes_ai`, `DROP TRIGGER IF EXISTS notes_ad`, `DROP TRIGGER IF EXISTS notes_au`,
		`DROP TABLE IF EXISTS notes_fts`,
		`CREATE VIRTUAL TABLE notes_fts USING fts5(title, plain_text, math_text, content='notes', content_rowid='id')`,
		`CREATE TRIGGER notes_ai AFTER INSERT ON notes BEGIN
			INSERT INTO notes_fts(rowid, title, plain_text, math_text) VALUES (new.id, new.title, new.plain_text, new.math_text);
		END`,
		`CREATE TRIGGER notes_ad AFTER DELETE ON notes BEGIN
			INSERT INTO notes_fts(notes_fts, rowid, title, plain_text, math_text) VALUES('delete', old.id, old.title, old.plain_text, old.math_text);
		END`,
		`CREATE TRIGGER notes_au AFTER UPDATE ON notes BEGIN
			INSERT INTO notes_fts(notes_fts, rowid, title, plain_text, math_text) VALUES('delete', old.id, old.title, old.plain_text, old.math_text);
			INSERT INTO notes_fts(rowid, title, plain_text, math_text) VALUES (new.id, new.title, new.plain_text, new.math_text);
		END`,
		`INSERT INTO notes_fts(notes_fts) VALUES('rebuild')`,
		`INSERT OR REPLACE INTO meta(key,value) VALUES('reindex_required','1')`,
	)},
	{4, "expanded fts, research fts, float32 embeddings, indexes, without rowid", applyMigration4},
}

func applyMigration4(ctx context.Context, tx *sql.Tx) error {
	alterCols := []string{
		`ALTER TABLE notes ADD COLUMN summary TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN summary_short TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN summary_detail TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN headings_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE notes ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN doc_type TEXT NOT NULL DEFAULT 'note'`,
		`ALTER TABLE notes ADD COLUMN tags_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE notes ADD COLUMN content_hash TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN content_html TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN math_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN tags_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN aliases_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN headings_text TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notes ADD COLUMN file_size INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE notes ADD COLUMN mtime_ns INTEGER NOT NULL DEFAULT 0`,
	}
	for _, s := range alterCols {
		if _, err := tx.ExecContext(ctx, s); err != nil && !duplicateColumn(err) {
			return err
		}
	}

	if err := backfillNoteFTSText(ctx, tx); err != nil {
		return err
	}

	ftsStatements := []string{
		`DROP TRIGGER IF EXISTS notes_ai`,
		`DROP TRIGGER IF EXISTS notes_ad`,
		`DROP TRIGGER IF EXISTS notes_au`,
		`DROP TABLE IF EXISTS notes_fts`,
		`CREATE VIRTUAL TABLE notes_fts USING fts5(
			title,
			plain_text,
			math_text,
			tags_text,
			aliases_text,
			description,
			headings_text,
			content='notes',
			content_rowid='id',
			prefix='2 3'
		)`,
		`CREATE TRIGGER notes_ai AFTER INSERT ON notes BEGIN
			INSERT INTO notes_fts(rowid, title, plain_text, math_text, tags_text, aliases_text, description, headings_text)
			VALUES (new.id, new.title, new.plain_text, new.math_text, new.tags_text, new.aliases_text, new.description, new.headings_text);
		END`,
		`CREATE TRIGGER notes_ad AFTER DELETE ON notes BEGIN
			INSERT INTO notes_fts(notes_fts, rowid, title, plain_text, math_text, tags_text, aliases_text, description, headings_text)
			VALUES('delete', old.id, old.title, old.plain_text, old.math_text, old.tags_text, old.aliases_text, old.description, old.headings_text);
		END`,
		`CREATE TRIGGER notes_au AFTER UPDATE OF title, plain_text, math_text, tags_text, aliases_text, description, headings_text ON notes BEGIN
			INSERT INTO notes_fts(notes_fts, rowid, title, plain_text, math_text, tags_text, aliases_text, description, headings_text)
			VALUES('delete', old.id, old.title, old.plain_text, old.math_text, old.tags_text, old.aliases_text, old.description, old.headings_text);
			INSERT INTO notes_fts(rowid, title, plain_text, math_text, tags_text, aliases_text, description, headings_text)
			VALUES (new.id, new.title, new.plain_text, new.math_text, new.tags_text, new.aliases_text, new.description, new.headings_text);
		END`,
		`INSERT INTO notes_fts(notes_fts) VALUES('rebuild')`,
		`DROP TRIGGER IF EXISTS research_ai`,
		`DROP TRIGGER IF EXISTS research_ad`,
		`DROP TRIGGER IF EXISTS research_au`,
		`DROP TABLE IF EXISTS research_fts`,
		`CREATE VIRTUAL TABLE research_fts USING fts5(
			title,
			authors_json,
			abstract,
			keywords_json,
			personal_notes,
			content='research_papers',
			content_rowid='id',
			prefix='2 3'
		)`,
		`CREATE TRIGGER research_ai AFTER INSERT ON research_papers BEGIN
			INSERT INTO research_fts(rowid, title, authors_json, abstract, keywords_json, personal_notes)
			VALUES (new.id, new.title, new.authors_json, new.abstract, new.keywords_json, new.personal_notes);
		END`,
		`CREATE TRIGGER research_ad AFTER DELETE ON research_papers BEGIN
			INSERT INTO research_fts(research_fts, rowid, title, authors_json, abstract, keywords_json, personal_notes)
			VALUES('delete', old.id, old.title, old.authors_json, old.abstract, old.keywords_json, old.personal_notes);
		END`,
		`CREATE TRIGGER research_au AFTER UPDATE OF title, authors_json, abstract, keywords_json, personal_notes ON research_papers BEGIN
			INSERT INTO research_fts(research_fts, rowid, title, authors_json, abstract, keywords_json, personal_notes)
			VALUES('delete', old.id, old.title, old.authors_json, old.abstract, old.keywords_json, old.personal_notes);
			INSERT INTO research_fts(rowid, title, authors_json, abstract, keywords_json, personal_notes)
			VALUES (new.id, new.title, new.authors_json, new.abstract, new.keywords_json, new.personal_notes);
		END`,
		`INSERT INTO research_fts(research_fts) VALUES('rebuild')`,
	}
	for _, s := range ftsStatements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}

	if err := migrateEmbeddingsTable(ctx, tx); err != nil {
		return err
	}

	if err := migrateJunctionWithoutRowid(ctx, tx, "note_tags",
		`CREATE TABLE note_tags_new (path TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(path, tag)) WITHOUT ROWID`,
		`INSERT OR IGNORE INTO note_tags_new(path, tag) SELECT path, tag FROM note_tags`,
		`CREATE INDEX IF NOT EXISTS idx_note_tags_tag ON note_tags(tag)`,
	); err != nil {
		return err
	}
	if err := migrateJunctionWithoutRowid(ctx, tx, "note_aliases",
		`CREATE TABLE note_aliases_new (path TEXT NOT NULL, alias_slug TEXT NOT NULL, PRIMARY KEY(path, alias_slug)) WITHOUT ROWID`,
		`INSERT OR IGNORE INTO note_aliases_new(path, alias_slug) SELECT path, alias_slug FROM note_aliases`,
		`CREATE INDEX IF NOT EXISTS idx_note_aliases_slug ON note_aliases(alias_slug)`,
	); err != nil {
		return err
	}
	if err := migrateJunctionWithoutRowid(ctx, tx, "links",
		`CREATE TABLE links_new (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, PRIMARY KEY(source_path, target_slug)) WITHOUT ROWID`,
		`INSERT OR IGNORE INTO links_new(source_path, target_slug) SELECT source_path, target_slug FROM links`,
		`CREATE INDEX IF NOT EXISTS idx_links_target ON links(target_slug)`,
	); err != nil {
		return err
	}
	if err := migrateJunctionWithoutRowid(ctx, tx, "relationships",
		`CREATE TABLE relationships_new (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, relation_type TEXT NOT NULL, PRIMARY KEY(source_path, target_slug, relation_type)) WITHOUT ROWID`,
		`INSERT OR IGNORE INTO relationships_new(source_path, target_slug, relation_type) SELECT source_path, target_slug, relation_type FROM relationships`,
		`CREATE INDEX IF NOT EXISTS idx_relationships_target ON relationships(target_slug)`,
	); err != nil {
		return err
	}

	var doiConflicts int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT lower(trim(doi)) AS d FROM research_papers WHERE trim(doi) <> '' GROUP BY d HAVING COUNT(*) > 1)`).Scan(&doiConflicts); err != nil {
		return err
	}
	if doiConflicts > 0 {
		return fmt.Errorf("cannot enforce case-insensitive DOI uniqueness: %d colliding DOI groups exist", doiConflicts)
	}

	indexStatements := []string{
		`DROP INDEX IF EXISTS idx_notes_path`,
		`DROP INDEX IF EXISTS idx_revisions_path_created`,
		`DROP INDEX IF EXISTS idx_agent_runs_started`,
		`DROP INDEX IF EXISTS idx_embeddings_model`,
		`DROP INDEX IF EXISTS idx_research_doi`,
		`CREATE INDEX IF NOT EXISTS idx_revisions_path_id ON revisions(path, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_revisions_created ON revisions(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_embeddings_model_path_hash ON embeddings(model, path, content_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_notes_updated_at ON notes(updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_notes_doc_type_updated ON notes(doc_type, updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_note_tags_tag ON note_tags(tag)`,
		`CREATE INDEX IF NOT EXISTS idx_note_aliases_slug ON note_aliases(alias_slug)`,
		`CREATE INDEX IF NOT EXISTS idx_links_target ON links(target_slug)`,
		`CREATE INDEX IF NOT EXISTS idx_relationships_target ON relationships(target_slug)`,
		`CREATE INDEX IF NOT EXISTS idx_research_updated ON research_papers(updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_research_citations_paper ON research_citations(paper_id)`,
		`CREATE INDEX IF NOT EXISTS idx_research_citations_cited_paper ON research_citations(cited_paper_id)`,
		`CREATE INDEX IF NOT EXISTS idx_research_annotations_paper ON research_annotations(paper_id, page)`,
		`UPDATE research_papers SET doi = lower(trim(doi)) WHERE doi <> '' AND doi <> lower(trim(doi))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_research_doi ON research_papers(lower(doi)) WHERE doi <> ''`,
	}
	for _, s := range indexStatements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func backfillNoteFTSText(ctx context.Context, tx *sql.Tx) error {
	aliasMap := map[string][]string{}
	arows, err := tx.QueryContext(ctx, `SELECT path, alias_slug FROM note_aliases ORDER BY path, alias_slug`)
	if err != nil {
		return err
	}
	for arows.Next() {
		var p, slug string
		if err := arows.Scan(&p, &slug); err != nil {
			_ = arows.Close()
			return err
		}
		aliasMap[p] = append(aliasMap[p], slug)
	}
	if err := arows.Err(); err != nil {
		_ = arows.Close()
		return err
	}
	if err := arows.Close(); err != nil {
		return err
	}

	type noteFTSUpdate struct {
		path         string
		tagsText     string
		aliasesText  string
		headingsText string
	}
	var updates []noteFTSUpdate
	rows, err := tx.QueryContext(ctx, `SELECT path, tags_json, headings_json FROM notes`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p, tagsJSON, headingsJSON string
		if err := rows.Scan(&p, &tagsJSON, &headingsJSON); err != nil {
			_ = rows.Close()
			return err
		}
		var tags []string
		if tagsJSON != "" {
			if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
				_ = rows.Close()
				return fmt.Errorf("decode tags_json for %s: %w", p, err)
			}
		}
		var headings []DocumentHeading
		if headingsJSON != "" {
			if err := json.Unmarshal([]byte(headingsJSON), &headings); err != nil {
				_ = rows.Close()
				return fmt.Errorf("decode headings_json for %s: %w", p, err)
			}
		}
		updates = append(updates, noteFTSUpdate{
			path:         p,
			tagsText:     strings.Join(tags, " "),
			aliasesText:  strings.Join(aliasMap[p], " "),
			headingsText: joinHeadingsText(headings),
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE notes SET tags_text=?, aliases_text=?, headings_text=? WHERE path=?`, u.tagsText, u.aliasesText, u.headingsText, u.path); err != nil {
			return err
		}
	}
	return nil
}

func migrateEmbeddingsTable(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(embeddings)`)
	if err != nil {
		return err
	}
	hasBlob := false
	pathPK := false
	modelPK := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		switch name {
		case "vector_blob":
			hasBlob = true
		case "path":
			pathPK = pk > 0
		case "model":
			modelPK = pk > 0
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if hasBlob && pathPK && modelPK {
		return nil
	}
	stmts := []string{
		`CREATE TABLE embeddings_new (
			path TEXT NOT NULL,
			model TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			vector_json TEXT NOT NULL DEFAULT '',
			vector_blob BLOB,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(path, model)
		)`,
		`INSERT OR REPLACE INTO embeddings_new(path, model, content_hash, vector_json, updated_at)
			SELECT path, model, content_hash, vector_json, updated_at FROM embeddings`,
		`DROP TABLE embeddings`,
		`ALTER TABLE embeddings_new RENAME TO embeddings`,
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func migrateJunctionWithoutRowid(ctx context.Context, tx *sql.Tx, table, createNew, copySQL, createIdx string) error {
	var createSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&createSQL)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Contains(strings.ToUpper(createSQL), "WITHOUT ROWID") {
		return nil
	}
	stmts := []string{
		createNew,
		copySQL,
		`DROP TABLE ` + table,
		`ALTER TABLE ` + table + `_new RENAME TO ` + table,
		createIdx,
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion is the highest known migration version.
func SchemaVersion() int { return migrations[len(migrations)-1].version }

func (d *Database) hasUserData(ctx context.Context) bool {
	for _, q := range []string{`SELECT count(*) FROM notes`, `SELECT count(*) FROM research_papers`} {
		var n int
		if d.Reader.QueryRowContext(ctx, q).Scan(&n) == nil && n > 0 {
			return true
		}
	}
	return false
}

// migrate applies pending versioned migrations, each in its own transaction.
// Before the first pending migration on a database that holds data, it writes a
// consistent copy next to the database so a failed or unwanted migration can be undone.
func (d *Database) migrate(ctx context.Context) error {
	if _, err := d.Writer.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	applied := map[int]bool{}
	rows, err := d.Writer.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	var pending []migration
	for _, m := range migrations {
		if !applied[m.version] {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if d.Path != "" && d.hasUserData(ctx) {
		if err := d.backup(ctx, pending[0].version); err != nil {
			return fmt.Errorf("pre-migration backup: %w", err)
		}
	}
	for _, m := range pending {
		tx, err := d.Writer.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := m.apply(ctx, tx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)`, m.version, m.name, formatTimestamp(time.Now().UTC())); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// duplicateColumn tolerates databases that already received a column from an
// earlier unversioned schema pass.
func duplicateColumn(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "duplicate column")
}

type backupEntry struct {
	fullPath string
	ts       string
	version  int
	suffix   string
}

func parseBackupEntry(dir, name, prefix string) (backupEntry, bool) {
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".bak") {
		return backupEntry{}, false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".bak")
	verStr, tail, ok := strings.Cut(rest, "-")
	if !ok {
		return backupEntry{}, false
	}
	version, err := strconv.Atoi(verStr)
	if err != nil {
		return backupEntry{}, false
	}
	ts, suffix, _ := strings.Cut(tail, "-")
	return backupEntry{
		fullPath: filepath.Join(dir, name),
		ts:       ts,
		version:  version,
		suffix:   suffix,
	}, true
}

func backupSuffix() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (d *Database) backup(ctx context.Context, version int) error {
	cleanPath := filepath.Clean(d.Path)
	ts := time.Now().UTC().Format("20060102T150405.000000000Z")
	randHex, err := backupSuffix()
	if err != nil {
		return err
	}
	target := fmt.Sprintf("%s.pre-v%d-%s-%s.bak", cleanPath, version, ts, randHex)
	for counter := 1; ; counter++ {
		if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
			break
		}
		target = fmt.Sprintf("%s.pre-v%d-%s-%s-%d.bak", cleanPath, version, ts, randHex, counter)
	}
	if _, err := d.Writer.ExecContext(ctx, `VACUUM INTO ?`, target); err != nil {
		return err
	}
	dir := filepath.Dir(cleanPath)
	prefix := filepath.Base(cleanPath) + ".pre-v"
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var found []backupEntry
	for _, entry := range dirEntries {
		if entry.IsDir() {
			continue
		}
		if parsed, ok := parseBackupEntry(dir, entry.Name(), prefix); ok {
			found = append(found, parsed)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].ts != found[j].ts {
			return found[i].ts < found[j].ts
		}
		if found[i].version != found[j].version {
			return found[i].version < found[j].version
		}
		if found[i].suffix != found[j].suffix {
			return found[i].suffix < found[j].suffix
		}
		return found[i].fullPath < found[j].fullPath
	})
	for len(found) > 3 {
		_ = os.Remove(found[0].fullPath)
		found = found[1:]
	}
	return nil
}

func (d *Database) ReindexRequired(ctx context.Context) bool {
	var v string
	return d.Reader.QueryRowContext(ctx, `SELECT value FROM meta WHERE key='reindex_required'`).Scan(&v) == nil && v == "1"
}

func (d *Database) ClearReindexRequired(ctx context.Context) error {
	_, err := d.Writer.ExecContext(ctx, `DELETE FROM meta WHERE key='reindex_required'`)
	return err
}
