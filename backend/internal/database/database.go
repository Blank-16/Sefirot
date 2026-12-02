package database

import (
	"context"
	"database/sql"
	"fmt"
	_ "modernc.org/sqlite"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const TimestampFormat = "2006-01-02T15:04:05.000000000Z"

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(TimestampFormat)
}

func parseTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(TimestampFormat, raw); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

type DocumentHeading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

type DocumentRelationship struct {
	Target string `json:"target"`
	Type   string `json:"type"`
}

type IndexedNote struct {
	Path          string
	Title         string
	PlainText     string
	Summary       string
	SummaryShort  string
	SummaryDetail string
	Headings      []DocumentHeading
	Description   string
	DocType       string
	Tags          []string
	Aliases       []string
	ContentHash   string
	ContentHTML   string
	FileSize      int64
	MtimeNs       int64
	Links         []string
	Relationships []DocumentRelationship
	UpdatedAt     string
	Force         bool
}

type NoteStat struct {
	ContentHash string
	FileSize    int64
	MtimeNs     int64
}

type Database struct {
	Reader *sql.DB
	Writer *sql.DB
	Path   string

	linkMu    sync.RWMutex
	linkCache *LinkIndex
	linkVer   uint64
}

type GraphNode struct {
	ID           string   `json:"id"`
	Path         string   `json:"path"`
	Title        string   `json:"title"`
	Summary      string   `json:"summary"`
	SummaryShort string   `json:"summaryShort"`
	Description  string   `json:"description"`
	DocType      string   `json:"type"`
	Tags         []string `json:"tags"`
	Degree       int      `json:"degree"`
}

type GraphEdge struct {
	Source string   `json:"source"`
	Target string   `json:"target"`
	Type   string   `json:"type"`
	Types  []string `json:"types"`
}

type ContextNote struct {
	Path          string            `json:"path"`
	Title         string            `json:"title"`
	Summary       string            `json:"summary"`
	SummaryShort  string            `json:"summaryShort,omitempty"`
	SummaryDetail string            `json:"summaryDetail,omitempty"`
	Headings      []DocumentHeading `json:"headings,omitempty"`
	Description   string            `json:"description,omitempty"`
	DocType       string            `json:"type,omitempty"`
	Tags          []string          `json:"tags,omitempty"`
}

type SearchResult struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	Updated string `json:"updatedAt"`
}

type Backlink struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

