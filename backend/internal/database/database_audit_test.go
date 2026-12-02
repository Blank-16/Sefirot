package database

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTimestampFormatAndSorting(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "ts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Upsert(ctx, IndexedNote{
		Path:        "a.html",
		Title:       "A",
		PlainText:   "alpha",
		ContentHash: "h1",
		ContentHTML: "<p>alpha</p>",
		UpdatedAt:   "2026-05-01T10:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	d, err := db.Details(ctx, "a.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.UpdatedAt) != len(TimestampFormat) || d.UpdatedAt != "2026-05-01T10:00:00.000000000Z" {
		t.Fatalf("expected fixed-width UTC timestamp, got %q", d.UpdatedAt)
	}

	if err := db.Upsert(ctx, IndexedNote{
		Path:        "a.html",
		Title:       "A",
		PlainText:   "alpha v2",
		ContentHash: "h2",
		ContentHTML: "<p>alpha v2</p>",
		UpdatedAt:   "2026-05-01T10:01:00.5Z",
	}); err != nil {
		t.Fatal(err)
	}
	revs, err := db.Revisions(ctx, "a.html")
	if err != nil || len(revs) != 1 {
		t.Fatalf("revisions = %+v, err = %v", revs, err)
	}
	if revs[0].CreatedAt != "2026-05-01T10:00:00.000000000Z" {
		t.Fatalf("revision should stamp previous updated_at, got %q", revs[0].CreatedAt)
	}

	runID, err := db.StartAgentRun(ctx, "shell", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := db.AgentRuns(ctx, 5)
	if err != nil || len(runs) != 1 || len(runs[0].StartedAt) != len(TimestampFormat) {
		t.Fatalf("agent run timestamp not fixed-width: %+v err=%v", runs, err)
	}
	interrupted, err := db.MarkStaleAgentRunsInterrupted(ctx)
	if err != nil || interrupted != 1 {
		t.Fatalf("expected 1 interrupted run, got %d err=%v", interrupted, err)
	}
	runs, err = db.AgentRuns(ctx, 5)
	if err != nil || runs[0].ID != runID || runs[0].Status != "interrupted" || len(runs[0].EndedAt) != len(TimestampFormat) {
		t.Fatalf("unexpected interrupted run: %+v err=%v", runs, err)
	}
}

func TestBacklinksUsesIndex(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "bl.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	notes := []IndexedNote{
		{Path: "Target.html", Title: "Target Note", PlainText: "dest", Aliases: []string{"Dest Alias"}, ContentHash: "t1", ContentHTML: "<p>dest</p>"},
		{Path: "Src1.html", Title: "Source One", PlainText: "s1", Links: []string{"Target"}, ContentHash: "s1", ContentHTML: "<p>s1</p>"},
		{Path: "Src2.html", Title: "Source Two", PlainText: "s2", Links: []string{"Dest Alias"}, ContentHash: "s2", ContentHTML: "<p>s2</p>"},
		{Path: "Src3.html", Title: "Source Three", PlainText: "s3", Links: []string{"  target   note  "}, ContentHash: "s3", ContentHTML: "<p>s3</p>"},
		{Path: "Src4.html", Title: "Source Four", PlainText: "s4", Links: []string{"Unrelated"}, ContentHash: "s4", ContentHTML: "<p>s4</p>"},
	}
	if err := db.UpsertBatch(ctx, notes); err != nil {
		t.Fatal(err)
	}
	bl, err := db.Backlinks(ctx, "Target.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(bl) != 2 || bl[0].Path != "Src1.html" || bl[1].Path != "Src2.html" {
		t.Fatalf("unexpected backlinks: %+v", bl)
	}

	idx, err := db.LinkIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	candidates := idx.resolvingSlugs("Target.html")
	args := make([]any, 0, len(candidates)+1)
	for _, c := range candidates {
		args = append(args, c)
	}
	args = append(args, "Target.html")
	rows, err := db.Reader.QueryContext(ctx,
		`EXPLAIN QUERY PLAN SELECT DISTINCT l.source_path, n.title FROM links l JOIN notes n ON n.path=l.source_path WHERE l.target_slug IN (`+makePlaceholders(len(candidates))+`) AND l.source_path <> ? ORDER BY n.title COLLATE NOCASE, l.source_path`,
		args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "idx_links_target") {
		t.Fatalf("expected backlinks query plan to use idx_links_target, got:\n%s", plan.String())
	}
}

