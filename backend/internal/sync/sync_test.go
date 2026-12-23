package sync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sefirot/internal/database"
	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

type testEnv struct {
	dir      string
	vaultDir string
	root     *os.Root
	db       *database.Database
	svc      *Service
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(vault)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenDatabase(filepath.Join(dir, "index.db"))
	if err != nil {
		root.Close()
		t.Fatal(err)
	}
	svc := NewService(Options{
		Root:      root,
		VaultDir:  vault,
		DB:        db,
		StatePath: filepath.Join(dir, ObsidianSyncFilename),
	})
	t.Cleanup(func() { db.Close(); root.Close() })
	return &testEnv{dir: dir, vaultDir: vault, root: root, db: db, svc: svc}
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

func saveMD(t *testing.T, env *testEnv, rel, md string) {
	t.Helper()
	rendered, _, err := indexing.RenderMarkdown(md)
	if err != nil {
		t.Fatal(err)
	}
	if err := vaultfs.WriteAtomic(env.root, rel, []byte(rendered)); err != nil {
		t.Fatal(err)
	}
	if err := indexing.IndexFile(env.root, env.db, rel); err != nil {
		t.Fatal(err)
	}
}

func TestObsidianSyncImportExportAndSkipRawHTML(t *testing.T) {
	env := newTestEnv(t)
	obs := t.TempDir()

	obsNote := "---\ntitle: From Obsidian\ntags: [study]\n---\n# Heading\n\nLink to [[Other]] and $x^2$.\n"
	writeFile(t, obs, "Notes/Alpha.md", obsNote)
	writeFile(t, obs, ".obsidian/app.json", "{}")
	writeFile(t, obs, ".git/HEAD", "ref: refs/heads/main\n")
	writeFile(t, obs, ".trash/Old.md", "# trash\n")
	writeFile(t, obs, "node_modules/pkg/README.md", "# ignored\n")
	writeFile(t, obs, ".hidden.md", "# hidden\n")

	saveMD(t, env, "Sefirot/Beta.html", "# Beta\n\nRound trip text.\n")
	if err := vaultfs.WriteAtomic(env.root, "Raw.html", []byte("<!doctype html><html><body>Raw only</body></html>")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, env.vaultDir, ".obsidian/ignored.html", "<html><body>ignored</body></html>")
	writeFile(t, env.vaultDir, "node_modules/pkg/ignored.html", "<html><body>ignored</body></html>")

	if _, err := env.svc.Configure(obs, false); err != nil {
		t.Fatal(err)
	}
	report, err := env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Imported) != 1 || report.Imported[0] != "Notes/Alpha.html" {
		t.Fatalf("unexpected imported: %v", report.Imported)
	}
	if len(report.Exported) != 1 || report.Exported[0] != "Sefirot/Beta.md" {
		t.Fatalf("unexpected exported: %v", report.Exported)
	}
	if len(report.SkippedRawHTML) != 1 || report.SkippedRawHTML[0] != "Raw.html" {
		t.Fatalf("unexpected skippedRawHtml: %v", report.SkippedRawHTML)
	}

	rawAlpha := readFileStr(t, env.vaultDir, "Notes/Alpha.html")
	mdAlpha, ok := indexing.ExtractMarkdownSource([]byte(rawAlpha))
	if !ok || mdAlpha != obsNote {
		t.Fatalf("markdown round-trip mismatch: ok=%v got=%q", ok, mdAlpha)
	}
	if got := readFileStr(t, obs, "Sefirot/Beta.md"); got != "# Beta\n\nRound trip text.\n" {
		t.Fatalf("exported beta mismatch: %q", got)
	}
	if _, err := os.Stat(filepath.Join(obs, ".sefirot")); !os.IsNotExist(err) {
		t.Fatal("must not create .sefirot inside Obsidian vault")
	}

	// Second sync hits fast-path and reports both notes unchanged.
	report2, err := env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	if report2.Unchanged != 2 || len(report2.Imported) != 0 || len(report2.Exported) != 0 {
		t.Fatalf("expected 2 unchanged on fast-path, got %+v", report2)
	}
}

