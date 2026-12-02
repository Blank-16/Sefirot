package instance

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSecondProcessIsRefusedWhileFirstIsAlive(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	var held *HeldError
	if _, err := Acquire(dir); !errors.As(err, &held) || held.PID != os.Getpid() {
		t.Fatalf("second acquire must report the holder, got %v", err)
	}
	first.Release()
	if _, statErr := os.Stat(filepath.Join(dir, lockName)); !os.IsNotExist(statErr) {
		t.Fatal("release must remove the lock file")
	}
	again, err := Acquire(dir)
	if err != nil {
		t.Fatalf("lock must be free after release: %v", err)
	}
	again.Release()
}

func TestStaleLockFromCrashedProcessIsTakenOver(t *testing.T) {
	dir := t.TempDir()
	crashed := time.Now().Add(-10 * time.Minute)
	l, err := acquire(dir, func() time.Time { return crashed }, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	close(l.stop)
	l.wg.Wait()
	fresh, err := Acquire(dir)
	if err != nil {
		t.Fatalf("a lock without a recent heartbeat must be reclaimed: %v", err)
	}
	fresh.Release()
}

func TestHeartbeatKeepsLockAliveAndTakeoverIsDetected(t *testing.T) {
	dir := t.TempDir()
	l, err := acquire(dir, time.Now, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	time.Sleep(100 * time.Millisecond)
	rec, err := read(l.path)
	if err != nil {
		t.Fatal(err)
	}
	beat, _ := time.Parse(time.RFC3339Nano, rec.Heartbeat)
	if time.Since(beat) > 80*time.Millisecond {
		t.Fatalf("heartbeat not refreshed: %v ago", time.Since(beat))
	}
	other := &Lock{path: l.path, token: "intruder", now: time.Now}
	deadline := time.After(2 * time.Second)
	for {
		if err := other.write(rec.Started); err != nil {
			t.Fatal(err)
		}
		select {
		case <-l.Lost():
			return
		case <-deadline:
			t.Fatal("owner must notice that another process took the lock")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPathWarningOnlyForRiskyLocations(t *testing.T) {
	if w := PathWarning(t.TempDir()); w != "" {
		t.Fatalf("ordinary directory flagged: %q", w)
	}
}

func TestIsWSLMountPath(t *testing.T) {
	items := []struct {
		slash string
		want  bool
	}{
		{"/mnt/c", true},
		{"/mnt/c/", true},
		{"/mnt/c/Users/test", true},
		{"/mnt/C/data", true},
		{"/mnt/cache", false},
		{"/mnt/1", false},
		{"/mnt/", false},
	}
	for _, tc := range items {
		if got := isWSLMountPath(tc.slash); got != tc.want {
			t.Errorf("isWSLMountPath(%q) = %v, want %v", tc.slash, got, tc.want)
		}
	}
}

func TestRiskyMountFSType(t *testing.T) {
	mounts := `/dev/sda1 / ext4 rw,relatime 0 0
C:\134 /mnt/c 9p rw,dirsync 0 0
server:/share /mnt/nfs nfs4 rw 0 0
server:/other /mnt/my\040share cifs rw 0 0
/dev/sdb1 /mnt/nfs/local ext4 rw 0 0
`
	cases := []struct {
		dir  string
		want string
	}{
		{"/home/user/data", ""},
		{"/mnt/c", "9p"},
		{"/mnt/c/vault", "9p"},
		{"/mnt/nfs/data", "nfs4"},
		{"/mnt/nfs2/data", ""},
		{"/mnt/nfs/local/data", ""},
		{"/mnt/my share/vault", "cifs"},
	}
	for _, tc := range cases {
		if got := riskyMountFSType(tc.dir, mounts); got != tc.want {
			t.Errorf("riskyMountFSType(%q) = %q, want %q", tc.dir, got, tc.want)
		}
	}
}

func TestHeartbeatFailureClosesLost(t *testing.T) {
	dir := t.TempDir()
	l, err := acquire(dir, time.Now, 15*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if err := os.Remove(l.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.path, 0o755); err != nil {
		t.Fatal(err)
	}
	select {
	case <-l.Lost():
	case <-time.After(2 * time.Second):
		t.Fatal("persistent heartbeat write failure must close Lost()")
	}
}

func TestIsPermanentRenameErrorExcludesPermission(t *testing.T) {
	if isPermanentRenameError(os.ErrPermission) {
		t.Fatal("os.ErrPermission must remain retryable on Windows")
	}
	if !isPermanentRenameError(os.ErrNotExist) || !isPermanentRenameError(os.ErrInvalid) {
		t.Fatal("os.ErrNotExist and os.ErrInvalid must be permanent")
	}
}