func TestGraphFocusNeighborhoodAndAIContext(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.UpsertBatch(ctx, []IndexedNote{
		{Path: "A.html", Title: "Alpha", PlainText: "a", ContentHash: "a1", ContentHTML: "<p>a</p>", Relationships: []DocumentRelationship{{Target: "B", Type: "depends-on"}}},
		{Path: "B.html", Title: "Beta", PlainText: "b", ContentHash: "b1", ContentHTML: "<p>b</p>", Relationships: []DocumentRelationship{{Target: "C", Type: "extends"}}},
		{Path: "C.html", Title: "Gamma", PlainText: "c", ContentHash: "c1", ContentHTML: "<p>c</p>"},
		{Path: "D.html", Title: "Delta", PlainText: "d", ContentHash: "d1", ContentHTML: "<p>d</p>", Relationships: []DocumentRelationship{{Target: "E", Type: "related-to"}}},
		{Path: "E.html", Title: "Epsilon", PlainText: "e", ContentHash: "e1", ContentHTML: "<p>e</p>"},
	}); err != nil {
		t.Fatal(err)
	}

	nodes, edges, err := db.Graph(ctx, "B.html")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 || len(edges) != 2 {
		t.Fatalf("focused graph B: got %d nodes (%+v), %d edges (%+v)", len(nodes), nodes, len(edges), edges)
	}
	for _, n := range nodes {
		if n.Path == "D.html" || n.Path == "E.html" {
			t.Fatalf("unrelated node %s leaked into focused graph", n.Path)
		}
	}

	nodes, edges, err = db.Graph(ctx, "missing.html")
	if err != nil || len(nodes) != 0 || len(edges) != 0 {
		t.Fatalf("missing focus should return empty graph: nodes=%d edges=%d err=%v", len(nodes), len(edges), err)
	}

	aiCtx, err := db.AIContext(ctx, "B.html")
	if err != nil {
		t.Fatal(err)
	}
	backlinks := aiCtx["backlinks"].([]ContextNote)
	outgoing := aiCtx["linkedDocuments"].([]ContextNote)
	if len(backlinks) != 1 || backlinks[0].Path != "A.html" {
		t.Fatalf("unexpected AIContext backlinks: %+v", backlinks)
	}
	if len(outgoing) != 1 || outgoing[0].Path != "C.html" {
		t.Fatalf("unexpected AIContext outgoing: %+v", outgoing)
	}
}

