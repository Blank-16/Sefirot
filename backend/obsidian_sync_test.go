package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sefirot/internal/indexing"
)

func (a *testApp) doToken(t *testing.T, method, url string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:43999"+url, &buf)
	req.Host = "127.0.0.1:43999"
	req.Header.Set("X-Vault-Token", a.terminalToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	var out map[string]any
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func writeFile(t *testing.T, base, rel, content string) {
	t.Helper()
	full := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFileStr(t *testing.T, base, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestObsidianSyncImportExportAndSkipRawHTML(t *testing.T) {
	a := newTestApp(t)
	obs := t.TempDir()

	obsNote := "---\ntitle: From Obsidian\ntags: [study]\n---\n# Heading\n\nLink to [[Other]] and $x^2$.\n"
	writeFile(t, obs, "Notes/Alpha.md", obsNote)
	writeFile(t, obs, ".obsidian/app.json", "{}")
	writeFile(t, obs, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, obs, ".trash/Old.md", "# trash\n")
	writeFile(t, obs, ".hidden.md", "# hidden\n")

	expect(t, firstOf(a.save(t, "Sefirot/Beta.html", "# Beta\n\nRound trip text.\n", nil)), 200)
	expect(t, firstOf(a.save(t, "Raw.html", "<!doctype html><html><body>Raw only</body></html>", map[string]any{"isMarkdown": false})), 200)
	writeFile(t, a.vaultDir, ".obsidian/ignored.html", "<html><body>ignored</body></html>")

	rec, _ := a.doToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs, "syncAssets": false})
	expect(t, rec, 200)

	rec, out := a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync", "dryRun": false})
	expect(t, rec, 200)

	imported := toStringSlice(out["imported"])
	exported := toStringSlice(out["exported"])
	skipped := toStringSlice(out["skippedRawHtml"])
	if len(imported) != 1 || imported[0] != "Notes/Alpha.html" {
		t.Fatalf("unexpected imported: %v", imported)
	}
	if len(exported) != 1 || exported[0] != "Sefirot/Beta.md" {
		t.Fatalf("unexpected exported: %v", exported)
	}
	if len(skipped) != 1 || skipped[0] != "Raw.html" {
		t.Fatalf("unexpected skippedRawHtml: %v", skipped)
	}

	rawAlpha := readFileStr(t, a.vaultDir, "Notes/Alpha.html")
	mdAlpha, ok := indexing.ExtractMarkdownSource([]byte(rawAlpha))
	if !ok || mdAlpha != obsNote {
		t.Fatalf("markdown round-trip mismatch: ok=%v got=%q", ok, mdAlpha)
	}
	gotBeta := readFileStr(t, obs, "Sefirot/Beta.md")
	if gotBeta != "# Beta\n\nRound trip text.\n" {
		t.Fatalf("exported beta mismatch: %q", gotBeta)
	}
	if _, err := os.Stat(filepath.Join(obs, ".sefirot")); !os.IsNotExist(err) {
		t.Fatalf("must not create .sefirot inside Obsidian vault")
	}
	if _, err := os.Stat(filepath.Join(a.vaultDir, ".obsidian", "app.json")); !os.IsNotExist(err) {
		t.Fatalf("must not import .obsidian")
	}

	var count int
	if err := a.db.Reader.QueryRow(`SELECT COUNT(*) FROM notes WHERE path = 'Notes/Alpha.html'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("imported note was not indexed: count=%d err=%v", count, err)
	}
}

func TestObsidianSyncTwoWayAndConflicts(t *testing.T) {
	a := newTestApp(t)
	obs := t.TempDir()

	writeFile(t, obs, "Shared.md", "# v1\n")
	expect(t, firstOf(a.save(t, "RawCollide.html", "<html><body>raw</body></html>", map[string]any{"isMarkdown": false})), 200)
	writeFile(t, obs, "RawCollide.md", "# md collide\n")

	expect(t, firstOf(a.doToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs})), 200)
	rec, out := a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	if len(toAnySlice(out["conflicts"])) != 1 {
		t.Fatalf("expected 1 raw-HTML collision conflict, got %v", out["conflicts"])
	}

	writeFile(t, obs, "Shared.md", "# v2 from obsidian\n")
	rec, out = a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	if len(toStringSlice(out["imported"])) != 1 || toStringSlice(out["imported"])[0] != "Shared.html" {
		t.Fatalf("expected Shared.html import, got %v", out["imported"])
	}

	expect(t, firstOf(a.save(t, "Shared.html", "# v3 from sefirot\n", nil)), 200)
	rec, out = a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	if got := readFileStr(t, obs, "Shared.md"); got != "# v3 from sefirot\n" {
		t.Fatalf("expected Shared.md export, got %q", got)
	}

	writeFile(t, obs, "Shared.md", "# obsidian diverge\n")
	expect(t, firstOf(a.save(t, "Shared.html", "# sefirot diverge\n", nil)), 200)
	rec, out = a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	if len(toAnySlice(out["conflicts"])) != 2 {
		t.Fatalf("expected 2 conflicts (Shared + RawCollide), got %v", out["conflicts"])
	}
	if got := readFileStr(t, obs, "Shared.md"); got != "# obsidian diverge\n" {
		t.Fatalf("conflict overwrote obsidian side: %q", got)
	}
	mdShared, _ := indexing.ExtractMarkdownSource([]byte(readFileStr(t, a.vaultDir, "Shared.html")))
	if mdShared != "# sefirot diverge\n" {
		t.Fatalf("conflict overwrote sefirot side: %q", mdShared)
	}

	writeFile(t, obs, "Vanish.md", "# temp\n")
	expect(t, firstOf(a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})), 200)
	if err := os.Remove(filepath.Join(obs, "Vanish.md")); err != nil {
		t.Fatal(err)
	}
	rec, out = a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	foundMissing := false
	for _, item := range toAnySlice(out["conflicts"]) {
		if m, ok := item.(map[string]any); ok && m["path"] == "Vanish.md" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected missing-after-sync conflict for Vanish.md, got %v", out["conflicts"])
	}
}

func TestObsidianSyncDryRunHasNoSideEffects(t *testing.T) {
	a := newTestApp(t)
	obs := t.TempDir()
	writeFile(t, obs, "Preview.md", "# dry\n")
	expect(t, firstOf(a.save(t, "OnlySefirot.html", "# dry out\n", nil)), 200)
	expect(t, firstOf(a.doToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs})), 200)

	rec, out := a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync", "dryRun": true})
	expect(t, rec, 200)
	if len(toStringSlice(out["imported"])) != 1 || len(toStringSlice(out["exported"])) != 1 {
		t.Fatalf("unexpected dry run report: %v", out)
	}
	if _, err := os.Stat(filepath.Join(a.vaultDir, "Preview.html")); !os.IsNotExist(err) {
		t.Fatal("dryRun wrote Preview.html")
	}
	if _, err := os.Stat(filepath.Join(obs, "OnlySefirot.md")); !os.IsNotExist(err) {
		t.Fatal("dryRun wrote OnlySefirot.md")
	}
}

func TestObsidianSyncAssetsAndResearchExclusion(t *testing.T) {
	a := newTestApp(t)
	obs := t.TempDir()
	writeFile(t, obs, "images/pic.png", "pngdata")
	writeFile(t, obs, "research/obs_internal.pdf", "obspdf")
	writeFile(t, obs, "research/ObsNote.md", "# should skip\n")
	writeFile(t, a.vaultDir, "docs/guide.pdf", "pdfdata")
	writeFile(t, a.vaultDir, "research/paper1/source.pdf", "internalpdf")

	expect(t, firstOf(a.doToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs, "syncAssets": true})), 200)
	rec, _ := a.doToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)

	if got := readFileStr(t, a.vaultDir, "images/pic.png"); got != "pngdata" {
		t.Fatalf("asset import mismatch: %q", got)
	}
	if got := readFileStr(t, obs, "docs/guide.pdf"); got != "pdfdata" {
		t.Fatalf("asset export mismatch: %q", got)
	}
	if _, err := os.Stat(filepath.Join(obs, "research", "paper1", "source.pdf")); !os.IsNotExist(err) {
		t.Fatal("research/ PDF must not be exported to Obsidian")
	}
	if _, err := os.Stat(filepath.Join(a.vaultDir, "research", "obs_internal.pdf")); !os.IsNotExist(err) {
		t.Fatal("Obsidian research/ PDF must not be imported into SEFIROT research/")
	}
	if _, err := os.Stat(filepath.Join(a.vaultDir, "research", "ObsNote.html")); !os.IsNotExist(err) {
		t.Fatal("Obsidian research/ note must not be imported into SEFIROT research/")
	}
}

func TestObsidianSyncValidationAndToken(t *testing.T) {
	a := newTestApp(t)
	rec, _ := a.do(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": t.TempDir()})
	expect(t, rec, 401)
	rec, _ = a.do(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 401)
	rec, _ = a.do(t, "POST", "/api/sync/obsidian/git", map[string]any{"target": "vault", "action": "commit"})
	expect(t, rec, 401)

	nested := filepath.Join(a.vaultDir, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{a.vaultDir, nested, a.dir, filepath.Join(a.dir, "missing")} {
		rec, _ := a.doToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": bad})
		expect(t, rec, 400)
	}
}

func TestObsidianGitIsolationAndInit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if got := sanitizeRemoteURL("https://user:secret@github.com/org/repo.git?token=abc"); got != "https://github.com/org/repo.git" {
		t.Fatalf("sanitizeRemoteURL leaked creds/query: %q", got)
	}
	if got := sanitizeRemoteURL("https://user:pa%zz@github.com/org/repo.git"); strings.Contains(got, "user") || strings.Contains(got, "pa%zz") {
		t.Fatalf("sanitizeRemoteURL leaked malformed creds: %q", got)
	}

	a := newTestApp(t)
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run(a.dir, "init")

	if st := inspectGit(a.vaultDir); st.IsRepo {
		t.Fatalf("vault inside parent git repo must report isRepo=false, got %+v", st)
	}
	rec, _ := a.doToken(t, "POST", "/api/sync/obsidian/git", map[string]any{"target": "vault", "action": "commit", "message": "should fail"})
	expect(t, rec, 400)

	rec, _ = a.doToken(t, "POST", "/api/sync/obsidian/git", map[string]any{"target": "vault", "action": "init"})
	expect(t, rec, 200)
	run(a.vaultDir, "config", "user.name", "Test")
	run(a.vaultDir, "config", "user.email", "test@example.com")

	gi := readFileStr(t, a.vaultDir, ".gitignore")
	if !strings.Contains(gi, ".sefirot/") || !strings.Contains(gi, "index.db*") {
		t.Fatalf("vault .gitignore missing rules: %q", gi)
	}
	expect(t, firstOf(a.save(t, "Note.html", "# Private\n", nil)), 200)
	rec, out := a.doToken(t, "POST", "/api/sync/obsidian/git", map[string]any{"target": "vault", "action": "commit", "message": "Initial note"})
	expect(t, rec, 200)
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("expected ok=true, got %v", out)
	}
	st := inspectGit(a.vaultDir)
	if !st.IsRepo || st.Dirty {
		t.Fatalf("expected clean private vault repo, got %+v", st)
	}
}

func toStringSlice(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func toAnySlice(v any) []any {
	raw, _ := v.([]any)
	return raw
}
