package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveAppPathsKeepsLegacyLayout(t *testing.T) {
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	if err := os.Mkdir(filepath.Join(temp, "vault"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "vault", "Existing.html"), []byte("legacy note"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(temp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	got, err := ResolveAppPaths("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.DataDir != temp || got.VaultDir != filepath.Join(temp, "vault") || got.DBPath != filepath.Join(temp, "index.db") {
		t.Fatalf("legacy paths not preserved: %#v", got)
	}
}

func TestResolveAppPathsIgnoresShippedWelcomeOnlyVault(t *testing.T) {
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	if err := os.Mkdir(filepath.Join(temp, "vault"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "vault", "welcome.html"), []byte("seed"), 0o644); err != nil {
		t.Fatal(err)
	}
	dataHome := filepath.Join(temp, "xdg-data")
	if err := os.Mkdir(dataHome, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", dataHome)
	if err := os.Chdir(temp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(original) })

	got, err := ResolveAppPaths("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want, err := DefaultDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got.DataDir != want || got.VaultDir != filepath.Join(want, "vault") || got.DBPath != filepath.Join(want, "index.db") {
		t.Fatalf("fresh install should use OS data directory: %#v", got)
	}
}

func TestResolveAppPathsExplicitDataDirectory(t *testing.T) {
	base := filepath.Join(t.TempDir(), "sefirot-data")
	got, err := ResolveAppPaths(base, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.DataDir != base || got.VaultDir != filepath.Join(base, "vault") || got.DBPath != filepath.Join(base, "index.db") {
		t.Fatalf("unexpected explicit paths: %#v", got)
	}
}

func TestDefaultDataDirUsesPlatformConvention(t *testing.T) {
	dir, err := DefaultDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("data directory must be absolute: %q", dir)
	}
	switch runtime.GOOS {
	case "windows", "darwin":
		if filepath.Base(dir) != "SEFIROT" {
			t.Fatalf("unexpected data directory: %q", dir)
		}
	default:
		if filepath.Base(dir) != "sefirot" {
			t.Fatalf("unexpected XDG data directory: %q", dir)
		}
	}
}