func sqliteURI(abs, goos string, query url.Values) string {
	var u url.URL
	u.Scheme = "file"
	if goos == "windows" {
		slashed := strings.ReplaceAll(abs, `\`, "/")
		if strings.HasPrefix(slashed, "//") {
			trimmed := strings.TrimPrefix(slashed, "//")
			if host, rest, ok := strings.Cut(trimmed, "/"); ok {
				u.Host = host
				u.Path = "/" + rest
			} else {
				u.Host = trimmed
			}
		} else {
			u.Path = "/" + slashed
		}
	} else {
		u.Path = abs
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func OpenDatabase(filename string) (*Database, error) {
	abs, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)

	writerQuery := url.Values{}
	writerQuery.Add("_txlock", "immediate")
	writerQuery.Add("_pragma", "journal_mode(WAL)")
	writerQuery.Add("_pragma", "busy_timeout(5000)")
	writerQuery.Add("_pragma", "synchronous(NORMAL)")
	writerQuery.Add("_pragma", "foreign_keys(ON)")
	writerQuery.Add("_pragma", "cache_size(-32000)")
	writerQuery.Add("_pragma", "temp_store(MEMORY)")
	writerQuery.Add("_pragma", "journal_size_limit(67108864)")
	writerQuery.Add("_pragma", "wal_autocheckpoint(1000)")
	writerDSN := sqliteURI(abs, runtime.GOOS, writerQuery)

	readerQuery := url.Values{}
	readerQuery.Add("_pragma", "busy_timeout(5000)")
	readerQuery.Add("_pragma", "synchronous(NORMAL)")
	readerQuery.Add("_pragma", "foreign_keys(ON)")
	readerQuery.Add("_pragma", "cache_size(-32000)")
	readerQuery.Add("_pragma", "temp_store(MEMORY)")
	readerQuery.Add("_pragma", "query_only(1)")
	readerDSN := sqliteURI(abs, runtime.GOOS, readerQuery)

	writer, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	if err := writer.Ping(); err != nil {
		_ = writer.Close()
		return nil, err
	}

	reader, err := sql.Open("sqlite", readerDSN)
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	reader.SetMaxOpenConns(6)
	reader.SetMaxIdleConns(3)
	reader.SetConnMaxIdleTime(5 * time.Minute)
	reader.SetConnMaxLifetime(30 * time.Minute)
	if err := reader.Ping(); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return nil, err
	}

	db := &Database{Reader: reader, Writer: writer, Path: abs}
	ctx := context.Background()
	isFresh, err := db.isFreshSchema(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	if isFresh {
		if err := db.initFreshSchema(ctx); err != nil {
			db.Close()
			return nil, err
		}
		return db, nil
	}
	if err := db.ensureLegacyBaseTables(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if err := db.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (d *Database) isFreshSchema(ctx context.Context) (bool, error) {
	var count int
	err := d.Writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('notes','research_papers')`).Scan(&count)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

func (d *Database) initFreshSchema(ctx context.Context) error {
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	statements := []string{
		`CREATE TABLE notes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT UNIQUE NOT NULL,
			title TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			summary_short TEXT NOT NULL DEFAULT '',
			summary_detail TEXT NOT NULL DEFAULT '',
			headings_json TEXT NOT NULL DEFAULT '[]',
			description TEXT NOT NULL DEFAULT '',
			doc_type TEXT NOT NULL DEFAULT 'note',
			tags_json TEXT NOT NULL DEFAULT '[]',
			tags_text TEXT NOT NULL DEFAULT '',
			aliases_text TEXT NOT NULL DEFAULT '',
			headings_text TEXT NOT NULL DEFAULT '',
			math_text TEXT NOT NULL DEFAULT '',
			content_hash TEXT NOT NULL DEFAULT '',
			file_size INTEGER NOT NULL DEFAULT 0,
			mtime_ns INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL,
			plain_text TEXT NOT NULL,
			content_html TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE note_tags (
			path TEXT NOT NULL,
			tag TEXT NOT NULL,
			PRIMARY KEY(path, tag)
		) WITHOUT ROWID`,
		`CREATE INDEX idx_note_tags_tag ON note_tags(tag)`,
		`CREATE TABLE note_aliases (
			path TEXT NOT NULL,
			alias_slug TEXT NOT NULL,
			PRIMARY KEY(path, alias_slug)
		) WITHOUT ROWID`,
		`CREATE INDEX idx_note_aliases_slug ON note_aliases(alias_slug)`,
		`CREATE TABLE links (
			source_path TEXT NOT NULL,
			target_slug TEXT NOT NULL,
			PRIMARY KEY(source_path, target_slug)
		) WITHOUT ROWID`,
		`CREATE INDEX idx_links_target ON links(target_slug)`,
		`CREATE TABLE relationships (
			source_path TEXT NOT NULL,
			target_slug TEXT NOT NULL,
			relation_type TEXT NOT NULL,
			PRIMARY KEY(source_path, target_slug, relation_type)
		) WITHOUT ROWID`,
		`CREATE INDEX idx_relationships_target ON relationships(target_slug)`,
		`CREATE TABLE revisions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			content_html TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_revisions_path_id ON revisions(path, id DESC)`,
		`CREATE INDEX idx_revisions_created ON revisions(created_at)`,
		`CREATE TABLE embeddings (
			path TEXT NOT NULL,
			model TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			vector_json TEXT NOT NULL DEFAULT '',
			vector_blob BLOB,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(path, model)
		)`,
		`CREATE INDEX idx_embeddings_model_path_hash ON embeddings(model, path, content_hash)`,
		`CREATE TABLE agent_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			profile TEXT NOT NULL,
			working_directory TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			exit_code INTEGER NOT NULL DEFAULT -1
		)`,
		`CREATE TABLE meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_notes_updated_at ON notes(updated_at DESC)`,
		`CREATE INDEX idx_notes_doc_type_updated ON notes(doc_type, updated_at DESC)`,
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
	}
	for _, s := range statements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}
	for _, s := range researchFreshSchemaStatements() {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("research schema: %w", err)
		}
	}
	now := formatTimestamp(time.Now().UTC())
	for _, m := range migrations {
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)`, m.version, m.name, now); err != nil {
			return fmt.Errorf("schema migration seed %d: %w", m.version, err)
		}
	}
	return tx.Commit()
}

func (d *Database) ensureLegacyBaseTables(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS notes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT UNIQUE NOT NULL,
			title TEXT NOT NULL,
			plain_text TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS note_tags (path TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(path,tag))`,
		`CREATE TABLE IF NOT EXISTS relationships (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, relation_type TEXT NOT NULL, PRIMARY KEY(source_path,target_slug,relation_type))`,
		`CREATE TABLE IF NOT EXISTS revisions (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, content_hash TEXT NOT NULL, content_html TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS embeddings (path TEXT PRIMARY KEY, model TEXT NOT NULL, content_hash TEXT NOT NULL, vector_json TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS agent_runs (id INTEGER PRIMARY KEY AUTOINCREMENT, profile TEXT NOT NULL, working_directory TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, exit_code INTEGER NOT NULL DEFAULT -1)`,
		`CREATE TABLE IF NOT EXISTS links (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, PRIMARY KEY(source_path, target_slug))`,
		`CREATE TABLE IF NOT EXISTS research_papers (id INTEGER PRIMARY KEY AUTOINCREMENT,title TEXT NOT NULL,authors_json TEXT NOT NULL DEFAULT '[]',abstract TEXT NOT NULL DEFAULT '',doi TEXT NOT NULL DEFAULT '',publication TEXT NOT NULL DEFAULT '',published_at TEXT NOT NULL DEFAULT '',url TEXT NOT NULL DEFAULT '',keywords_json TEXT NOT NULL DEFAULT '[]',source_file TEXT NOT NULL DEFAULT '',reading_status TEXT NOT NULL DEFAULT 'unread',personal_notes TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS research_citations (id INTEGER PRIMARY KEY AUTOINCREMENT,paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,cited_paper_id INTEGER REFERENCES research_papers(id) ON DELETE SET NULL,citation_text TEXT NOT NULL,locator TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS research_annotations (id INTEGER PRIMARY KEY AUTOINCREMENT,paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,page INTEGER NOT NULL DEFAULT 0,quote TEXT NOT NULL DEFAULT '',note TEXT NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
	}
	for _, s := range statements {
		if _, err := d.Writer.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("legacy base schema: %w", err)
		}
	}
	return nil
}

func (d *Database) QuickCheck(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.Reader.QueryContext(ctx, `PRAGMA quick_check`)
	if err != nil {
		return err
	}
	var problems []string
	for rows.Next() {
		var msg string
		if err := rows.Scan(&msg); err != nil {
			_ = rows.Close()
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(msg), "ok") {
			problems = append(problems, msg)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("sqlite quick_check failed: %s", strings.Join(problems, "; "))
	}
	fkRows, err := d.Reader.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	var fkProblems []string
	for fkRows.Next() {
		var tbl, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := fkRows.Scan(&tbl, &rowid, &parent, &fkid); err != nil {
			_ = fkRows.Close()
			return err
		}
		fkProblems = append(fkProblems, fmt.Sprintf("%s(rowid=%d)->%s(fk=%d)", tbl, rowid.Int64, parent, fkid))
	}
	if err := fkRows.Err(); err != nil {
		_ = fkRows.Close()
		return err
	}
	if err := fkRows.Close(); err != nil {
		return err
	}
	if len(fkProblems) > 0 {
		return fmt.Errorf("sqlite foreign_key_check failed: %s", strings.Join(fkProblems, "; "))
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO notes_fts(notes_fts) VALUES('integrity-check')`); err != nil {
		return fmt.Errorf("notes_fts integrity-check failed: %w", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO research_fts(research_fts) VALUES('integrity-check')`); err != nil {
		return fmt.Errorf("research_fts integrity-check failed: %w", err)
	}
	return nil
}
