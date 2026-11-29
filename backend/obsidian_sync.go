package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

const (
	maxSyncMarkdownBytes = 4 << 20
	maxSyncAssetBytes    = 64 << 20
	obsidianSyncFilename = "obsidian-sync.json"
)

var syncAssetExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
	".pdf":  true,
}

const vaultRepoGitignore = `.sefirot/
.obsidian/
.trash/
index.db
index.db*
settings.json
obsidian-sync.json
.sefirot.lock
*.bak
`

type obsidianSyncHash struct {
	MDHash   string `json:"mdHash"`
	HTMLHash string `json:"htmlHash"`
}

type obsidianSyncState struct {
	ObsidianVaultPath string                      `json:"obsidianVaultPath"`
	SyncAssets        bool                        `json:"syncAssets"`
	LastSyncAt        string                      `json:"lastSyncAt,omitempty"`
	Files             map[string]obsidianSyncHash `json:"files"`
}

type obsidianSyncConflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type obsidianSyncReport struct {
	Mode           string                 `json:"mode"`
	DryRun         bool                   `json:"dryRun"`
	Imported       []string               `json:"imported"`
	Exported       []string               `json:"exported"`
	Unchanged      int                    `json:"unchanged"`
	SkippedRawHTML []string               `json:"skippedRawHtml"`
	Conflicts      []obsidianSyncConflict `json:"conflicts"`
	Errors         []string               `json:"errors"`
	LastSyncAt     string                 `json:"lastSyncAt,omitempty"`
}

type gitRepoStatus struct {
	GitAvailable bool   `json:"gitAvailable"`
	IsRepo       bool   `json:"isRepo"`
	Branch       string `json:"branch,omitempty"`
	Remote       string `json:"remote,omitempty"`
	Dirty        bool   `json:"dirty"`
	Changes      int    `json:"changes"`
	Ahead        int    `json:"ahead"`
	Behind       int    `json:"behind"`
	Error        string `json:"error,omitempty"`
}

func (a *App) obsidianSyncStatePath() string {
	return filepath.Join(filepath.Dir(a.settings.path), obsidianSyncFilename)
}

func (a *App) loadObsidianSyncState() (obsidianSyncState, error) {
	st := obsidianSyncState{Files: map[string]obsidianSyncHash{}}
	raw, err := os.ReadFile(a.obsidianSyncStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return obsidianSyncState{Files: map[string]obsidianSyncHash{}}, err
	}
	if st.Files == nil {
		st.Files = map[string]obsidianSyncHash{}
	}
	return st, nil
}

