package indexing

import (
	"context"
	"html"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sefirot/internal/database"
)

func TestExtractHTMLDetailsSkipsExecutableAndStyleText(t *testing.T) {
	raw := []byte(`<!doctype html><html><head><title>Systems Design</title><meta content="A compact systems overview." name="description"><meta name="vault:type" content="concept"><meta name="keywords" content="systems, architecture"></head><body><h1>Systems</h1><p>Replication and consensus.</p><script>secretToken()</script><style>.hidden{color:red}</style><a data-relation="depends-on" data-wikilink="Consensus">Consensus</a></body></html>`)
	title, plain, links, rels, meta, err := ExtractHTMLDetails(raw)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Systems Design" {
		t.Fatalf("title = %q", title)
	}
	if strings.Contains(plain, "secretToken") || strings.Contains(plain, "color:red") {
		t.Fatalf("executable/style text leaked into index: %q", plain)
	}
	if len(links) != 1 || links[0] != "Consensus" {
		t.Fatalf("links = %#v", links)
	}
	if len(rels) != 1 || rels[0].Type != "depends-on" {
		t.Fatalf("relationships = %#v", rels)
	}
	if meta.DocType != "concept" || len(meta.Tags) != 2 || meta.Description == "" || len(meta.Headings) != 1 || meta.Headings[0].Level != 1 {
		t.Fatalf("metadata = %#v", meta)
	}
}

func TestExtractHTMLDetailsInlineSpacingAndEmptyDocType(t *testing.T) {
	raw := []byte(`<!doctype html><html><body><h1><b>He</b>llo</h1><p><b>he</b>llo <i>world</i>!</p><p>Next</p></body></html>`)
	title, plain, _, _, meta, err := ExtractHTMLDetails(raw)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Hello" {
		t.Fatalf("title = %q, want Hello", title)
	}
	if plain != "Hello hello world! Next" {
		t.Fatalf("plain = %q", plain)
	}
	if meta.DocType != "" {
		t.Fatalf("DocType = %q, want empty when meta tag absent", meta.DocType)
	}
}

func TestSafeRelativePath(t *testing.T) {
	invalid := []string{
		"../outside.html",
		"/etc/passwd",
		`C:\\Windows\\x.html`,
		"a/../../b.html",
		"CON",
		"con.html",
		"NUL.txt",
		"com1",
		"LPT9.md",
		"dir/aux .html",
		"dir/trailing.",
		"dir /file.html",
		"bad\nname.html",
		"bad\x1fname.html",
		"bad\x00name.html",
		"bad\x7fname.html",
	}
	for _, input := range invalid {
		if _, err := SafeRelativePath(input); err == nil {
			t.Errorf("expected %q to be rejected", input)
		}
	}
	for _, input := range []string{`Engineering\\Systems.html`, "console.html", "com10.html"} {
		if _, err := SafeRelativePath(input); err != nil {
			t.Errorf("expected %q to be allowed, got %v", input, err)
		}
	}
	got, err := SafeRelativePath(`Engineering\\Systems.html`)
	if err != nil || got != "Engineering/Systems.html" {
		t.Fatalf("normalized path = %q, err=%v", got, err)
	}
}

func TestMarkdownSourceRoundTrip(t *testing.T) {
	source := "# Topic\n\nSee [[Other Note]] and ![[assets/my image?v=1%.png]]."
	rendered, links, err := RenderMarkdown(source)
	if err != nil {
		t.Fatal(err)
	}
	decoded, ok := ExtractMarkdownSource([]byte(rendered))
	if !ok || decoded != source {
		t.Fatalf("source round trip failed: %q", decoded)
	}
	if len(links) != 1 || links[0] != "Other Note" {
		t.Fatalf("links = %#v", links)
	}
	if !strings.Contains(rendered, `<title>Topic</title>`) {
		t.Fatalf("heading title missing from rendered HTML: %s", rendered)
	}
	if !strings.Contains(rendered, `/vault-assets/assets/my%20image%3Fv=1%25.png`) {
		t.Fatalf("asset path not URL-escaped properly: %s", rendered)
	}
	if got := escapeAssetPath("assets/my image#1?.png"); got != "assets/my%20image%231%3F.png" {
		t.Fatalf("escapeAssetPath = %q", got)
	}
	if markdownEngine() != markdownEngine() {
		t.Fatal("markdownEngine must return a singleton")
	}
}

