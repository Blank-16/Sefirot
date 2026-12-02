package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrDOIConflict = errors.New("doi already exists")

type ResearchPaper struct {
	ID             int64    `json:"id"`
	Title          string   `json:"title"`
	Authors        []string `json:"authors"`
	Abstract       string   `json:"abstract"`
	DOI            string   `json:"doi"`
	Publication    string   `json:"publication"`
	PublishedAt    string   `json:"publishedAt"`
	URL            string   `json:"url"`
	Keywords       []string `json:"keywords"`
	SourceFile     string   `json:"sourceFile"`
	ReadingStatus  string   `json:"readingStatus"`
	PersonalNotes  string   `json:"personalNotes"`
	MetadataOrigin string   `json:"metadataOrigin"`
	EntryType      string   `json:"entryType,omitempty"`
	CiteKey        string   `json:"citeKey,omitempty"`
	SourceRecord   string   `json:"sourceRecord,omitempty"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

type ResearchCitation struct {
	ID           int64  `json:"id"`
	PaperID      int64  `json:"paperId"`
	CitedPaperID int64  `json:"citedPaperId,omitempty"`
	CitationText string `json:"citationText"`
	Locator      string `json:"locator"`
	Origin       string `json:"origin"`
	CreatedAt    string `json:"createdAt"`
}

type ResearchAnnotation struct {
	ID        int64  `json:"id"`
	PaperID   int64  `json:"paperId"`
	Page      int    `json:"page"`
	Quote     string `json:"quote"`
	Note      string `json:"note"`
	Origin    string `json:"origin"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func researchFreshSchemaStatements() []string {
	return []string{
		`CREATE TABLE research_papers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			title TEXT NOT NULL,
			authors_json TEXT NOT NULL DEFAULT '[]',
			abstract TEXT NOT NULL DEFAULT '',
			doi TEXT NOT NULL DEFAULT '',
			publication TEXT NOT NULL DEFAULT '',
			published_at TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			keywords_json TEXT NOT NULL DEFAULT '[]',
			source_file TEXT NOT NULL DEFAULT '',
			reading_status TEXT NOT NULL DEFAULT 'unread' CHECK(reading_status IN ('unread','reading','read','archived')),
			personal_notes TEXT NOT NULL DEFAULT '',
			metadata_origin TEXT NOT NULL DEFAULT 'manual' CHECK(metadata_origin IN ('manual','bibtex','ris','crossref','bibtex-edited','ris-edited','crossref-edited')),
			entry_type TEXT NOT NULL DEFAULT '',
			cite_key TEXT NOT NULL DEFAULT '',
			source_record TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX idx_research_doi ON research_papers(lower(doi)) WHERE doi <> ''`,
		`CREATE INDEX idx_research_updated ON research_papers(updated_at DESC)`,
		`CREATE TABLE research_citations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,
			cited_paper_id INTEGER REFERENCES research_papers(id) ON DELETE SET NULL,
			citation_text TEXT NOT NULL,
			locator TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual','extracted','ai')),
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_research_citations_paper ON research_citations(paper_id)`,
		`CREATE INDEX idx_research_citations_cited_paper ON research_citations(cited_paper_id)`,
		`CREATE TABLE research_annotations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,
			page INTEGER NOT NULL DEFAULT 0 CHECK(page >= 0),
			quote TEXT NOT NULL DEFAULT '',
			note TEXT NOT NULL,
			origin TEXT NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual','extracted','ai')),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX idx_research_annotations_paper ON research_annotations(paper_id, page)`,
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
	}
}

func (d *Database) ResearchSchema(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS research_papers (id INTEGER PRIMARY KEY AUTOINCREMENT,title TEXT NOT NULL,authors_json TEXT NOT NULL DEFAULT '[]',abstract TEXT NOT NULL DEFAULT '',doi TEXT NOT NULL DEFAULT '',publication TEXT NOT NULL DEFAULT '',published_at TEXT NOT NULL DEFAULT '',url TEXT NOT NULL DEFAULT '',keywords_json TEXT NOT NULL DEFAULT '[]',source_file TEXT NOT NULL DEFAULT '',reading_status TEXT NOT NULL DEFAULT 'unread' CHECK(reading_status IN ('unread','reading','read','archived')),personal_notes TEXT NOT NULL DEFAULT '',metadata_origin TEXT NOT NULL DEFAULT 'manual' CHECK(metadata_origin IN ('manual','bibtex','ris','crossref','bibtex-edited','ris-edited','crossref-edited')),entry_type TEXT NOT NULL DEFAULT '',cite_key TEXT NOT NULL DEFAULT '',source_record TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_research_doi ON research_papers(lower(doi)) WHERE doi <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_research_updated ON research_papers(updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS research_citations (id INTEGER PRIMARY KEY AUTOINCREMENT,paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,cited_paper_id INTEGER REFERENCES research_papers(id) ON DELETE SET NULL,citation_text TEXT NOT NULL,locator TEXT NOT NULL DEFAULT '',origin TEXT NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual','extracted','ai')),created_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_research_citations_paper ON research_citations(paper_id)`,
		`CREATE INDEX IF NOT EXISTS idx_research_citations_cited_paper ON research_citations(cited_paper_id)`,
		`CREATE TABLE IF NOT EXISTS research_annotations (id INTEGER PRIMARY KEY AUTOINCREMENT,paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE,page INTEGER NOT NULL DEFAULT 0 CHECK(page >= 0),quote TEXT NOT NULL DEFAULT '',note TEXT NOT NULL,origin TEXT NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual','extracted','ai')),created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_research_annotations_paper ON research_annotations(paper_id,page)`,
	}
	for _, stmt := range stmts {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

const paperColumns = `id,title,authors_json,abstract,doi,publication,published_at,url,keywords_json,source_file,reading_status,personal_notes,metadata_origin,entry_type,cite_key,source_record,created_at,updated_at`
const qualifiedPaperColumns = `p.id,p.title,p.authors_json,p.abstract,p.doi,p.publication,p.published_at,p.url,p.keywords_json,p.source_file,p.reading_status,p.personal_notes,p.metadata_origin,p.entry_type,p.cite_key,p.source_record,p.created_at,p.updated_at`

var validOrigins = map[string]bool{"manual": true, "bibtex": true, "ris": true, "crossref": true}

func validOrigin(o string) bool { return validOrigins[strings.TrimSuffix(o, "-edited")] }

func normalizeDOI(doi string) string { return strings.ToLower(strings.TrimSpace(doi)) }

func validateReadingStatus(status string) (string, error) {
	if status == "" {
		return "unread", nil
	}
	switch status {
	case "unread", "reading", "read", "archived":
		return status, nil
	default:
		return "", errors.New("invalid reading status")
	}
}

func translateResearchWriteErr(err error, doi string) error {
	if err == nil || doi == "" {
		return err
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "unique constraint") && strings.Contains(lower, "doi") {
		return fmt.Errorf("%w: %q", ErrDOIConflict, doi)
	}
	return err
}

// SaveResearchPaper creates or updates a paper. Source provenance (origin and
// the verbatim source record) is only set on creation and is never overwritten
// by an update; editing an imported paper marks its origin as edited.
func (d *Database) SaveResearchPaper(ctx context.Context, p ResearchPaper) (ResearchPaper, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p.Title = strings.TrimSpace(p.Title)
	if p.Title == "" {
		return p, errors.New("title is required")
	}
	var err error
	if p.ReadingStatus, err = validateReadingStatus(p.ReadingStatus); err != nil {
		return p, err
	}
	p.DOI = normalizeDOI(p.DOI)
	authors, err := json.Marshal(cleanStrings(p.Authors))
	if err != nil {
		return p, err
	}
	keywords, err := json.Marshal(cleanStrings(p.Keywords))
	if err != nil {
		return p, err
	}
	now := formatTimestamp(time.Now().UTC())
	if p.ID == 0 {
		if p.MetadataOrigin == "" {
			p.MetadataOrigin = "manual"
		}
		if !validOrigin(p.MetadataOrigin) {
			return p, errors.New("invalid metadata origin")
		}
		p.CreatedAt, p.UpdatedAt = now, now
		res, err := d.Writer.ExecContext(ctx, `INSERT INTO research_papers(title,authors_json,abstract,doi,publication,published_at,url,keywords_json,source_file,reading_status,personal_notes,metadata_origin,entry_type,cite_key,source_record,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.Title, string(authors), p.Abstract, p.DOI, p.Publication, p.PublishedAt, p.URL, string(keywords), p.SourceFile, p.ReadingStatus, p.PersonalNotes, p.MetadataOrigin, p.EntryType, p.CiteKey, p.SourceRecord, p.CreatedAt, p.UpdatedAt)
		if err != nil {
			return p, translateResearchWriteErr(err, p.DOI)
		}
		p.ID, err = res.LastInsertId()
		return p, err
	}

	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()

	existing, err := scanResearchPaper(tx.QueryRowContext(ctx, `SELECT `+paperColumns+` FROM research_papers WHERE id=?`, p.ID))
	if err != nil {
		return p, err
	}
	entryType := strings.TrimSpace(p.EntryType)
	if entryType == "" {
		entryType = existing.EntryType
	}
	citeKey := strings.TrimSpace(p.CiteKey)
	if citeKey == "" {
		citeKey = existing.CiteKey
	}
	p.EntryType = entryType
	p.CiteKey = citeKey
	origin := existing.MetadataOrigin
	if origin != "manual" && !strings.HasSuffix(origin, "-edited") && bibliographicChange(existing, p) {
		origin += "-edited"
	}
	p.UpdatedAt = now
	res, err := tx.ExecContext(ctx, `UPDATE research_papers SET title=?,authors_json=?,abstract=?,doi=?,publication=?,published_at=?,url=?,keywords_json=?,source_file=?,reading_status=?,personal_notes=?,metadata_origin=?,entry_type=?,cite_key=?,updated_at=? WHERE id=?`,
		p.Title, string(authors), p.Abstract, p.DOI, p.Publication, p.PublishedAt, p.URL, string(keywords), p.SourceFile, p.ReadingStatus, p.PersonalNotes, origin, entryType, citeKey, p.UpdatedAt, p.ID)
	if err != nil {
		return p, translateResearchWriteErr(err, p.DOI)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return p, err
	}
	if n == 0 {
		return p, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return p, err
	}
	p.MetadataOrigin, p.EntryType, p.CiteKey, p.SourceRecord, p.CreatedAt = origin, entryType, citeKey, existing.SourceRecord, existing.CreatedAt
	return p, nil
}

func bibliographicChange(a, b ResearchPaper) bool {
	join := func(v []string) string { return strings.Join(cleanStrings(v), "\x00") }
	return strings.TrimSpace(a.Title) != strings.TrimSpace(b.Title) || join(a.Authors) != join(b.Authors) || a.Abstract != b.Abstract ||
		normalizeDOI(a.DOI) != normalizeDOI(b.DOI) || a.Publication != b.Publication || a.PublishedAt != b.PublishedAt || a.URL != b.URL ||
		strings.TrimSpace(a.EntryType) != strings.TrimSpace(b.EntryType) || strings.TrimSpace(a.CiteKey) != strings.TrimSpace(b.CiteKey)
}

// FindPaperByDOI returns the paper with the given DOI (case-insensitive), if any.
func (d *Database) FindPaperByDOI(ctx context.Context, doi string) (ResearchPaper, bool, error) {
	doi = normalizeDOI(doi)
	if doi == "" {
		return ResearchPaper{}, false, nil
	}
	p, err := scanResearchPaper(d.Reader.QueryRowContext(ctx, `SELECT `+paperColumns+` FROM research_papers WHERE lower(doi)=?`, doi))
	if err == sql.ErrNoRows {
		return ResearchPaper{}, false, nil
	}
	return p, err == nil, err
}

func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (d *Database) ResearchPapers(ctx context.Context) ([]ResearchPaper, error) {
	rows, err := d.Reader.QueryContext(ctx, `SELECT `+paperColumns+` FROM research_papers ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResearchPaper{}
	for rows.Next() {
		p, err := scanResearchPaper(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *Database) SearchResearch(ctx context.Context, query string, limit int) ([]ResearchPaper, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 1 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	matchExpr, hasQuery := buildFTSQuery(query)
	if hasQuery && matchExpr == "" {
		return []ResearchPaper{}, nil
	}
	var rows *sql.Rows
	var err error
	if matchExpr == "" {
		rows, err = d.Reader.QueryContext(ctx, `SELECT `+paperColumns+` FROM research_papers ORDER BY updated_at DESC LIMIT ?`, limit)
	} else {
		rows, err = d.Reader.QueryContext(ctx, `SELECT `+qualifiedPaperColumns+` FROM research_papers p JOIN research_fts ON research_fts.rowid=p.id WHERE research_fts MATCH ? ORDER BY bm25(research_fts,6.0,2.5,1.5,3.0,1.0), p.updated_at DESC LIMIT ?`, matchExpr, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResearchPaper{}
	for rows.Next() {
		p, err := scanResearchPaper(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *Database) ResearchPaper(ctx context.Context, id int64) (ResearchPaper, error) {
	return scanResearchPaper(d.Reader.QueryRowContext(ctx, `SELECT `+paperColumns+` FROM research_papers WHERE id=?`, id))
}

type scanner interface{ Scan(...any) error }

func scanResearchPaper(row scanner) (ResearchPaper, error) {
	var p ResearchPaper
	var authors, keywords string
	err := row.Scan(&p.ID, &p.Title, &authors, &p.Abstract, &p.DOI, &p.Publication, &p.PublishedAt, &p.URL, &keywords, &p.SourceFile, &p.ReadingStatus, &p.PersonalNotes, &p.MetadataOrigin, &p.EntryType, &p.CiteKey, &p.SourceRecord, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return p, err
	}
	if authors != "" {
		if err := json.Unmarshal([]byte(authors), &p.Authors); err != nil {
			return p, fmt.Errorf("decode authors for paper %d: %w", p.ID, err)
		}
	}
	if keywords != "" {
		if err := json.Unmarshal([]byte(keywords), &p.Keywords); err != nil {
			return p, fmt.Errorf("decode keywords for paper %d: %w", p.ID, err)
		}
	}
	return p, nil
}

func (d *Database) DeleteResearchPaper(ctx context.Context, id int64) error {
	return deleteOne(ctx, d, `DELETE FROM research_papers WHERE id=?`, id)
}

func normalizeChildOrigin(o string) (string, error) {
	switch o {
	case "":
		return "manual", nil
	case "manual", "extracted", "ai":
		return o, nil
	}
	return "", errors.New("invalid origin")
}

func (d *Database) AddResearchCitation(ctx context.Context, c ResearchCitation) (ResearchCitation, error) {
	if strings.TrimSpace(c.CitationText) == "" {
		return c, errors.New("citation text is required")
	}
	var err error
	if c.Origin, err = normalizeChildOrigin(c.Origin); err != nil {
		return c, err
	}
	c.CreatedAt = formatTimestamp(time.Now().UTC())
	res, err := d.Writer.ExecContext(ctx, `INSERT INTO research_citations(paper_id,cited_paper_id,citation_text,locator,origin,created_at) VALUES(?,?,?,?,?,?)`, c.PaperID, nullID(c.CitedPaperID), c.CitationText, c.Locator, c.Origin, c.CreatedAt)
	if err != nil {
		return c, err
	}
	c.ID, err = res.LastInsertId()
	return c, err
}

func nullID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func researchCitationsTx(ctx context.Context, q queryContexter, id int64) ([]ResearchCitation, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,paper_id,COALESCE(cited_paper_id,0),citation_text,locator,origin,created_at FROM research_citations WHERE paper_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResearchCitation{}
	for rows.Next() {
		var c ResearchCitation
		if err := rows.Scan(&c.ID, &c.PaperID, &c.CitedPaperID, &c.CitationText, &c.Locator, &c.Origin, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *Database) ResearchCitations(ctx context.Context, id int64) ([]ResearchCitation, error) {
	return researchCitationsTx(ctx, d.Reader, id)
}

func (d *Database) AddResearchAnnotation(ctx context.Context, a ResearchAnnotation) (ResearchAnnotation, error) {
	if a.Page < 0 {
		return a, errors.New("page must be non-negative")
	}
	if strings.TrimSpace(a.Note) == "" {
		return a, errors.New("annotation note is required")
	}
	var err error
	if a.Origin, err = normalizeChildOrigin(a.Origin); err != nil {
		return a, err
	}
	now := formatTimestamp(time.Now().UTC())
	a.CreatedAt = now
	a.UpdatedAt = now
	res, err := d.Writer.ExecContext(ctx, `INSERT INTO research_annotations(paper_id,page,quote,note,origin,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, a.PaperID, a.Page, a.Quote, a.Note, a.Origin, now, now)
	if err != nil {
		return a, err
	}
	a.ID, err = res.LastInsertId()
	return a, err
}

func researchAnnotationsTx(ctx context.Context, q queryContexter, id int64) ([]ResearchAnnotation, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,paper_id,page,quote,note,origin,created_at,updated_at FROM research_annotations WHERE paper_id=? ORDER BY page,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResearchAnnotation{}
	for rows.Next() {
		var a ResearchAnnotation
		if err := rows.Scan(&a.ID, &a.PaperID, &a.Page, &a.Quote, &a.Note, &a.Origin, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *Database) ResearchAnnotations(ctx context.Context, id int64) ([]ResearchAnnotation, error) {
	return researchAnnotationsTx(ctx, d.Reader, id)
}

type ResearchRecord struct {
	Version     int                  `json:"version"`
	Paper       ResearchPaper        `json:"paper"`
	Citations   []ResearchCitation   `json:"citations"`
	Annotations []ResearchAnnotation `json:"annotations"`
}

func (d *Database) ResearchRecord(ctx context.Context, id int64) (ResearchRecord, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ResearchRecord{}, err
	}
	defer tx.Rollback()

	p, err := scanResearchPaper(tx.QueryRowContext(ctx, `SELECT `+paperColumns+` FROM research_papers WHERE id=?`, id))
	if err != nil {
		return ResearchRecord{}, err
	}
	c, err := researchCitationsTx(ctx, tx, id)
	if err != nil {
		return ResearchRecord{}, err
	}
	a, err := researchAnnotationsTx(ctx, tx, id)
	if err != nil {
		return ResearchRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ResearchRecord{}, err
	}
	return ResearchRecord{Version: 1, Paper: p, Citations: c, Annotations: a}, nil
}

func (d *Database) DeleteResearchCitation(ctx context.Context, paperID, id int64) error {
	return deleteOne(ctx, d, `DELETE FROM research_citations WHERE id=? AND paper_id=?`, id, paperID)
}

func (d *Database) DeleteResearchAnnotation(ctx context.Context, paperID, id int64) error {
	return deleteOne(ctx, d, `DELETE FROM research_annotations WHERE id=? AND paper_id=?`, id, paperID)
}

func deleteOne(ctx context.Context, d *Database, query string, args ...any) error {
	res, err := d.Writer.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func normalizeTimestampOrDefault(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if t, err := parseTimestamp(raw); err == nil {
		return formatTimestamp(t)
	}
	return raw
}

// RestoreResearchRecord loads a vault-stored record into the index when the paper
// is absent or the stored copy is newer. It reports whether the index changed.
func (d *Database) RestoreResearchRecord(ctx context.Context, rec ResearchRecord) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p := rec.Paper
	p.Title = strings.TrimSpace(p.Title)
	if p.ID < 1 || p.Title == "" {
		return false, errors.New("invalid research record")
	}
	var err error
	if p.ReadingStatus, err = validateReadingStatus(p.ReadingStatus); err != nil {
		return false, err
	}
	p.MetadataOrigin = originOrManual(p.MetadataOrigin)
	if !validOrigin(p.MetadataOrigin) {
		return false, errors.New("invalid metadata origin")
	}
	p.DOI = normalizeDOI(p.DOI)
	now := formatTimestamp(time.Now().UTC())
	p.CreatedAt = normalizeTimestampOrDefault(p.CreatedAt, now)
	p.UpdatedAt = normalizeTimestampOrDefault(p.UpdatedAt, p.CreatedAt)

	for i := range rec.Citations {
		origin, err := normalizeChildOrigin(rec.Citations[i].Origin)
		if err != nil {
			return false, fmt.Errorf("citation %d: %w", rec.Citations[i].ID, err)
		}
		rec.Citations[i].Origin = origin
		rec.Citations[i].CreatedAt = normalizeTimestampOrDefault(rec.Citations[i].CreatedAt, now)
	}
	for i := range rec.Annotations {
		if rec.Annotations[i].Page < 0 {
			return false, fmt.Errorf("annotation %d: page must be non-negative", rec.Annotations[i].ID)
		}
		origin, err := normalizeChildOrigin(rec.Annotations[i].Origin)
		if err != nil {
			return false, fmt.Errorf("annotation %d: %w", rec.Annotations[i].ID, err)
		}
		rec.Annotations[i].Origin = origin
		rec.Annotations[i].CreatedAt = normalizeTimestampOrDefault(rec.Annotations[i].CreatedAt, now)
		rec.Annotations[i].UpdatedAt = normalizeTimestampOrDefault(rec.Annotations[i].UpdatedAt, rec.Annotations[i].CreatedAt)
	}

	authors, err := json.Marshal(cleanStrings(p.Authors))
	if err != nil {
		return false, err
	}
	keywords, err := json.Marshal(cleanStrings(p.Keywords))
	if err != nil {
		return false, err
	}

	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var existing string
	err = tx.QueryRowContext(ctx, `SELECT updated_at FROM research_papers WHERE id=?`, p.ID).Scan(&existing)
	if err == nil {
		existingTime, eErr := parseTimestamp(existing)
		incomingTime, iErr := parseTimestamp(p.UpdatedAt)
		if eErr == nil && iErr == nil {
			if !existingTime.Before(incomingTime) {
				return false, nil
			}
		} else if existing >= p.UpdatedAt {
			return false, nil
		}
	} else if err != sql.ErrNoRows {
		return false, err
	}

	if p.DOI != "" {
		var otherID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM research_papers WHERE lower(doi)=? AND id<>?`, p.DOI, p.ID).Scan(&otherID)
		if err == nil {
			return false, fmt.Errorf("%w: %q belongs to paper %d", ErrDOIConflict, p.DOI, otherID)
		}
		if err != sql.ErrNoRows {
			return false, err
		}
	}

	if _, err = tx.ExecContext(ctx, `INSERT INTO research_papers(id,title,authors_json,abstract,doi,publication,published_at,url,keywords_json,source_file,reading_status,personal_notes,metadata_origin,entry_type,cite_key,source_record,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title,authors_json=excluded.authors_json,abstract=excluded.abstract,doi=excluded.doi,publication=excluded.publication,published_at=excluded.published_at,url=excluded.url,keywords_json=excluded.keywords_json,source_file=excluded.source_file,reading_status=excluded.reading_status,personal_notes=excluded.personal_notes,metadata_origin=excluded.metadata_origin,entry_type=excluded.entry_type,cite_key=excluded.cite_key,source_record=excluded.source_record,updated_at=excluded.updated_at`,
		p.ID, p.Title, string(authors), p.Abstract, p.DOI, p.Publication, p.PublishedAt, p.URL, string(keywords), p.SourceFile, p.ReadingStatus, p.PersonalNotes, p.MetadataOrigin, p.EntryType, p.CiteKey, p.SourceRecord, p.CreatedAt, p.UpdatedAt); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM research_citations WHERE paper_id=?`, p.ID); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM research_annotations WHERE paper_id=?`, p.ID); err != nil {
		return false, err
	}
	for _, c := range rec.Citations {
		cited := c.CitedPaperID
		if cited > 0 {
			var one int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM research_papers WHERE id=?`, cited).Scan(&one)
			if err == sql.ErrNoRows {
				cited = 0
			} else if err != nil {
				return false, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO research_citations(id,paper_id,cited_paper_id,citation_text,locator,origin,created_at) VALUES(?,?,?,?,?,?,?)`, c.ID, p.ID, nullID(cited), c.CitationText, c.Locator, c.Origin, c.CreatedAt); err != nil {
			return false, err
		}
	}
	for _, a := range rec.Annotations {
		if _, err = tx.ExecContext(ctx, `INSERT INTO research_annotations(id,paper_id,page,quote,note,origin,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, a.ID, p.ID, a.Page, a.Quote, a.Note, a.Origin, a.CreatedAt, a.UpdatedAt); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func originOrManual(o string) string {
	if o == "" {
		return "manual"
	}
	return o
}