func (a *App) saveObsidianSyncState(st obsidianSyncState) error {
	if st.Files == nil {
		st.Files = map[string]obsidianSyncHash{}
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	p := a.obsidianSyncStatePath()
	tmp, err := os.CreateTemp(filepath.Dir(p), "obsidian-sync-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(raw)
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return werr
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func normalizePathForCompare(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func isSameOrNested(base, target string) bool {
	rel, err := filepath.Rel(normalizePathForCompare(base), normalizePathForCompare(target))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (a *App) validateObsidianPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("obsidian vault path is required")
	}
	expanded := expandHome(trimmed)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("obsidian vault directory not accessible: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("obsidian vault path must be a directory")
	}
	resolvedObs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	resolvedVault, err := filepath.EvalSymlinks(a.vaultDir)
	if err != nil {
		resolvedVault, _ = filepath.Abs(a.vaultDir)
	}
	if isSameOrNested(resolvedVault, resolvedObs) || isSameOrNested(resolvedObs, resolvedVault) {
		return "", errors.New("obsidian vault path cannot be the same as or nested inside the SEFIROT vault")
	}
	if indexing.IsReserved(filepath.Base(resolvedObs)) {
		return "", errors.New("obsidian vault path cannot be a reserved directory")
	}
	return resolvedObs, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func mdToHTMLRel(mdRel string) string {
	ext := path.Ext(mdRel)
	return strings.TrimSuffix(mdRel, ext) + ".html"
}

func htmlToMDRel(htmlRel string) string {
	ext := path.Ext(htmlRel)
	return strings.TrimSuffix(htmlRel, ext) + ".md"
}

func readRootFileLimited(root *os.Root, rel string, limit int64) ([]byte, bool, error) {
	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > limit {
		return nil, true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > limit {
		return nil, true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	return data, true, nil
}

func writeAtomicRoot(root *os.Root, rel string, data []byte) error {
	if err := indexing.EnsureRootDirs(root, rel); err != nil {
		return err
	}
	randBytes := make([]byte, 8)
	if _, err := rand.Read(randBytes); err != nil {
		return err
	}
	dir := path.Dir(rel)
	tmpName := ".sefirot-sync-" + hex.EncodeToString(randBytes) + ".tmp"
	tmpRel := tmpName
	if dir != "." {
		tmpRel = path.Join(dir, tmpName)
	}
	f, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, werr := f.Write(data)
	if werr == nil && n != len(data) {
		werr = io.ErrShortWrite
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = root.Remove(tmpRel)
		return werr
	}
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 6
	}
	var rerr error
	for i := 0; i < attempts; i++ {
		if rerr = root.Rename(tmpRel, rel); rerr == nil {
			break
		}
		time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
	}
	if rerr != nil {
		_ = root.Remove(tmpRel)
		return rerr
	}
	if parent, perr := root.Open(dir); perr == nil {
		_ = parent.Sync()
		_ = parent.Close()
	}
	return nil
}

func syncKey(rel string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(rel)
	}
	return rel
}

func walkSyncDir(root *os.Root, isObsidian bool, syncAssets bool) (notes map[string]string, assets map[string]string, err error) {
	notes = map[string]string{}
	assets = map[string]string{}
	var walk func(string) error
	walk = func(dir string) error {
		entries, rerr := indexing.ReadDir(root, dir)
		if rerr != nil {
			return rerr
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.Type()&os.ModeSymlink != 0 || strings.HasPrefix(name, ".") {
				continue
			}
			rel := name
			if dir != "." && dir != "" {
				rel = path.Join(dir, name)
			}
			if indexing.IsReserved(rel) {
				continue
			}
			if entry.IsDir() {
				if dir == "." && strings.EqualFold(name, "research") {
					continue
				}
				if werr := walk(rel); werr != nil {
					return werr
				}
				continue
			}
			ext := strings.ToLower(path.Ext(name))
			if isObsidian {
				if ext == ".md" {
					if _, exists := notes[syncKey(rel)]; !exists {
						notes[syncKey(rel)] = rel
					}
				} else if syncAssets && syncAssetExts[ext] {
					if _, exists := assets[syncKey(rel)]; !exists {
						assets[syncKey(rel)] = rel
					}
				}
			} else {
				if ext == ".html" {
					k := syncKey(htmlToMDRel(rel))
					if _, exists := notes[k]; !exists {
						notes[k] = rel
					}
				} else if syncAssets && syncAssetExts[ext] {
					if _, exists := assets[syncKey(rel)]; !exists {
						assets[syncKey(rel)] = rel
					}
				}
			}
		}
		return nil
	}
	if err = walk("."); err != nil {
		return nil, nil, err
	}
	return notes, assets, nil
}

func (a *App) runObsidianSync(obsidianDir, mode string, syncAssets, dryRun bool, st obsidianSyncState) (obsidianSyncReport, obsidianSyncState, error) {
	report := obsidianSyncReport{
		Mode:           mode,
		DryRun:         dryRun,
		Imported:       []string{},
		Exported:       []string{},
		SkippedRawHTML: []string{},
		Conflicts:      []obsidianSyncConflict{},
		Errors:         []string{},
	}
	obsRoot, err := os.OpenRoot(obsidianDir)
	if err != nil {
		return report, st, err
	}
	defer obsRoot.Close()

	obsNotes, obsAssets, err := walkSyncDir(obsRoot, true, syncAssets)
	if err != nil {
		return report, st, err
	}
	sefNotes, sefAssets, err := walkSyncDir(a.root, false, syncAssets)
	if err != nil {
		return report, st, err
	}

	nextFiles := map[string]obsidianSyncHash{}
	for k, v := range st.Files {
		nextFiles[k] = v
	}

	noteKeysSet := map[string]struct{}{}
	for k := range obsNotes {
		noteKeysSet[k] = struct{}{}
	}
	for k := range sefNotes {
		noteKeysSet[k] = struct{}{}
	}
	noteKeys := make([]string, 0, len(noteKeysSet))
	for k := range noteKeysSet {
		noteKeys = append(noteKeys, k)
	}
	sort.Strings(noteKeys)

	allowImport := mode == "import" || mode == "sync"
	allowExport := mode == "export" || mode == "sync"

	for _, normKey := range noteKeys {
		obsRel, hasObsMapped := obsNotes[normKey]
		sefRel, hasSefMapped := sefNotes[normKey]
		key := obsRel
		if !hasObsMapped {
			key = htmlToMDRel(sefRel)
		}
		safeKey, kerr := indexing.SafeRelativePath(key)
		if kerr != nil || safeKey != key {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: unsafe path", key))
			continue
		}
		htmlRel := mdToHTMLRel(key)
		if hasSefMapped {
			htmlRel = sefRel
		}
		oBytes, oExists, oErr := readRootFileLimited(obsRoot, key, maxSyncMarkdownBytes)
		if oErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", key, oErr))
			continue
		}
		sBytes, sExists, sErr := readRootFileLimited(a.root, htmlRel, 32<<20)
		if sErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", htmlRel, sErr))
			continue
		}
		baseKey := key
		base, hasBase := st.Files[baseKey]
		if !hasBase && normKey != key {
			base, hasBase = st.Files[normKey]
			if hasBase {
				baseKey = normKey
			}
		}

		if !oExists && !sExists {
			delete(nextFiles, baseKey)
			continue
		}

		var sMD string
		var sIsMD bool
		var sMDHash, sHTMLHash string
		if sExists {
			sMD, sIsMD = indexing.ExtractMarkdownSource(sBytes)
			sHTMLHash = sha256Hex(sBytes)
			if sIsMD {
				sMDHash = sha256Hex([]byte(sMD))
			}
		}
		var oMDHash string
		if oExists {
			oMDHash = sha256Hex(oBytes)
		}

		doImport := func() {
			if dryRun {
				report.Imported = append(report.Imported, htmlRel)
				return
			}
			rendered, _, rerr := indexing.RenderMarkdown(string(oBytes))
			if rerr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: render failed: %v", key, rerr))
				return
			}
			raw := []byte(rendered)
			if werr := vaultfs.WriteAtomic(a.root, htmlRel, raw); werr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", htmlRel, werr))
				return
			}
			if ierr := indexing.IndexFile(a.root, a.db, htmlRel); ierr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: index failed: %v", htmlRel, ierr))
			}
			nextFiles[key] = obsidianSyncHash{MDHash: oMDHash, HTMLHash: sha256Hex(raw)}
			report.Imported = append(report.Imported, htmlRel)
		}

		doExport := func() {
			if dryRun {
				report.Exported = append(report.Exported, key)
				return
			}
			raw := []byte(sMD)
			if werr := writeAtomicRoot(obsRoot, key, raw); werr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", key, werr))
				return
			}
			nextFiles[key] = obsidianSyncHash{MDHash: sMDHash, HTMLHash: sHTMLHash}
			report.Exported = append(report.Exported, key)
		}

		if oExists && sExists {
			if !sIsMD {
				report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: key, Reason: "SEFIROT note is raw HTML; cannot overwrite or export as Markdown"})
				continue
			}
			if oMDHash == sMDHash {
				nextFiles[key] = obsidianSyncHash{MDHash: oMDHash, HTMLHash: sHTMLHash}
				report.Unchanged++
				continue
			}
			oChanged := !hasBase || oMDHash != base.MDHash
			sChanged := !hasBase || sMDHash != base.MDHash
			switch {
			case oChanged && !sChanged:
				if allowImport {
					doImport()
				}
			case sChanged && !oChanged:
				if allowExport {
					doExport()
				}
			default:
				reason := "both sides changed since last sync"
				if !hasBase {
					reason = "exists on both sides with different content"
				}
				report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: key, Reason: reason})
			}
			continue
		}

		if oExists && !sExists {
			if mode == "import" {
				doImport()
			} else if mode == "sync" {
				if hasBase {
					report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: key, Reason: "missing in SEFIROT (previously synced)"})
				} else {
					doImport()
				}
			}
			continue
		}

		if sExists && !oExists {
			if !sIsMD {
				report.SkippedRawHTML = append(report.SkippedRawHTML, htmlRel)
				continue
			}
			if mode == "export" {
				doExport()
			} else if mode == "sync" {
				if hasBase {
					report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: key, Reason: "missing in Obsidian (previously synced)"})
				} else {
					doExport()
				}
			}
		}
	}

	if syncAssets {
		assetKeysSet := map[string]struct{}{}
		for k := range obsAssets {
			assetKeysSet[k] = struct{}{}
		}
		for k := range sefAssets {
			assetKeysSet[k] = struct{}{}
		}
		assetKeys := make([]string, 0, len(assetKeysSet))
		for k := range assetKeysSet {
			assetKeys = append(assetKeys, k)
		}
		sort.Strings(assetKeys)

		for _, normRel := range assetKeys {
			rel, hasObs := obsAssets[normRel]
			if !hasObs {
				rel = sefAssets[normRel]
			}
			safeRel, kerr := indexing.SafeRelativePath(rel)
			if kerr != nil || safeRel != rel {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: unsafe asset path", rel))
				continue
			}
			oBytes, oExists, oErr := readRootFileLimited(obsRoot, rel, maxSyncAssetBytes)
			if oErr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, oErr))
				continue
			}
			sBytes, sExists, sErr := readRootFileLimited(a.root, rel, maxSyncAssetBytes)
			if sErr != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, sErr))
				continue
			}
			baseKey := "asset:" + rel
			base, hasBase := st.Files[baseKey]
			if !oExists && !sExists {
				delete(nextFiles, baseKey)
				continue
			}
			oHash := ""
			if oExists {
				oHash = sha256Hex(oBytes)
			}
			sHash := ""
			if sExists {
				sHash = sha256Hex(sBytes)
			}
			importAsset := func() {
				if dryRun {
					report.Imported = append(report.Imported, rel)
					return
				}
				if werr := vaultfs.WriteAtomic(a.root, rel, oBytes); werr != nil {
					report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", rel, werr))
					return
				}
				nextFiles[baseKey] = obsidianSyncHash{MDHash: oHash, HTMLHash: oHash}
				report.Imported = append(report.Imported, rel)
			}
			exportAsset := func() {
				if dryRun {
					report.Exported = append(report.Exported, rel)
					return
				}
				if werr := writeAtomicRoot(obsRoot, rel, sBytes); werr != nil {
					report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", rel, werr))
					return
				}
				nextFiles[baseKey] = obsidianSyncHash{MDHash: sHash, HTMLHash: sHash}
				report.Exported = append(report.Exported, rel)
			}
			if oExists && sExists {
				if oHash == sHash {
					nextFiles[baseKey] = obsidianSyncHash{MDHash: oHash, HTMLHash: sHash}
					report.Unchanged++
					continue
				}
				oChanged := !hasBase || oHash != base.MDHash
				sChanged := !hasBase || sHash != base.HTMLHash
				switch {
				case oChanged && !sChanged:
					if allowImport {
						importAsset()
					}
				case sChanged && !oChanged:
					if allowExport {
						exportAsset()
					}
				default:
					report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: rel, Reason: "asset differs on both sides"})
				}
				continue
			}
			if oExists {
				if mode == "import" || (mode == "sync" && !hasBase) {
					importAsset()
				} else if mode == "sync" {
					report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: rel, Reason: "asset missing in SEFIROT (previously synced)"})
				}
			} else if sExists {
				if mode == "export" || (mode == "sync" && !hasBase) {
					exportAsset()
				} else if mode == "sync" {
					report.Conflicts = append(report.Conflicts, obsidianSyncConflict{Path: rel, Reason: "asset missing in Obsidian (previously synced)"})
				}
			}
		}
	}

	if !dryRun {
		st.Files = nextFiles
		st.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
		report.LastSyncAt = st.LastSyncAt
		if err := a.saveObsidianSyncState(st); err != nil {
			return report, st, err
		}
	}
	return report, st, nil
}