func TestSummarizeDocument(t *testing.T) {
	if got := database.SummarizeDocument("  "); got != "No summary available yet." {
		t.Fatalf("empty summary = %q", got)
	}
	words := strings.Repeat("word ", 60)
	got := database.SummarizeDocument(words)
	if len(strings.Fields(got)) != 42 {
		t.Fatalf("expected 42 words, got %d", len(strings.Fields(got)))
	}
}

func TestEmptyMarkdownNoteIsStillMarkdown(t *testing.T) {
	doc, _, err := RenderMarkdown("")
	if err != nil {
		t.Fatal(err)
	}
	source, ok := ExtractMarkdownSource([]byte(doc))
	if !ok || source != "" {
		t.Fatalf("empty markdown note lost its mode: ok=%v source=%q", ok, source)
	}
}

func TestMarkdownPreservesMathSource(t *testing.T) {
	cases := map[string][]string{
		"Inline $x_1 + y_1 = a*b$ done":                        {`$x_1 + y_1 = a*b$`},
		"Block:\n\n$$\n\\sum_{i=1}^n a_i\n$$\n":                {"$$\n\\sum_{i=1}^n a_i\n$$"},
		`Paren \(a_b\) and \[ c_d \]`:                          {`\(a_b\)`, `\[ c_d \]`},
		`Escaped \$5 stays`:                                    {`\$5`},
		"Matrix $\\begin{pmatrix}1&2\\\\3&4\\end{pmatrix}$ ok": {`$\begin{pmatrix}1&2\\3&4\end{pmatrix}$`},
	}
	for src, wants := range cases {
		doc, _, err := RenderMarkdown(src)
		if err != nil {
			t.Fatal(err)
		}
		body := doc[strings.Index(doc, "<body>"):]
		for _, want := range wants {
			if !strings.Contains(body, html.EscapeString(want)) {
				t.Errorf("source %q: math %q not preserved in %q", src, want, body)
			}
		}
		if strings.Contains(body, "<em>") || strings.Contains(body, "<strong>") {
			t.Errorf("source %q: math was parsed as emphasis: %q", src, body)
		}
	}
}

func TestCurrencyIsNotMath(t *testing.T) {
	doc, _, err := RenderMarkdown("It costs $5 and later $10 in *total*.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "<em>total</em>") || !strings.Contains(doc, "$5 and later $10") {
		t.Fatalf("currency mangled: %s", doc)
	}
}

func TestUnterminatedMathFallsBack(t *testing.T) {
	doc, _, err := RenderMarkdown("Start $$ never closed\n\nnext *para*")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, "<em>para</em>") {
		t.Fatalf("unterminated display math swallowed content: %s", doc)
	}
}

