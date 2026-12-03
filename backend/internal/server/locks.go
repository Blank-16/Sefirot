package server

import (
	"path"
	"runtime"
	"sort"
	"strings"
	"sync"
)

type pathLockEntry struct {
	mu   sync.Mutex
	refs int
}

// PathLocks provides refcounted per-path advisory mutexes.
// Multi-path locking sorts normalized paths lexicographically to prevent deadlocks.
type PathLocks struct {
	mu      sync.Mutex
	entries map[string]*pathLockEntry
}

func NewPathLocks() *PathLocks {
	return &PathLocks{entries: make(map[string]*pathLockEntry)}
}

func normalizeLockKey(raw string) string {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"))
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func (l *PathLocks) LockPaths(paths ...string) func() {
	if l == nil || len(paths) == 0 {
		return func() {}
	}
	seen := make(map[string]struct{}, len(paths))
	keys := make([]string, 0, len(paths))
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		k := normalizeLockKey(p)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return func() {}
	}
	sort.Strings(keys)

	entries := make([]*pathLockEntry, len(keys))
	l.mu.Lock()
	for i, k := range keys {
		e := l.entries[k]
		if e == nil {
			e = &pathLockEntry{}
			l.entries[k] = e
		}
		e.refs++
		entries[i] = e
	}
	l.mu.Unlock()

	for _, e := range entries {
		e.mu.Lock()
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			for i := len(entries) - 1; i >= 0; i-- {
				entries[i].mu.Unlock()
			}
			l.mu.Lock()
			for _, k := range keys {
				if e := l.entries[k]; e != nil {
					e.refs--
					if e.refs == 0 {
						delete(l.entries, k)
					}
				}
			}
			l.mu.Unlock()
		})
	}
}