var urlCredsRE = regexp.MustCompile(`(https?://)[^/\s@]+@`)

func redactURLCreds(text string) string {
	return urlCredsRE.ReplaceAllString(text, "${1}")
}

func sanitizeRemoteURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		if strings.Contains(raw, "@") {
			return redactURLCreds(raw)
		}
		if strings.Contains(raw, "?") {
			base, _, _ := strings.Cut(raw, "?")
			return base
		}
		return "<invalid-remote-url>"
	}
	changed := false
	if u.User != nil {
		u.User = nil
		changed = true
	}
	if u.RawQuery != "" {
		u.RawQuery = ""
		changed = true
	}
	if changed {
		return u.String()
	}
	return raw
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	env := setEnvironmentValue(os.Environ(), "GIT_TERMINAL_PROMPT", "0")
	env = setEnvironmentValue(env, "LC_ALL", "C")
	hasSSH := false
	for _, item := range env {
		if strings.HasPrefix(item, "GIT_SSH_COMMAND=") || (runtime.GOOS == "windows" && strings.HasPrefix(strings.ToLower(item), "git_ssh_command=")) {
			hasSSH = true
			break
		}
	}
	if !hasSSH {
		env = setEnvironmentValue(env, "GIT_SSH_COMMAND", "ssh -o BatchMode=yes")
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func gitToplevelMatches(ctx context.Context, dir string) (bool, error) {
	out, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return false, nil
	}
	topResolved, err := filepath.EvalSymlinks(strings.TrimSpace(out))
	if err != nil {
		topResolved = filepath.Clean(strings.TrimSpace(out))
	}
	dirResolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		dirResolved, _ = filepath.Abs(dir)
	}
	return normalizePathForCompare(topResolved) == normalizePathForCompare(dirResolved), nil
}