func TestEmbeddingsCompositePKAndFloat32Blob(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "emb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	longText := strings.Repeat("x", 15000)
	if err := db.Upsert(ctx, IndexedNote{Path: "doc.html", Title: "Doc", PlainText: longText, ContentHash: "h1", ContentHTML: "<p>doc</p>"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Upsert(ctx, IndexedNote{Path: "legacy.html", Title: "Legacy", PlainText: "old", ContentHash: "l1", ContentHTML: "<p>old</p>"}); err != nil {
		t.Fatal(err)
	}

	pending, err := db.PendingEmbeddings(ctx, "model-a", 10)
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending = %d, err = %v", len(pending), err)
	}
	for _, p := range pending {
		if p.Path == "doc.html" && len(p.PlainText) != 12000 {
			t.Fatalf("expected plain_text truncated to 12000, got %d", len(p.PlainText))
		}
	}

	vecA := []float32{0.25, -0.5, 1.0}
	vecB := []float32{0.75, 0.125, -2.0}
	if err := db.StoreEmbeddingBatch(ctx, []EmbeddingRecord{
		{Path: "doc.html", Model: "model-a", ContentHash: "h1", Vector: vecA},
		{Path: "doc.html", Model: "model-b", ContentHash: "h1", Vector: vecB},
	}); err != nil {
		t.Fatal(err)
	}

	// Legacy vector_json row should remain readable as fallback.
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO embeddings(path,model,content_hash,vector_json,updated_at) VALUES('legacy.html','model-a','l1','[1.5, -2.5]',?)`, formatTimestamp(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}

	gotA, err := db.LoadFloat32Embeddings(ctx, "model-a")
	if err != nil || len(gotA) != 2 {
		t.Fatalf("LoadFloat32Embeddings model-a: %+v err=%v", gotA, err)
	}
	gotB, err := db.LoadFloat32Embeddings(ctx, "model-b")
	if err != nil || len(gotB) != 1 || gotB[0].Path != "doc.html" {
		t.Fatalf("LoadFloat32Embeddings model-b: %+v err=%v", gotB, err)
	}
	for i, want := range vecB {
		if math.Abs(float64(gotB[0].Vector[i]-want)) > 1e-6 {
			t.Fatalf("model-b[%d] = %v, want %v", i, gotB[0].Vector[i], want)
		}
	}
	legacy64, err := db.LoadEmbeddings(ctx, "model-a")
	if err != nil || len(legacy64) != 2 {
		t.Fatalf("LoadEmbeddings model-a: %+v err=%v", legacy64, err)
	}
	// Empty and corrupt embeddings
	if err := db.StoreEmbedding(ctx, "doc.html", "empty-m", "h1", nil); err == nil {
		t.Fatal("expected empty embedding rejected in StoreEmbedding")
	}
	if err := db.StoreEmbeddingBatch(ctx, []EmbeddingRecord{{Path: "doc.html", Model: "empty-m", ContentHash: "h1"}}); err == nil {
		t.Fatal("expected empty embedding rejected in StoreEmbeddingBatch")
	}
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO embeddings(path,model,content_hash,vector_json,vector_blob,updated_at) VALUES('legacy.html','corrupt-m','l1','',X'010203',?)`, formatTimestamp(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}
	if _, err := db.LoadFloat32Embeddings(ctx, "corrupt-m"); err == nil {
		t.Fatal("expected corrupt vector_blob error in LoadFloat32Embeddings")
	}
	if _, err := db.LoadEmbeddings(ctx, "corrupt-m"); err == nil {
		t.Fatal("expected corrupt vector_blob error in LoadEmbeddings")
	}
	pendingB, err := db.PendingEmbeddings(ctx, "model-b", 10)
	if err != nil || len(pendingB) != 1 || pendingB[0].Path != "legacy.html" {
		t.Fatalf("expected only legacy.html pending for model-b, got %+v err=%v", pendingB, err)
	}
}

func TestSearchFTSColumnsSnippetAndBareBackslash(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "fts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Upsert(ctx, IndexedNote{
		Path:        "qm.html",
		Title:       "Quantum Mechanics",
		PlainText:   "Operators act on Hilbert spaces with nabla",
		Description: "Foundational wave mechanics overview",
		Headings:    []DocumentHeading{{Level: 2, Text: "Schrodinger Equation"}},
		Tags:        []string{"physics"},
		Aliases:     []string{"WaveTheory"},
		ContentHash: "q1",
		ContentHTML: "<h1>QM</h1>",
	}); err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{"Quantum", "physics", "WaveTheory", "Foundational", "Schrodinger", "∇"} {
		res, err := db.Search(ctx, q)
		if err != nil || len(res) != 1 {
			t.Fatalf("search %q: res=%+v err=%v", q, res, err)
		}
		if q != "∇" && !strings.Contains(res[0].Snippet, "<mark>") {
			t.Fatalf("expected snippet highlight for %q, got %q", q, res[0].Snippet)
		}
	}

	empty, err := db.Search(ctx, `\`)
	if err != nil {
		t.Fatalf("bare backslash must not error: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("bare backslash should return empty results, got %+v", empty)
	}

	// Title normalization collapses whitespace without path.Clean corruption.
	if err := db.Upsert(ctx, IndexedNote{
		Path:        "literal.html",
		Title:       "A / ../B",
		PlainText:   "slash title",
		ContentHash: "lt1",
		ContentHTML: "<p>slash</p>",
	}); err != nil {
		t.Fatal(err)
	}
	idx, err := db.LinkIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := idx.Resolve("  Quantum   Mechanics  "); got != "qm.html" {
		t.Fatalf("expected title lookup to resolve qm.html, got %q", got)
	}
	if got, _ := idx.Resolve("a / ../b"); got != "literal.html" {
		t.Fatalf("expected literal title lookup to resolve literal.html, got %q", got)
	}
}

func TestResearchFTSAndCaseInsensitiveDOIAndChecks(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "res.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	p1, err := db.SaveResearchPaper(ctx, ResearchPaper{
		Title:         "Attention Is All You Need",
		Authors:       []string{"Ashish Vaswani", "Noam Shazeer"},
		Abstract:      "Transduction models based solely on attention mechanisms",
		Keywords:      []string{"transformers", "nlp"},
		PersonalNotes: "Key architecture reference",
		DOI:           "10.5555/ABC.123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p1.DOI != "10.5555/abc.123" {
		t.Fatalf("expected lowercased DOI, got %q", p1.DOI)
	}

	if _, err := db.SaveResearchPaper(ctx, ResearchPaper{Title: "Dup", DOI: "10.5555/abc.123"}); !errors.Is(err, ErrDOIConflict) {
		t.Fatalf("expected ErrDOIConflict on duplicate case-insensitive DOI, got %v", err)
	}
	found, ok, err := db.FindPaperByDOI(ctx, "10.5555/AbC.123")
	if err != nil || !ok || found.ID != p1.ID {
		t.Fatalf("FindPaperByDOI case-insensitive failed: ok=%v err=%v", ok, err)
	}

	for _, q := range []string{"Attention", "Vaswani", "Transduction", "transformers", "architecture"} {
		hits, err := db.SearchResearch(ctx, q, 10)
		if err != nil || len(hits) != 1 || hits[0].ID != p1.ID {
			t.Fatalf("SearchResearch %q: hits=%+v err=%v", q, hits, err)
		}
	}
	if empty, err := db.SearchResearch(ctx, `\`, 10); err != nil || len(empty) != 0 {
		t.Fatalf("SearchResearch bare backslash: %+v err=%v", empty, err)
	}

	// RestoreResearchRecord validation and DOI conflict
	_, err = db.RestoreResearchRecord(ctx, ResearchRecord{
		Paper: ResearchPaper{ID: 99, Title: "Other", DOI: "10.5555/ABC.123", ReadingStatus: "unread", MetadataOrigin: "manual"},
	})
	if !errors.Is(err, ErrDOIConflict) {
		t.Fatalf("expected ErrDOIConflict, got %v", err)
	}
	_, err = db.RestoreResearchRecord(ctx, ResearchRecord{
		Paper: ResearchPaper{ID: 100, Title: "Bad Origin", MetadataOrigin: "bogus"},
	})
	if err == nil {
		t.Fatal("expected invalid origin rejection in RestoreResearchRecord")
	}

	// Direct SQL CHECK constraints
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO research_papers(title,reading_status,created_at,updated_at) VALUES('x','invalid','2026-01-01T00:00:00.000000000Z','2026-01-01T00:00:00.000000000Z')`); err == nil {
		t.Fatal("expected SQL CHECK constraint on reading_status")
	}
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO research_annotations(paper_id,page,note,created_at,updated_at) VALUES(?, -1, 'bad', '2026-01-01T00:00:00.000000000Z','2026-01-01T00:00:00.000000000Z')`, p1.ID); err == nil {
		t.Fatal("expected SQL CHECK constraint on page >= 0")
	}
}

func TestRenameAmbiguitySafetyAndOrphanCollisions(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "ren.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.UpsertBatch(ctx, []IndexedNote{
		{Path: "FolderA/Intro.html", Title: "Intro A", PlainText: "a1", ContentHash: "a1", ContentHTML: "<p>a1</p>"},
		{Path: "FolderB/Intro.html", Title: "Intro B", PlainText: "b1", ContentHash: "b1", ContentHTML: "<p>b1</p>"},
		{Path: "Caller.html", Title: "Caller", PlainText: "c", ContentHash: "c1", ContentHTML: "<p>c</p>", Links: []string{"Intro", "FolderA/Intro"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Create orphan revision and embedding at the destination path.
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO revisions(path,content_hash,content_html,created_at) VALUES('FolderA/Renamed.html','orphan','<p>orphan</p>','2026-01-01T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.StoreEmbeddingBatch(ctx, []EmbeddingRecord{
		{Path: "FolderA/Renamed.html", Model: "m1", ContentHash: "orphan", Vector: []float32{9, 9}},
		{Path: "FolderA/Intro.html", Model: "m1", ContentHash: "a1", Vector: []float32{1, 2}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SnapshotRevision(ctx, "FolderA/Intro.html"); err != nil {
		t.Fatal(err)
	}

	if err := db.Rename(ctx, "FolderA/Intro.html", "FolderA/Renamed.html"); err != nil {
		t.Fatalf("rename failed: %v", err)
	}

	var baseCount, fullNewCount int
	if err := db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE source_path='Caller.html' AND target_slug='intro'`).Scan(&baseCount); err != nil {
		t.Fatal(err)
	}
	if err := db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE source_path='Caller.html' AND target_slug='foldera/renamed'`).Scan(&fullNewCount); err != nil {
		t.Fatal(err)
	}
	if baseCount != 1 || fullNewCount != 1 {
		t.Fatalf("expected ambiguous basename 'intro' preserved (got %d) and full path rewritten to 'foldera/renamed' (got %d)", baseCount, fullNewCount)
	}

	revs, err := db.Revisions(ctx, "FolderA/Renamed.html")
	if err != nil || len(revs) != 1 || revs[0].ContentHash != "a1" {
		t.Fatalf("orphan revision should not interleave: %+v err=%v", revs, err)
	}
	embs, err := db.LoadFloat32Embeddings(ctx, "m1")
	if err != nil || len(embs) != 1 || embs[0].Path != "FolderA/Renamed.html" || embs[0].Vector[0] != 1 {
		t.Fatalf("expected renamed embedding preserved cleanly, got %+v err=%v", embs, err)
	}

	// Renaming a missing note must return sql.ErrNoRows without deleting orphans at destination.
	if _, err := db.Writer.ExecContext(ctx, `INSERT INTO revisions(path,content_hash,content_html,created_at) VALUES('TargetOrphan.html','keep','<p>keep</p>','2026-01-01T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Rename(ctx, "DoesNotExist.html", "TargetOrphan.html"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows for missing source rename, got %v", err)
	}
	keptRevs, err := db.Revisions(ctx, "TargetOrphan.html")
	if err != nil || len(keptRevs) != 1 || keptRevs[0].ContentHash != "keep" {
		t.Fatalf("missing-source rename must not delete destination orphans: %+v err=%v", keptRevs, err)
	}
}

