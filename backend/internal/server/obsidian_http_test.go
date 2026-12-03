package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestObsidianEndpointsRequireTokenAndSync(t *testing.T) {
	a := newTestApp(t)
	obs := t.TempDir()
	notePath := filepath.Join(obs, "Alpha.md")
	if err := os.WriteFile(notePath, []byte("# Alpha\n\nSynced via HTTP.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec, _ := a.doNoToken(t, "GET", "/api/sync/obsidian/status", nil)
	expect(t, rec, 401)
	rec, _ = a.doNoToken(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs})
	expect(t, rec, 401)
	rec, _ = a.doNoToken(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 401)
	rec, _ = a.doNoToken(t, "POST", "/api/sync/obsidian/git", map[string]any{"target": "vault", "action": "init"})
	expect(t, rec, 401)

	rec, _ = a.do(t, "POST", "/api/sync/obsidian/config", map[string]any{"obsidianVaultPath": obs, "syncAssets": false})
	expect(t, rec, 200)
	rec, out := a.do(t, "POST", "/api/sync/obsidian", map[string]any{"mode": "sync"})
	expect(t, rec, 200)
	imported := out["imported"].([]any)
	if len(imported) != 1 || imported[0] != "Alpha.html" {
		t.Fatalf("unexpected imported: %v", out)
	}
	rec, status := a.do(t, "GET", "/api/sync/obsidian/status", nil)
	expect(t, rec, 200)
	if status["pathValid"] != true {
		t.Fatalf("expected pathValid=true, got %v", status)
	}
}