func inspectGit(dir string) gitRepoStatus {
	st := gitRepoStatus{}
	if _, err := exec.LookPath("git"); err != nil {
		return st
	}
	st.GitAvailable = true
	if strings.TrimSpace(dir) == "" {
		return st
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		st.Error = "directory not found"
		return st
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	match, err := gitToplevelMatches(ctx, dir)
	if err != nil || !match {
		return st
	}
	st.IsRepo = true
	if branch, berr := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD"); berr == nil {
		st.Branch = branch
	}
	if remote, rerr := runGit(ctx, dir, "remote", "get-url", "origin"); rerr == nil {
		st.Remote = sanitizeRemoteURL(remote)
	}
	if porcelain, perr := runGit(ctx, dir, "status", "--porcelain=v1", "-uall"); perr == nil && porcelain != "" {
		lines := strings.Split(porcelain, "\n")
		st.Changes = len(lines)
		st.Dirty = st.Changes > 0
	}
	if counts, cerr := runGit(ctx, dir, "rev-list", "--left-right", "--count", "@{u}...HEAD"); cerr == nil {
		parts := strings.Fields(counts)
		if len(parts) == 2 {
			st.Behind, _ = strconv.Atoi(parts[0])
			st.Ahead, _ = strconv.Atoi(parts[1])
		}
	}
	return st
}