func TestObsidianSyncTwoWayAndConflicts(t *testing.T) {
	env := newTestEnv(t)
	obs := t.TempDir()

	writeFile(t, obs, "Shared.md", "# v1\n")
	if err := vaultfs.WriteAtomic(env.root, "RawCollide.html", []byte("<html><body>raw</body></html>")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, obs, "RawCollide.md", "# md collide\n")

	if _, err := env.svc.Configure(obs, false); err != nil {
		t.Fatal(err)
	}
	report, err := env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Conflicts) != 1 {
		t.Fatalf("expected 1 raw-HTML collision conflict, got %+v", report.Conflicts)
	}

	writeFile(t, obs, "Shared.md", "# v2 from obsidian\n")
	report, err = env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Imported) != 1 || report.Imported[0] != "Shared.html" {
		t.Fatalf("expected Shared.html import, got %+v", report.Imported)
	}

	saveMD(t, env, "Shared.html", "# v3 from sefirot\n")
	if _, err := env.svc.Sync("sync", false); err != nil {
		t.Fatal(err)
	}
	if got := readFileStr(t, obs, "Shared.md"); got != "# v3 from sefirot\n" {
		t.Fatalf("expected Shared.md export, got %q", got)
	}

	writeFile(t, obs, "Shared.md", "# obsidian diverge\n")
	saveMD(t, env, "Shared.html", "# sefirot diverge\n")
	report, err = env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %+v", report.Conflicts)
	}

	writeFile(t, obs, "Vanish.md", "# temp\n")
	if _, err := env.svc.Sync("sync", false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(obs, "Vanish.md")); err != nil {
		t.Fatal(err)
	}
	report, err = env.svc.Sync("sync", false)
	if err != nil {
		t.Fatal(err)
	}
	foundMissing := false
	for _, c := range report.Conflicts {
		if c.Path == "Vanish.md" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected missing-after-sync conflict for Vanish.md, got %+v", report.Conflicts)
	}
}