func TestForcedReindexRepopulatesDerivedData(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	db, err := database.OpenDatabase(filepath.Join(dir, "..", filepath.Base(dir)+".db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	doc, _, err := RenderMarkdown("---\naliases: [Alt Name]\n---\n# Heading\n\ntext")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "n.html"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RebuildIndex(root, db); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		var n int
		if err := db.Reader.QueryRow(`SELECT count(*) FROM note_aliases`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("aliases not indexed: %d", count())
	}
	db.Writer.Exec(`DELETE FROM note_aliases`)
	if err := RebuildIndex(root, db); err != nil {
		t.Fatal(err)
	}
	if count() != 0 {
		t.Fatal("an unchanged file must not be reindexed without the flag")
	}
	db.Writer.Exec(`INSERT OR REPLACE INTO meta(key,value) VALUES('reindex_required','1')`)
	if err := RebuildIndex(root, db); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatal("forced reindex must rebuild derived data")
	}
	if db.ReindexRequired(context.Background()) {
		t.Fatal("flag must clear after a clean reindex")
	}
}

func TestFrontMatterParsing(t *testing.T) {
	front, body := ParseFrontMatter("---\ntitle: \"A: B\"\naliases:\n  - one\n  - two\ntags: [x, \"y z\"]\n---\nbody")
	if body != "body" || front.first("title") != "A: B" || len(front.list("aliases")) != 2 || len(front.list("tags")) != 2 {
		t.Fatalf("parsed %v / %q", front, body)
	}
	for _, src := range []string{"no front matter", "---\nunterminated: yes\nbody", "---\n  bad indent: x\n---\nbody"} {
		if f, b := ParseFrontMatter(src); f != nil || b != src {
			t.Errorf("%q should pass through unchanged", src)
		}
	}
}

func TestFrontMatterNormalizesTagsAndHandlesCRLF(t *testing.T) {
	front, body := ParseFrontMatter("---\r\ntype: theorem\r\ntags: [Beta, alpha, BETA, gamma]\r\n---\r\nbody")
	if body != "body" || front.first("type") != "theorem" {
		t.Fatalf("parsed %v / %q", front, body)
	}
	want := []string{"alpha", "beta", "gamma"}
	if got := front.list("tags"); !reflect.DeepEqual(got, want) {
		t.Fatalf("tags = %v, want %v", got, want)
	}
}

func TestMultilineParenMathAndEscapedDisplayDollars(t *testing.T) {
	src := "Inline multiline \\(a_1 +\nb_1\\) and display:\n\n$$\\$$ x^2$$\n\nand \\\\$$y^2$$\n"
	doc, _, err := RenderMarkdown(src)
	if err != nil {
		t.Fatal(err)
	}
	body := doc[strings.Index(doc, "<body>"):]
	for _, want := range []string{`\(a_1 +` + "\n" + `b_1\)`, `$$\$$ x^2$$`} {
		if !strings.Contains(body, html.EscapeString(want)) {
			t.Errorf("math %q not preserved in %q", want, body)
		}
	}
	if strings.Contains(body, "<em>") {
		t.Errorf("math parsed as emphasis: %q", body)
	}
	doc2, _, err := RenderMarkdown("$$a \\\\$$ *ok*")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc2, "<em>ok</em>") {
		t.Fatalf("even backslash before $$ should close display math: %s", doc2)
	}
	emptyParen, _, err := RenderMarkdown(`a \(\) b`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(emptyParen, "a () b") {
		t.Fatalf("empty paren math should not be parsed as math node: %s", emptyParen)
	}
}

func TestIndexFileUsesFixedWidthUTCAndMergesTags(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	db, err := database.OpenDatabase(filepath.Join(dir, "..", filepath.Base(dir)+"-utc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	doc, _, err := RenderMarkdown("---\ntype: proof\ntags: [Zeta, alpha, ALPHA]\n---\n# Title\n\nBody")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "proof.html"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := IndexFile(root, db, "proof.html"); err != nil {
		t.Fatal(err)
	}
	var docType, tagsJSON, updatedAt string
	if err := db.Reader.QueryRow(`SELECT doc_type, tags_json, updated_at FROM notes WHERE path='proof.html'`).Scan(&docType, &tagsJSON, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if docType != "proof" {
		t.Fatalf("doc_type = %q, want proof", docType)
	}
	if tagsJSON != `["alpha","zeta"]` {
		t.Fatalf("tags_json = %q, want [\"alpha\",\"zeta\"]", tagsJSON)
	}
	if len(updatedAt) != len(TimestampFormat) {
		t.Fatalf("updated_at = %q (len %d), want fixed-width %q", updatedAt, len(updatedAt), TimestampFormat)
	}
	if _, err := time.Parse(TimestampFormat, updatedAt); err != nil {
		t.Fatalf("updated_at not parseable as %q: %v", TimestampFormat, err)
	}
}

func TestReindexFlagClearsDespitePermanentFailureAndContextCancels(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	db, err := database.OpenDatabase(filepath.Join(dir, "..", filepath.Base(dir)+"-fail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	bad, err := os.Create(filepath.Join(dir, "huge.html"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.Truncate((32 << 20) + 1); err != nil {
		bad.Close()
		t.Fatal(err)
	}
	bad.Close()

	if _, err := db.Writer.Exec(`INSERT OR REPLACE INTO meta(key,value) VALUES('reindex_required','1')`); err != nil {
		t.Fatal(err)
	}
	if err := RebuildIndex(root, db); err != nil {
		t.Fatal(err)
	}
	if db.ReindexRequired(context.Background()) {
		t.Fatal("reindex_required must clear after attempting all files even when one fails permanently")
	}

	if _, err := db.Writer.Exec(`INSERT OR REPLACE INTO meta(key,value) VALUES('reindex_required','1')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RebuildIndexContext(ctx, root, db); err == nil {
		t.Fatal("expected cancelled context error")
	}
	if !db.ReindexRequired(context.Background()) {
		t.Fatal("cancelled reindex must keep reindex_required set")
	}
}

func TestWatcherCloseCancelsCleanly(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	db, err := database.OpenDatabase(filepath.Join(dir, "..", filepath.Base(dir)+"-watch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w, err := StartWatcher(root, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "live.html"), []byte("<h1>Live</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