func (a *App) handleObsidianStatus(w http.ResponseWriter, r *http.Request) {
	a.syncMu.Lock()
	st, err := a.loadObsidianSyncState()
	a.syncMu.Unlock()
	if err != nil {
		jsonError(w, 500, err)
		return
	}
	pathValid := false
	pathError := ""
	obsGit := gitRepoStatus{}
	if _, gerr := exec.LookPath("git"); gerr == nil {
		obsGit.GitAvailable = true
	}
	if st.ObsidianVaultPath != "" {
		resolved, verr := a.validateObsidianPath(st.ObsidianVaultPath)
		if verr != nil {
			pathError = verr.Error()
		} else {
			pathValid = true
			obsGit = inspectGit(resolved)
		}
	}
	writeJSON(w, map[string]any{
		"obsidianVaultPath": st.ObsidianVaultPath,
		"syncAssets":        st.SyncAssets,
		"lastSyncAt":        st.LastSyncAt,
		"trackedFiles":      len(st.Files),
		"pathValid":         pathValid,
		"pathError":         pathError,
		"vaultPath":         a.vaultDir,
		"obsidianGit":       obsGit,
		"vaultGit":          inspectGit(a.vaultDir),
	})
}

func (a *App) handleObsidianConfig(w http.ResponseWriter, r *http.Request) {
	if !tokenEqual(r.Header.Get("X-Vault-Token"), a.terminalToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		ObsidianVaultPath string `json:"obsidianVaultPath"`
		SyncAssets        bool   `json:"syncAssets"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, 400, err)
		return
	}
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	st, err := a.loadObsidianSyncState()
	if err != nil {
		jsonError(w, 500, err)
		return
	}
	trimmed := strings.TrimSpace(req.ObsidianVaultPath)
	if trimmed == "" {
		st.ObsidianVaultPath = ""
		st.SyncAssets = req.SyncAssets
		st.Files = map[string]obsidianSyncHash{}
		st.LastSyncAt = ""
	} else {
		resolved, verr := a.validateObsidianPath(trimmed)
		if verr != nil {
			jsonError(w, 400, verr)
			return
		}
		if normalizePathForCompare(st.ObsidianVaultPath) != normalizePathForCompare(resolved) {
			st.Files = map[string]obsidianSyncHash{}
			st.LastSyncAt = ""
		}
		st.ObsidianVaultPath = resolved
		st.SyncAssets = req.SyncAssets
	}
	if err := a.saveObsidianSyncState(st); err != nil {
		jsonError(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{
		"obsidianVaultPath": st.ObsidianVaultPath,
		"syncAssets":        st.SyncAssets,
		"lastSyncAt":        st.LastSyncAt,
		"trackedFiles":      len(st.Files),
	})
}

func (a *App) handleObsidianSync(w http.ResponseWriter, r *http.Request) {
	if !tokenEqual(r.Header.Get("X-Vault-Token"), a.terminalToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Mode   string `json:"mode"`
		DryRun bool   `json:"dryRun"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, 400, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "sync"
	}
	if mode != "import" && mode != "export" && mode != "sync" {
		jsonError(w, 400, errors.New("mode must be import, export, or sync"))
		return
	}
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	st, err := a.loadObsidianSyncState()
	if err != nil {
		jsonError(w, 500, err)
		return
	}
	resolved, err := a.validateObsidianPath(st.ObsidianVaultPath)
	if err != nil {
		jsonError(w, 400, err)
		return
	}
	report, _, err := a.runObsidianSync(resolved, mode, st.SyncAssets, req.DryRun, st)
	if err != nil {
		jsonError(w, 500, err)
		return
	}
	writeJSON(w, report)
}

