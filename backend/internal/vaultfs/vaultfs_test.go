package vaultfs

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func newRoot(t *testing.T) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func TestWriteAtomicReplacesWithoutResidue(t *testing.T) {
	root, dir := newRoot(t)
	if err := WriteAtomic(root, "a/b.html", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(root, "a/b.html", []byte("two")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "a", "b.html"))
	if string(got) != "two" {
		t.Fatalf("content = %q", got)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, ".sefirot", "tmp")); len(left) != 0 {
		t.Fatalf("staging residue: %v", left)
	}
}

func TestMoveRefusesToOverwrite(t *testing.T) {
	root, dir := newRoot(t)
	os.WriteFile(filepath.Join(dir, "x.html"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "y.html"), []byte("y"), 0o644)
	if err := Move(root, "x.html", "y.html"); !errors.Is(err, ErrExists) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "y.html")); string(got) != "y" {
		t.Fatal("destination was modified")
	}
}

func TestTrashRestorePurgeAndExpiry(t *testing.T) {
	root, dir := newRoot(t)
	os.WriteFile(filepath.Join(dir, "n.html"), []byte("note"), 0o644)
	entry, err := Trash(root, "n.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "n.html")); !os.IsNotExist(err) {
		t.Fatal("note still in vault")
	}
	if _, err := RestoreTrash(root, "../../etc", ""); err == nil {
		t.Fatal("invalid id must be rejected")
	}
	if _, err := RestoreTrash(root, entry.ID, "../escape.html"); err == nil {
		t.Fatal("restore target must stay inside the vault")
	}
	if _, err := RestoreTrash(root, entry.ID, ".sefirot/inside.html"); err == nil {
		t.Fatal("restore into reserved directory must be rejected")
	}
	if n, _ := PurgeExpiredTrash(root, time.Now()); n != 0 {
		t.Fatal("fresh entries must not expire")
	}
	if n, _ := PurgeExpiredTrash(root, time.Now().Add(TrashRetention+time.Hour)); n != 1 {
		t.Fatalf("expired purge = %d", n)
	}
	if items, _ := ListTrash(root); len(items) != 0 {
		t.Fatalf("trash not empty: %v", items)
	}
}

func TestPermanentRenameErrorsAreFiltered(t *testing.T) {
	for _, err := range []error{os.ErrNotExist, os.ErrInvalid} {
		if !isPermanentRenameError(err) {
			t.Errorf("expected %v to be permanent", err)
		}
	}
	for _, err := range []error{os.ErrPermission, errors.New("sharing violation")} {
		if isPermanentRenameError(err) {
			t.Errorf("transient error %v must not be marked permanent", err)
		}
	}
	root, _ := newRoot(t)
	if err := renameWithRetry(root, "missing.html", "dest.html"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}
}

func TestMoveCrossDirAndConcurrentNoOverwrite(t *testing.T) {
	root, dir := newRoot(t)
	if err := WriteAtomic(root, "src1.html", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(root, "src2.html", []byte("two")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, src := range []string{"src1.html", "src2.html"} {
		wg.Add(1)
		go func(idx int, from string) {
			defer wg.Done()
			errs[idx] = Move(root, from, "sub/target.html")
		}(i, src)
	}
	wg.Wait()
	succeeded := 0
	existsErrs := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrExists):
			existsErrs++
		default:
			t.Fatalf("unexpected Move error: %v", err)
		}
	}
	if succeeded != 1 || existsErrs != 1 {
		t.Fatalf("expected 1 success and 1 ErrExists, got errs=%v", errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub", "target.html")); err != nil {
		t.Fatalf("target missing: %v", err)
	}
}