func TestRevisionsGzipRoundTripAndToggles(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "gz.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	largeV1 := "<html><body>" + strings.Repeat("Paragraph content for compression test. ", 30) + "</body></html>"
	largeV2 := "<html><body>" + strings.Repeat("Updated version content for compression. ", 30) + "</body></html>"

	if err := db.Upsert(ctx, IndexedNote{Path: "big.html", Title: "Big", PlainText: "v1", ContentHash: "h1", ContentHTML: largeV1}); err != nil {
		t.Fatal(err)
	}
	if err := db.SnapshotRevision(ctx, "big.html"); err != nil {
		t.Fatal(err)
	}
	revs, err := db.Revisions(ctx, "big.html")
	if err != nil || len(revs) != 1 {
		t.Fatalf("revs = %+v err=%v", revs, err)
	}
	var raw []byte
	if err := db.Reader.QueryRowContext(ctx, `SELECT content_html FROM revisions WHERE id=?`, revs[0].ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) < 2 || raw[0] != 0x1f || raw[1] != 0x8b {
		t.Fatalf("expected gzip magic bytes 0x1f 0x8b, got %x", raw[:min(4, len(raw))])
	}
	got, err := db.RevisionContent(ctx, revs[0].ID, "big.html")
	if err != nil || got != largeV1 {
		t.Fatalf("gzip round-trip mismatch: err=%v len=%d want=%d", err, len(got), len(largeV1))
	}

	// Legacy uncompressed row must still decode cleanly.
	res, err := db.Writer.ExecContext(ctx, `INSERT INTO revisions(path,content_hash,content_html,created_at) VALUES('plain.html','p1','<h1>legacy</h1>',?)`, formatTimestamp(time.Now().UTC()))
	if err != nil {
		t.Fatal(err)
	}
	legacyID, _ := res.LastInsertId()
	plainGot, err := db.RevisionContent(ctx, legacyID, "plain.html")
	if err != nil || plainGot != "<h1>legacy</h1>" {
		t.Fatalf("legacy revision decode failed: %q err=%v", plainGot, err)
	}

	// Toggle A -> B -> A must preserve history while consecutive duplicate hash skips.
	if err := db.SnapshotRevision(ctx, "big.html"); err != nil { // duplicate h1 -> skipped
		t.Fatal(err)
	}
	if err := db.Upsert(ctx, IndexedNote{Path: "big.html", Title: "Big", PlainText: "v2", ContentHash: "h2", ContentHTML: largeV2}); err != nil {
		t.Fatal(err)
	}
	if err := db.SnapshotRevision(ctx, "big.html"); err != nil { // h2 -> recorded
		t.Fatal(err)
	}
	if err := db.Upsert(ctx, IndexedNote{Path: "big.html", Title: "Big", PlainText: "v1", ContentHash: "h1", ContentHTML: largeV1}); err != nil {
		t.Fatal(err)
	}
	if err := db.SnapshotRevision(ctx, "big.html"); err != nil { // non-latest duplicate h1 -> recorded
		t.Fatal(err)
	}
	revs, err = db.Revisions(ctx, "big.html")
	if err != nil || len(revs) != 3 {
		t.Fatalf("expected 3 revisions across toggle h1->h2->h1, got %d (%+v)", len(revs), revs)
	}
}