func TestObsidianSyncDryRunAndAssets(t *testing.T) {
	env := newTestEnv(t)
	obs := t.TempDir()
	writeFile(t, obs, "Preview.md", "# dry\n")
	saveMD(t, env, "OnlySefirot.html", "# dry out\n")
	if _, err := env.svc.Configure(obs, true); err != nil {
		t.Fatal(err)
	}

	report, err := env.svc.Sync("sync", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Imported) != 1 || len(report.Exported) != 1 {
		t.Fatalf("unexpected dry run report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(env.vaultDir, "Preview.html")); !os.IsNotExist(err) {
		t.Fatal("dryRun wrote Preview.html")
	}
	if _, err := os.Stat(filepath.Join(obs, "OnlySefirot.md")); !os.IsNotExist(err) {
		t.Fatal("dryRun wrote OnlySefirot.md")
	}

	writeFile(t, obs, "images/pic.png", "pngdata")
	writeFile(t, obs, "research/obs_internal.pdf", "obspdf")
	writeFile(t, env.vaultDir, "docs/guide.pdf", "pdfdata")
	writeFile(t, env.vaultDir, "research/paper1/source.pdf", "internalpdf")

	if _, err := env.svc.Sync("sync", false); err != nil {
		t.Fatal(err)
	}
	if got := readFileStr(t, env.vaultDir, "images/pic.png"); got != "pngdata" {
		t.Fatalf("asset import mismatch: %q", got)
	}
	if got := readFileStr(t, obs, "docs/guide.pdf"); got != "pdfdata" {
		t.Fatalf("asset export mismatch: %q", got)
	}
	if _, err := os.Stat(filepath.Join(obs, "research", "paper1", "source.pdf")); !os.IsNotExist(err) {
		t.Fatal("research/ PDF must not be exported to Obsidian")
	}
	if _, err := os.Stat(filepath.Join(env.vaultDir, "research", "obs_internal.pdf")); !os.IsNotExist(err) {
		t.Fatal("Obsidian research/ PDF must not be imported")
	}
}

func TestValidateObsidianPathEdgeCases(t *testing.T) {
	env := newTestEnv(t)
	nested := filepath.Join(env.vaultDir, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	reservedParent := filepath.Join(env.dir, ".obsidian", "sub")
	if err := os.MkdirAll(reservedParent, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []string{env.vaultDir, nested, env.dir, filepath.Join(env.dir, "missing"), "/", reservedParent}
	if home, err := os.UserHomeDir(); err == nil {
		bad = append(bad, home)
	}
	for _, p := range bad {
		if _, err := env.svc.ValidateObsidianPath(p); err == nil {
			t.Errorf("ValidateObsidianPath(%q) should fail", p)
		}
	}
}

func TestRedactURLCredsAndSanitizeRemoteURL(t *testing.T) {
	cases := []struct {
		in   string
		deny []string
	}{
		{"https://user:secret@github.com/org/repo.git?token=abc123", []string{"secret", "abc123"}},
		{"HTTPS://USER:SECRET@github.com/org/repo.git?TOKEN=XYZ#frag", []string{"SECRET", "XYZ"}},
		{"https://user:p@ss@github.com/org/repo.git#secretfrag", []string{"user", "p@ss"}},
		{"ssh://alice:pw@git.example.com/repo.git", []string{"alice:pw"}},
		{"git://bob:pw@git.example.com/repo.git", []string{"bob:pw"}},
		{"ftp://carol:pw@files.example.com/repo", []string{"carol:pw"}},
		{"https://example.com/repo?access_token=xyz&password=p1", []string{"xyz", "p1"}},
		{"https://user:pa%zz@github.com/org/repo.git#frag", []string{"user", "pa%zz"}},
	}
	for _, tc := range cases {
		red := RedactURLCreds(tc.in)
		san := SanitizeRemoteURL(tc.in)
		for _, d := range tc.deny {
			if strings.Contains(red, d) {
				t.Errorf("RedactURLCreds(%q) leaked %q -> %q", tc.in, d, red)
			}
			if strings.Contains(san, d) {
				t.Errorf("SanitizeRemoteURL(%q) leaked %q -> %q", tc.in, d, san)
			}
		}
		if strings.Contains(san, "#") {
			t.Errorf("SanitizeRemoteURL(%q) leaked fragment -> %q", tc.in, san)
		}
	}
}

func TestObsidianGitIsolationAndInit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	env := newTestEnv(t)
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
	run(env.dir, "init")

	if st := InspectGit(env.vaultDir); st.IsRepo {
		t.Fatalf("vault inside parent git repo must report isRepo=false, got %+v", st)
	}
	if _, err := env.svc.Git(context.Background(), "vault", "commit", "should fail"); err == nil {
		t.Fatal("commit on non-repo vault must fail")
	}
	res, err := env.svc.Git(context.Background(), "vault", "init", "")
	if err != nil || !res.OK {
		t.Fatalf("vault git init failed: res=%+v err=%v", res, err)
	}
	run(env.vaultDir, "config", "user.name", "Test")
	run(env.vaultDir, "config", "user.email", "test@example.com")

	gi := readFileStr(t, env.vaultDir, ".gitignore")
	for _, want := range []string{".sefirot/", "index.db*", "research/*/*.pdf", ".sefirot-sync-*.tmp"} {
		if !strings.Contains(gi, want) {
			t.Fatalf("vault .gitignore missing %q: %q", want, gi)
		}
	}
	saveMD(t, env, "Note.html", "# Private\n")
	res, err = env.svc.Git(context.Background(), "vault", "commit", "Initial note")
	if err != nil || !res.OK {
		t.Fatalf("vault commit failed: res=%+v err=%v", res, err)
	}
	if !res.Status.IsRepo || res.Status.Dirty {
		t.Fatalf("expected clean private vault repo, got %+v", res.Status)
	}
}