func (a *App) handleObsidianGit(w http.ResponseWriter, r *http.Request) {
	if !tokenEqual(r.Header.Get("X-Vault-Token"), a.terminalToken) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Target  string `json:"target"`
		Action  string `json:"action"`
		Message string `json:"message"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, 400, err)
		return
	}
	if _, err := exec.LookPath("git"); err != nil {
		jsonError(w, 400, errors.New("git is not installed or not on PATH"))
		return
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if target != "obsidian" && target != "vault" {
		jsonError(w, 400, errors.New("target must be obsidian or vault"))
		return
	}
	if action != "init" && action != "pull" && action != "commit" && action != "push" {
		jsonError(w, 400, errors.New("action must be init, pull, commit, or push"))
		return
	}

	var dir string
	if target == "vault" {
		dir = a.vaultDir
	} else {
		a.syncMu.Lock()
		st, err := a.loadObsidianSyncState()
		a.syncMu.Unlock()
		if err != nil {
			jsonError(w, 500, err)
			return
		}
		resolved, err := a.validateObsidianPath(st.ObsidianVaultPath)
		if err != nil {
			jsonError(w, 400, err)
			return
		}
		dir = resolved
	}

	a.gitMu.Lock()
	defer a.gitMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	var output string
	var gerr error
	if action == "init" {
		if match, _ := gitToplevelMatches(ctx, dir); match {
			jsonError(w, 409, errors.New("directory is already a git repository"))
			return
		}
		output, gerr = runGit(ctx, dir, "init")
		if gerr == nil && target == "vault" {
			f, openErr := a.root.OpenFile(".gitignore", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if openErr != nil {
				if !errors.Is(openErr, os.ErrExist) {
					gerr = fmt.Errorf("initialized git repo but failed to create .gitignore: %w", openErr)
				}
			} else {
				_, werr := f.WriteString(vaultRepoGitignore)
				cerr := f.Close()
				if werr != nil {
					gerr = fmt.Errorf("initialized git repo but failed to write .gitignore: %w", werr)
				} else if cerr != nil {
					gerr = fmt.Errorf("initialized git repo but failed to close .gitignore: %w", cerr)
				}
			}
		}
	} else {
		match, _ := gitToplevelMatches(ctx, dir)
		if !match {
			jsonError(w, 400, errors.New("directory does not have its own git repository"))
			return
		}
		switch action {
		case "pull":
			output, gerr = runGit(ctx, dir, "pull", "--ff-only")
		case "commit":
			msg := strings.TrimSpace(req.Message)
			if msg == "" {
				msg = "Update vault notes"
			}
			if len(msg) > 200 {
				jsonError(w, 400, errors.New("commit message exceeds 200 characters"))
				return
			}
			if addOut, addErr := runGit(ctx, dir, "add", "-A"); addErr != nil {
				output, gerr = addOut, addErr
				break
			}
			if _, diffErr := runGit(ctx, dir, "diff", "--cached", "--quiet"); diffErr == nil {
				output = "Nothing to commit"
				break
			}
			output, gerr = runGit(ctx, dir, "commit", "-m", msg)
		case "push":
			output, gerr = runGit(ctx, dir, "push")
		}
	}

	if gerr != nil {
		if output == "" {
			output = gerr.Error()
		}
		writeJSONStatus(w, 400, map[string]any{
			"ok":     false,
			"target": target,
			"action": action,
			"error":  redactURLCreds(output),
			"status": inspectGit(dir),
		})
		return
	}
	writeJSON(w, map[string]any{
		"ok":     true,
		"target": target,
		"action": action,
		"output": redactURLCreds(output),
		"status": inspectGit(dir),
	})
}