func TestQuickCheckAndFreshNoReindex(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "qc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if db.ReindexRequired(ctx) {
		t.Fatal("fresh empty database must not set reindex_required")
	}
	if err := db.Upsert(ctx, IndexedNote{Path: "ok.html", Title: "OK", PlainText: "healthy", ContentHash: "ok1", ContentHTML: "<p>ok</p>"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveResearchPaper(ctx, ResearchPaper{Title: "Healthy paper"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QuickCheck(ctx); err != nil {
		t.Fatalf("QuickCheck failed on healthy db: %v", err)
	}
}

func TestWindowsSQLiteURIAndBackupSafety(t *testing.T) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	driveURI := sqliteURI(`C:\Users\me\index.db`, "windows", q)
	if !strings.HasPrefix(driveURI, "file:///C:/Users/me/index.db?") {
		t.Fatalf("unexpected Windows drive URI: %s", driveURI)
	}
	uncURI := sqliteURI(`\\server\share\vault\index.db`, "windows", q)
	if !strings.HasPrefix(uncURI, "file://server/share/vault/index.db?") {
		t.Fatalf("unexpected Windows UNC URI: %s", uncURI)
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "index[test].db")
	db, err := OpenDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Upsert(context.Background(), IndexedNote{Path: "a.html", Title: "A", PlainText: "a", ContentHash: "1", ContentHTML: "<p>a</p>"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := db.backup(context.Background(), i+1); err != nil {
			t.Fatalf("backup %d failed: %v", i+1, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	bakCount := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "index[test].db.pre-v") && strings.HasSuffix(e.Name(), ".bak") {
			bakCount++
		}
	}
	if bakCount != 3 {
		t.Fatalf("expected 3 retained backups for metachar filename, got %d", bakCount)
	}
}

func TestNoteStatsAndUpsertSkipsUnchangedDerivedRows(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	note := IndexedNote{
		Path:        "s.html",
		Title:       "Stat",
		PlainText:   "body",
		ContentHash: "hash-s",
		ContentHTML: "<p>body</p>",
		FileSize:    123,
		MtimeNs:     456789,
		Links:       []string{"Other"},
		Tags:        []string{"math"},
		Aliases:     []string{"Alt"},
	}
	if err := db.Upsert(ctx, note); err != nil {
		t.Fatal(err)
	}
	stats, err := db.NoteStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := stats["s.html"]; !ok || st.ContentHash != "hash-s" || st.FileSize != 123 || st.MtimeNs != 456789 {
		t.Fatalf("unexpected NoteStats: %+v", stats)
	}

	// Remove derived row directly and confirm Upsert skips rewriting when unchanged.
	if _, err := db.Writer.ExecContext(ctx, `DELETE FROM links WHERE source_path='s.html'`); err != nil {
		t.Fatal(err)
	}
	note.FileSize = 124
	if err := db.Upsert(ctx, note); err != nil {
		t.Fatal(err)
	}
	var linkCount int
	if err := db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE source_path='s.html'`).Scan(&linkCount); err != nil {
		t.Fatal(err)
	}
	if linkCount != 0 {
		t.Fatalf("expected unchanged Upsert to skip rewriting links, got %d", linkCount)
	}
	stats, _ = db.NoteStats(ctx)
	if stats["s.html"].FileSize != 124 {
		t.Fatalf("expected file_size updated even when derived rows skipped, got %d", stats["s.html"].FileSize)
	}

	// Unicode-safe Rename ambiguity check and alias diff check
	if err := db.UpsertBatch(ctx, []IndexedNote{
		{Path: "A/\u00c9cole.html", Title: "Ecole A", PlainText: "a", ContentHash: "ua1", ContentHTML: "<p>a</p>"},
		{Path: "B/\u00e9cole.html", Title: "Ecole B", PlainText: "b", ContentHash: "ub1", ContentHTML: "<p>b</p>"},
		{Path: "UniCaller.html", Title: "Caller", PlainText: "c", ContentHash: "uc1", ContentHTML: "<p>c</p>", Links: []string{"\u00e9cole", "A/\u00c9cole"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Rename(ctx, "A/\u00c9cole.html", "A/School.html"); err != nil {
		t.Fatal(err)
	}
	var uniBase int
	if err := db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE source_path='UniCaller.html' AND target_slug=?`, "\u00e9cole").Scan(&uniBase); err != nil {
		t.Fatal(err)
	}
	if uniBase != 1 {
		t.Fatalf("expected Unicode ambiguous basename preserved, got %d", uniBase)
	}

	// Alias collision with spaces must still rewrite derived rows when aliases change.
	if err := db.Upsert(ctx, IndexedNote{Path: "s.html", Title: "Stat", PlainText: "body", ContentHash: "hash-s", ContentHTML: "<p>body</p>", Aliases: []string{"wave theory"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Upsert(ctx, IndexedNote{Path: "s.html", Title: "Stat", PlainText: "body", ContentHash: "hash-s", ContentHTML: "<p>body</p>", Aliases: []string{"wave", "theory"}}); err != nil {
		t.Fatal(err)
	}
	var aliasCount int
	if err := db.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM note_aliases WHERE path='s.html'`).Scan(&aliasCount); err != nil {
		t.Fatal(err)
	}
	if aliasCount != 2 {
		t.Fatalf("expected aliases rewritten when split from 'wave theory' to ['wave','theory'], got %d", aliasCount)
	}
}

func TestUpgradeLegacyV3Schema(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "legacy_v3.db")
	raw, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	setup := []string{
		`CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT UNIQUE NOT NULL, title TEXT NOT NULL, plain_text TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '', summary_short TEXT NOT NULL DEFAULT '', summary_detail TEXT NOT NULL DEFAULT '', headings_json TEXT NOT NULL DEFAULT '[]', description TEXT NOT NULL DEFAULT '', doc_type TEXT NOT NULL DEFAULT 'note', tags_json TEXT NOT NULL DEFAULT '[]', content_hash TEXT NOT NULL DEFAULT '', content_html TEXT NOT NULL DEFAULT '', math_text TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		`CREATE TABLE note_tags (path TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(path,tag))`,
		`CREATE TABLE note_aliases (path TEXT NOT NULL, alias_slug TEXT NOT NULL, PRIMARY KEY(path,alias_slug))`,
		`CREATE TABLE links (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, PRIMARY KEY(source_path,target_slug))`,
		`CREATE TABLE relationships (source_path TEXT NOT NULL, target_slug TEXT NOT NULL, relation_type TEXT NOT NULL, PRIMARY KEY(source_path,target_slug,relation_type))`,
		`CREATE TABLE revisions (id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL, content_hash TEXT NOT NULL, content_html TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE embeddings (path TEXT PRIMARY KEY, model TEXT NOT NULL, content_hash TEXT NOT NULL, vector_json TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE agent_runs (id INTEGER PRIMARY KEY AUTOINCREMENT, profile TEXT NOT NULL, working_directory TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, exit_code INTEGER NOT NULL DEFAULT -1)`,
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`,
		`CREATE TABLE research_papers (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, authors_json TEXT NOT NULL DEFAULT '[]', abstract TEXT NOT NULL DEFAULT '', doi TEXT NOT NULL DEFAULT '', publication TEXT NOT NULL DEFAULT '', published_at TEXT NOT NULL DEFAULT '', url TEXT NOT NULL DEFAULT '', keywords_json TEXT NOT NULL DEFAULT '[]', source_file TEXT NOT NULL DEFAULT '', reading_status TEXT NOT NULL DEFAULT 'unread', personal_notes TEXT NOT NULL DEFAULT '', metadata_origin TEXT NOT NULL DEFAULT 'manual', entry_type TEXT NOT NULL DEFAULT '', cite_key TEXT NOT NULL DEFAULT '', source_record TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE UNIQUE INDEX idx_research_doi ON research_papers(doi) WHERE doi <> ''`,
		`CREATE TABLE research_citations (id INTEGER PRIMARY KEY AUTOINCREMENT, paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE, cited_paper_id INTEGER REFERENCES research_papers(id) ON DELETE SET NULL, citation_text TEXT NOT NULL, locator TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT 'manual', created_at TEXT NOT NULL)`,
		`CREATE TABLE research_annotations (id INTEGER PRIMARY KEY AUTOINCREMENT, paper_id INTEGER NOT NULL REFERENCES research_papers(id) ON DELETE CASCADE, page INTEGER NOT NULL DEFAULT 0, quote TEXT NOT NULL DEFAULT '', note TEXT NOT NULL, origin TEXT NOT NULL DEFAULT 'manual', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE INDEX idx_notes_path ON notes(path)`,
		`CREATE INDEX idx_revisions_path_created ON revisions(path, created_at DESC)`,
		`CREATE INDEX idx_agent_runs_started ON agent_runs(started_at DESC)`,
		`CREATE INDEX idx_embeddings_model ON embeddings(model)`,
		`CREATE VIRTUAL TABLE notes_fts USING fts5(title, plain_text, math_text, content='notes', content_rowid='id')`,
		`INSERT INTO schema_migrations(version,name,applied_at) VALUES(1,'research provenance','2026-01-01T00:00:00Z'),(2,'note aliases and reindex flag','2026-01-01T00:00:00Z'),(3,'math-aware full-text column','2026-01-01T00:00:00Z')`,
		`INSERT INTO notes(path,title,plain_text,tags_json,headings_json,description,content_hash,content_html,updated_at) VALUES('old.html','Old Note','legacy body','["legacytag"]','[{"level":1,"text":"OldHeading"}]','old desc','oh1','<h1>old</h1>','2026-01-01T00:00:00Z')`,
		`INSERT INTO note_aliases(path,alias_slug) VALUES('old.html','oldalias')`,
		`INSERT INTO embeddings(path,model,content_hash,vector_json,updated_at) VALUES('old.html','legacy-m','oh1','[0.5, 1.5]','2026-01-01T00:00:00Z')`,
		`INSERT INTO research_papers(title,doi,created_at,updated_at) VALUES('Legacy Research','10.1000/UPPER','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	}
	for _, s := range setup {
		if _, err := raw.ExecContext(ctx, s); err != nil {
			raw.Close()
			t.Fatalf("%s: %v", s, err)
		}
	}
	raw.Close()

	db, err := OpenDatabase(file)
	if err != nil {
		t.Fatalf("upgrade v3 failed: %v", err)
	}
	defer db.Close()

	if err := db.QuickCheck(ctx); err != nil {
		t.Fatalf("QuickCheck after v3 upgrade: %v", err)
	}
	for _, q := range []string{"legacytag", "oldalias", "old desc", "OldHeading"} {
		res, err := db.Search(ctx, q)
		if err != nil || len(res) != 1 {
			t.Fatalf("backfilled FTS query %q failed: res=%+v err=%v", q, res, err)
		}
	}
	embs, err := db.LoadFloat32Embeddings(ctx, "legacy-m")
	if err != nil || len(embs) != 1 || embs[0].Vector[0] != 0.5 {
		t.Fatalf("legacy embedding lost during upgrade: %+v err=%v", embs, err)
	}
	paper, ok, err := db.FindPaperByDOI(ctx, "10.1000/upper")
	if err != nil || !ok || paper.DOI != "10.1000/upper" {
		t.Fatalf("expected lowercased DOI after upgrade: %+v ok=%v err=%v", paper, ok, err)
	}
	rhits, err := db.SearchResearch(ctx, "Legacy", 10)
	if err != nil || len(rhits) != 1 {
		t.Fatalf("expected research_fts backfilled after upgrade: %+v err=%v", rhits, err)
	}
}
