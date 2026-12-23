package sync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	gosync "sync"
	"time"

	"sefirot/internal/database"
	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

const (
	MaxSyncMarkdownBytes = 4 << 20
	MaxSyncAssetBytes    = 64 << 20
	ObsidianSyncFilename = "obsidian-sync.json"
	gitStatusCacheTTL    = 2 * time.Second
)

var (
	ErrBadInput = errors.New("invalid sync input")
	ErrConflict = errors.New("sync conflict")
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

const VaultRepoGitignore = `.sefirot/
.obsidian/
.trash/
node_modules/
index.db
index.db*
settings.json
obsidian-sync.json
.sefirot.lock
.sefirot-sync-*.tmp
research/*/*.pdf
*.bak
`

type PathLocker interface {
	LockPaths(paths ...string) func()
}

type SyncHash struct {
	MDHash      string `json:"mdHash"`
	HTMLHash    string `json:"htmlHash"`
	MDSize      int64  `json:"mdSize,omitempty"`
	MDMtimeNs   int64  `json:"mdMtimeNs,omitempty"`
	HTMLSize    int64  `json:"htmlSize,omitempty"`
	HTMLMtimeNs int64  `json:"htmlMtimeNs,omitempty"`
}

type SyncState struct {
	ObsidianVaultPath string              `json:"obsidianVaultPath"`
	SyncAssets        bool                `json:"syncAssets"`
	LastSyncAt        string              `json:"lastSyncAt,omitempty"`
	Files             map[string]SyncHash `json:"files"`
}

type SyncConflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type SyncReport struct {
	Mode           string         `json:"mode"`
	DryRun         bool           `json:"dryRun"`
	Imported       []string       `json:"imported"`
	Exported       []string       `json:"exported"`
	Unchanged      int            `json:"unchanged"`
	SkippedRawHTML []string       `json:"skippedRawHtml"`
	Conflicts      []SyncConflict `json:"conflicts"`
	Errors         []string       `json:"errors"`
	LastSyncAt     string         `json:"lastSyncAt,omitempty"`
}

type GitRepoStatus struct {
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

type StatusResponse struct {
	ObsidianVaultPath string        `json:"obsidianVaultPath"`
	SyncAssets        bool          `json:"syncAssets"`
	LastSyncAt        string        `json:"lastSyncAt"`
	TrackedFiles      int           `json:"trackedFiles"`
	PathValid         bool          `json:"pathValid"`
	PathError         string        `json:"pathError"`
	VaultPath         string        `json:"vaultPath"`
	ObsidianGit       GitRepoStatus `json:"obsidianGit"`
	VaultGit          GitRepoStatus `json:"vaultGit"`
}

type GitResult struct {
	OK     bool          `json:"ok"`
	Target string        `json:"target"`
	Action string        `json:"action"`
	Output string        `json:"output,omitempty"`
	Error  string        `json:"error,omitempty"`
	Status GitRepoStatus `json:"status"`
}

type cachedGitStatus struct {
	status  GitRepoStatus
	expires time.Time
}

type Service struct {
	root      *os.Root
	vaultDir  string
	db        *database.Database
	statePath string
	locker    PathLocker
	onChange  func(event, relPath string)

	syncMu     gosync.Mutex
	vaultGitMu gosync.Mutex
	obsGitMu   gosync.Mutex

	gitCacheMu gosync.Mutex
	gitCache   map[string]cachedGitStatus
}

type Options struct {
	Root      *os.Root
	VaultDir  string
	DB        *database.Database
	StatePath string
	Locker    PathLocker
	OnChange  func(event, relPath string)
}

func NewService(opts Options) *Service {
	return &Service{
		root:      opts.Root,
		vaultDir:  opts.VaultDir,
		db:        opts.DB,
		statePath: opts.StatePath,
		locker:    opts.Locker,
		onChange:  opts.OnChange,
		gitCache:  make(map[string]cachedGitStatus),
	}
}

func (s *Service) lockPath(p string) func() {
	if s.locker == nil {
		return func() {}
	}
	return s.locker.LockPaths(p)
}

func (s *Service) notify(event, relPath string) {
	if s.onChange != nil {
		s.onChange(event, relPath)
	}
}

func (s *Service) loadState() (SyncState, error) {
	st := SyncState{Files: map[string]SyncHash{}}
	raw, err := os.ReadFile(s.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return SyncState{Files: map[string]SyncHash{}}, err
	}
	if st.Files == nil {
		st.Files = map[string]SyncHash{}
	}
	return st, nil
}

func (s *Service) saveState(st SyncState) error {
	if st.Files == nil {
		st.Files = map[string]SyncHash{}
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.statePath), "obsidian-sync-*.tmp")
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
	if err := renameFileWithRetry(tmp.Name(), s.statePath); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

func renameFileWithRetry(from, to string) error {
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 6
	}
	var err error
	for i := 0; i < attempts; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) || i == attempts-1 {
			return err
		}
		time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
	}
	return err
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

func hasReservedSegment(absPath string) bool {
	cleaned := filepath.Clean(absPath)
	vol := filepath.VolumeName(cleaned)
	rest := strings.TrimPrefix(cleaned, vol)
	for _, part := range strings.Split(filepath.ToSlash(rest), "/") {
		if part == "" {
			continue
		}
		if indexing.IsReserved(part) {
			return true
		}
	}
	return false
}

func (s *Service) ValidateObsidianPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: obsidian vault path is required", ErrBadInput)
	}
	expanded := expandHome(trimmed)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%w: obsidian vault directory not accessible: %v", ErrBadInput, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: obsidian vault path must be a directory", ErrBadInput)
	}
	resolvedObs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	resolvedObs = filepath.Clean(resolvedObs)
	if filepath.Dir(resolvedObs) == resolvedObs {
		return "", fmt.Errorf("%w: obsidian vault path cannot be the filesystem root", ErrBadInput)
	}
	if home, herr := os.UserHomeDir(); herr == nil {
		resolvedHome, eherr := filepath.EvalSymlinks(home)
		if eherr != nil {
			resolvedHome = filepath.Clean(home)
		}
		if normalizePathForCompare(resolvedObs) == normalizePathForCompare(resolvedHome) {
			return "", fmt.Errorf("%w: obsidian vault path cannot be your home directory", ErrBadInput)
		}
	}
	resolvedVault, err := filepath.EvalSymlinks(s.vaultDir)
	if err != nil {
		resolvedVault, _ = filepath.Abs(s.vaultDir)
	}
	if isSameOrNested(resolvedVault, resolvedObs) || isSameOrNested(resolvedObs, resolvedVault) {
		return "", fmt.Errorf("%w: obsidian vault path cannot be the same as or nested inside the SEFIROT vault", ErrBadInput)
	}
	if hasReservedSegment(resolvedObs) {
		return "", fmt.Errorf("%w: obsidian vault path cannot be inside a reserved directory", ErrBadInput)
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

type fileStatInfo struct {
	exists  bool
	size    int64
	mtimeNs int64
}

func statRootFile(root *os.Root, rel string, limit int64) (fileStatInfo, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fileStatInfo{}, nil
		}
		return fileStatInfo{}, err
	}
	if !info.Mode().IsRegular() {
		return fileStatInfo{exists: true}, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > limit {
		return fileStatInfo{exists: true, size: info.Size(), mtimeNs: info.ModTime().UnixNano()}, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	return fileStatInfo{exists: true, size: info.Size(), mtimeNs: info.ModTime().UnixNano()}, nil
}

func hashRootFileLimited(root *os.Root, rel string, limit int64) (hash string, size, mtimeNs int64, exists bool, err error) {
	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, 0, false, nil
		}
		return "", 0, 0, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, 0, false, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, 0, true, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > limit {
		return "", info.Size(), info.ModTime().UnixNano(), true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, limit+1))
	if err != nil {
		return "", 0, 0, true, err
	}
	if n > limit {
		return "", n, info.ModTime().UnixNano(), true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	return hex.EncodeToString(h.Sum(nil)), info.Size(), info.ModTime().UnixNano(), true, nil
}

func readRootFileLimited(root *os.Root, rel string, limit int64) (data []byte, info os.FileInfo, exists bool, err error) {
	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, false, nil
		}
		return nil, nil, false, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, true, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > limit {
		return nil, info, true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, info, true, err
	}
	if int64(len(data)) > limit {
		return nil, info, true, fmt.Errorf("%s exceeds %d MiB sync limit", rel, limit>>20)
	}
	return data, info, true, nil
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
	renamed := false
	defer func() {
		if !renamed {
			_ = root.Remove(tmpRel)
		}
	}()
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
		return werr
	}
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 6
	}
	var rerr error
	for i := 0; i < attempts; i++ {
		if rerr = root.Rename(tmpRel, rel); rerr == nil {
			renamed = true
			break
		}
		if errors.Is(rerr, os.ErrNotExist) || errors.Is(rerr, os.ErrInvalid) || i == attempts-1 {
			return rerr
		}
		time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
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

func (s *Service) runObsidianSync(ctx context.Context, obsidianDir, mode string, syncAssets, dryRun bool, st SyncState) (SyncReport, SyncState, error) {
	report := SyncReport{
		Mode:           mode,
		DryRun:         dryRun,
		Imported:       []string{},
		Exported:       []string{},
		SkippedRawHTML: []string{},
		Conflicts:      []SyncConflict{},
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
	sefNotes, sefAssets, err := walkSyncDir(s.root, false, syncAssets)
	if err != nil {
		return report, st, err
	}

	nextFiles := map[string]SyncHash{}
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
	changedAny := false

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
		unlock := s.lockPath(htmlRel)
		s.syncSingleNote(ctx, obsRoot, key, normKey, htmlRel, mode, dryRun, allowImport, allowExport, st.Files, nextFiles, &report, &changedAny)
		unlock()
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
			unlock := s.lockPath(rel)
			s.syncSingleAsset(obsRoot, rel, normRel, mode, dryRun, allowImport, allowExport, st.Files, nextFiles, &report, &changedAny)
			unlock()
		}
	}

	if !dryRun {
		st.Files = nextFiles
		st.LastSyncAt = time.Now().UTC().Format(time.RFC3339)
		report.LastSyncAt = st.LastSyncAt
		if err := s.saveState(st); err != nil {
			return report, st, err
		}
		if changedAny {
			s.notify("tree-changed", "")
		}
		s.notify("sync-status", "")
	}
	return report, st, nil
}

func (s *Service) syncSingleNote(ctx context.Context, obsRoot *os.Root, key, normKey, htmlRel, mode string, dryRun, allowImport, allowExport bool, prevFiles, nextFiles map[string]SyncHash, report *SyncReport, changedAny *bool) {
	baseKey := key
	base, hasBase := prevFiles[baseKey]
	if !hasBase && normKey != key {
		base, hasBase = prevFiles[normKey]
		if hasBase {
			baseKey = normKey
		}
	}

	oStat, oErr := statRootFile(obsRoot, key, MaxSyncMarkdownBytes)
	if oErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", key, oErr))
		return
	}
	sStat, sErr := statRootFile(s.root, htmlRel, 32<<20)
	if sErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", htmlRel, sErr))
		return
	}
	if !oStat.exists && !sStat.exists {
		delete(nextFiles, baseKey)
		return
	}

	if oStat.exists && sStat.exists && hasBase &&
		base.MDHash != "" && base.HTMLHash != "" &&
		oStat.size == base.MDSize && oStat.mtimeNs == base.MDMtimeNs &&
		sStat.size == base.HTMLSize && sStat.mtimeNs == base.HTMLMtimeNs {
		report.Unchanged++
		return
	}

	var oBytes []byte
	var oInfo os.FileInfo
	oExists := oStat.exists
	if oExists {
		var rerr error
		oBytes, oInfo, oExists, rerr = readRootFileLimited(obsRoot, key, MaxSyncMarkdownBytes)
		if rerr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", key, rerr))
			return
		}
	}
	var sBytes []byte
	var sInfo os.FileInfo
	sExists := sStat.exists
	if sExists {
		var rerr error
		sBytes, sInfo, sExists, rerr = readRootFileLimited(s.root, htmlRel, 32<<20)
		if rerr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", htmlRel, rerr))
			return
		}
	}
	if !oExists && !sExists {
		delete(nextFiles, baseKey)
		return
	}

	var sMD string
	var sIsMD bool
	var sMDHash, sHTMLHash string
	var sSize, sMtimeNs int64
	if sExists {
		sMD, sIsMD = indexing.ExtractMarkdownSource(sBytes)
		sHTMLHash = sha256Hex(sBytes)
		if sIsMD {
			sMDHash = sha256Hex([]byte(sMD))
		}
		if sInfo != nil {
			sSize = sInfo.Size()
			sMtimeNs = sInfo.ModTime().UnixNano()
		}
	}
	var oMDHash string
	var oSize, oMtimeNs int64
	if oExists {
		oMDHash = sha256Hex(oBytes)
		if oInfo != nil {
			oSize = oInfo.Size()
			oMtimeNs = oInfo.ModTime().UnixNano()
		}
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
		if werr := vaultfs.WriteAtomic(s.root, htmlRel, raw); werr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", htmlRel, werr))
			return
		}
		if ierr := indexing.IndexFileContext(ctx, s.root, s.db, htmlRel); ierr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: index failed: %v", htmlRel, ierr))
		}
		var newHTMLSize, newHTMLMtime int64
		if info, serr := s.root.Lstat(htmlRel); serr == nil {
			newHTMLSize = info.Size()
			newHTMLMtime = info.ModTime().UnixNano()
		}
		nextFiles[key] = SyncHash{
			MDHash:      oMDHash,
			HTMLHash:    sha256Hex(raw),
			MDSize:      oSize,
			MDMtimeNs:   oMtimeNs,
			HTMLSize:    newHTMLSize,
			HTMLMtimeNs: newHTMLMtime,
		}
		report.Imported = append(report.Imported, htmlRel)
		*changedAny = true
		s.notify("note-updated", htmlRel)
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
		var newMDSize, newMDMtime int64
		if info, serr := obsRoot.Lstat(key); serr == nil {
			newMDSize = info.Size()
			newMDMtime = info.ModTime().UnixNano()
		}
		nextFiles[key] = SyncHash{
			MDHash:      sMDHash,
			HTMLHash:    sHTMLHash,
			MDSize:      newMDSize,
			MDMtimeNs:   newMDMtime,
			HTMLSize:    sSize,
			HTMLMtimeNs: sMtimeNs,
		}
		report.Exported = append(report.Exported, key)
	}

	if oExists && sExists {
		if !sIsMD {
			report.Conflicts = append(report.Conflicts, SyncConflict{Path: key, Reason: "SEFIROT note is raw HTML; cannot overwrite or export as Markdown"})
			return
		}
		if oMDHash == sMDHash {
			nextFiles[key] = SyncHash{
				MDHash:      oMDHash,
				HTMLHash:    sHTMLHash,
				MDSize:      oSize,
				MDMtimeNs:   oMtimeNs,
				HTMLSize:    sSize,
				HTMLMtimeNs: sMtimeNs,
			}
			report.Unchanged++
			return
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
			report.Conflicts = append(report.Conflicts, SyncConflict{Path: key, Reason: reason})
		}
		return
	}

	if oExists && !sExists {
		if mode == "import" {
			doImport()
		} else if mode == "sync" {
			if hasBase {
				report.Conflicts = append(report.Conflicts, SyncConflict{Path: key, Reason: "missing in SEFIROT (previously synced)"})
			} else {
				doImport()
			}
		}
		return
	}

	if sExists && !oExists {
		if !sIsMD {
			report.SkippedRawHTML = append(report.SkippedRawHTML, htmlRel)
			return
		}
		if mode == "export" {
			doExport()
		} else if mode == "sync" {
			if hasBase {
				report.Conflicts = append(report.Conflicts, SyncConflict{Path: key, Reason: "missing in Obsidian (previously synced)"})
			} else {
				doExport()
			}
		}
	}
}

func (s *Service) syncSingleAsset(obsRoot *os.Root, rel, normRel, mode string, dryRun, allowImport, allowExport bool, prevFiles, nextFiles map[string]SyncHash, report *SyncReport, changedAny *bool) {
	baseKey := "asset:" + normRel
	base, hasBase := prevFiles[baseKey]
	if !hasBase {
		legacyKey := "asset:" + rel
		if v, ok := prevFiles[legacyKey]; ok {
			base = v
			hasBase = true
			delete(nextFiles, legacyKey)
		}
	}

	oStat, oErr := statRootFile(obsRoot, rel, MaxSyncAssetBytes)
	if oErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, oErr))
		return
	}
	sStat, sErr := statRootFile(s.root, rel, MaxSyncAssetBytes)
	if sErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, sErr))
		return
	}
	if !oStat.exists && !sStat.exists {
		delete(nextFiles, baseKey)
		return
	}

	if oStat.exists && sStat.exists && hasBase &&
		base.MDHash != "" && base.HTMLHash != "" &&
		oStat.size == base.MDSize && oStat.mtimeNs == base.MDMtimeNs &&
		sStat.size == base.HTMLSize && sStat.mtimeNs == base.HTMLMtimeNs {
		report.Unchanged++
		return
	}

	oHash, oSize, oMtime, oExists, oErr := hashRootFileLimited(obsRoot, rel, MaxSyncAssetBytes)
	if oErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, oErr))
		return
	}
	sHash, sSize, sMtime, sExists, sErr := hashRootFileLimited(s.root, rel, MaxSyncAssetBytes)
	if sErr != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", rel, sErr))
		return
	}
	if !oExists && !sExists {
		delete(nextFiles, baseKey)
		return
	}

	importAsset := func() {
		if dryRun {
			report.Imported = append(report.Imported, rel)
			return
		}
		oBytes, _, exists, rerr := readRootFileLimited(obsRoot, rel, MaxSyncAssetBytes)
		if rerr != nil || !exists {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: read failed: %v", rel, rerr))
			return
		}
		if werr := vaultfs.WriteAtomic(s.root, rel, oBytes); werr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", rel, werr))
			return
		}
		var newSize, newMtime int64
		if info, serr := s.root.Lstat(rel); serr == nil {
			newSize = info.Size()
			newMtime = info.ModTime().UnixNano()
		}
		nextFiles[baseKey] = SyncHash{
			MDHash:      oHash,
			HTMLHash:    oHash,
			MDSize:      oSize,
			MDMtimeNs:   oMtime,
			HTMLSize:    newSize,
			HTMLMtimeNs: newMtime,
		}
		report.Imported = append(report.Imported, rel)
		*changedAny = true
	}

	exportAsset := func() {
		if dryRun {
			report.Exported = append(report.Exported, rel)
			return
		}
		sBytes, _, exists, rerr := readRootFileLimited(s.root, rel, MaxSyncAssetBytes)
		if rerr != nil || !exists {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: read failed: %v", rel, rerr))
			return
		}
		if werr := writeAtomicRoot(obsRoot, rel, sBytes); werr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: write failed: %v", rel, werr))
			return
		}
		var newSize, newMtime int64
		if info, serr := obsRoot.Lstat(rel); serr == nil {
			newSize = info.Size()
			newMtime = info.ModTime().UnixNano()
		}
		nextFiles[baseKey] = SyncHash{
			MDHash:      sHash,
			HTMLHash:    sHash,
			MDSize:      newSize,
			MDMtimeNs:   newMtime,
			HTMLSize:    sSize,
			HTMLMtimeNs: sMtime,
		}
		report.Exported = append(report.Exported, rel)
	}

	if oExists && sExists {
		if oHash == sHash {
			nextFiles[baseKey] = SyncHash{
				MDHash:      oHash,
				HTMLHash:    sHash,
				MDSize:      oSize,
				MDMtimeNs:   oMtime,
				HTMLSize:    sSize,
				HTMLMtimeNs: sMtime,
			}
			report.Unchanged++
			return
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
			report.Conflicts = append(report.Conflicts, SyncConflict{Path: rel, Reason: "asset differs on both sides"})
		}
		return
	}
	if oExists {
		if mode == "import" || (mode == "sync" && !hasBase) {
			importAsset()
		} else if mode == "sync" {
			report.Conflicts = append(report.Conflicts, SyncConflict{Path: rel, Reason: "asset missing in SEFIROT (previously synced)"})
		}
	} else if sExists {
		if mode == "export" || (mode == "sync" && !hasBase) {
			exportAsset()
		} else if mode == "sync" {
			report.Conflicts = append(report.Conflicts, SyncConflict{Path: rel, Reason: "asset missing in Obsidian (previously synced)"})
		}
	}
}

var (
	urlCredsRE    = regexp.MustCompile(`(?i)((?:https?|ssh|git|ftp)://)[^\s/]+@`)
	querySecretRE = regexp.MustCompile(`(?i)([?&](?:token|access_token|password|secret)=)[^&\s"'<>]+`)
)

func RedactURLCreds(text string) string {
	out := urlCredsRE.ReplaceAllString(text, "${1}")
	return querySecretRE.ReplaceAllString(out, "${1}[redacted]")
}

func SanitizeRemoteURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		redacted := RedactURLCreds(raw)
		if strings.Contains(redacted, "://") {
			scheme, rest, _ := strings.Cut(redacted, "://")
			if slash := strings.IndexAny(rest, "/?#"); slash >= 0 {
				authority := rest[:slash]
				if at := strings.LastIndex(authority, "@"); at >= 0 {
					redacted = scheme + "://" + authority[at+1:] + rest[slash:]
				}
			} else if at := strings.LastIndex(rest, "@"); at >= 0 {
				redacted = scheme + "://" + rest[at+1:]
			}
		}
		if base, _, hasFrag := strings.Cut(redacted, "#"); hasFrag {
			redacted = base
		}
		if base, _, hasQuery := strings.Cut(redacted, "?"); hasQuery {
			return base
		}
		if strings.Contains(redacted, "://") {
			return redacted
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
	if u.Fragment != "" {
		u.Fragment = ""
		changed = true
	}
	if changed {
		return u.String()
	}
	return raw
}

func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	for i, item := range env {
		matches := strings.HasPrefix(item, prefix)
		if runtime.GOOS == "windows" && len(item) >= len(prefix) {
			matches = strings.EqualFold(item[:len(prefix)], prefix)
		}
		if matches {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	env := setEnvValue(os.Environ(), "GIT_TERMINAL_PROMPT", "0")
	env = setEnvValue(env, "LC_ALL", "C")
	hasSSH := false
	for _, item := range env {
		if strings.HasPrefix(item, "GIT_SSH_COMMAND=") || (runtime.GOOS == "windows" && strings.HasPrefix(strings.ToLower(item), "git_ssh_command=")) {
			hasSSH = true
			break
		}
	}
	if !hasSSH {
		env = setEnvValue(env, "GIT_SSH_COMMAND", "ssh -o BatchMode=yes")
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

func readOriginRemoteFromConfig(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	inOrigin := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			inOrigin = strings.EqualFold(section, `remote "origin"`)
			continue
		}
		if inOrigin {
			key, val, ok := strings.Cut(trimmed, "=")
			if ok && strings.EqualFold(strings.TrimSpace(key), "url") {
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}

func parsePorcelainV2(output string, st *GitRepoStatus) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# branch.head ") {
			st.Branch = strings.TrimPrefix(line, "# branch.head ")
			continue
		}
		if strings.HasPrefix(line, "# branch.ab ") {
			fields := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			for _, f := range fields {
				if strings.HasPrefix(f, "+") {
					st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f, "+"))
				} else if strings.HasPrefix(f, "-") {
					st.Behind, _ = strconv.Atoi(strings.TrimPrefix(f, "-"))
				}
			}
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		st.Changes++
	}
	st.Dirty = st.Changes > 0
}

func (s *Service) invalidateGitCache(dir string) {
	s.gitCacheMu.Lock()
	delete(s.gitCache, normalizePathForCompare(dir))
	s.gitCacheMu.Unlock()
}

func (s *Service) inspectGitCached(dir string) GitRepoStatus {
	if strings.TrimSpace(dir) == "" {
		return InspectGit(dir)
	}
	key := normalizePathForCompare(dir)
	s.gitCacheMu.Lock()
	if entry, ok := s.gitCache[key]; ok && time.Now().Before(entry.expires) {
		s.gitCacheMu.Unlock()
		return entry.status
	}
	s.gitCacheMu.Unlock()

	st := InspectGit(dir)
	s.gitCacheMu.Lock()
	s.gitCache[key] = cachedGitStatus{status: st, expires: time.Now().Add(gitStatusCacheTTL)}
	s.gitCacheMu.Unlock()
	return st
}

func InspectGit(dir string) GitRepoStatus {
	st := GitRepoStatus{}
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
	if porcelain, perr := runGit(ctx, dir, "status", "--porcelain=v2", "--branch", "-uall"); perr == nil {
		parsePorcelainV2(porcelain, &st)
	}
	if remote := readOriginRemoteFromConfig(dir); remote != "" {
		st.Remote = SanitizeRemoteURL(remote)
	}
	return st
}

func (s *Service) Status() (StatusResponse, error) {
	s.syncMu.Lock()
	st, err := s.loadState()
	s.syncMu.Unlock()
	if err != nil {
		return StatusResponse{}, err
	}
	pathValid := false
	pathError := ""
	obsGit := GitRepoStatus{}
	if _, gerr := exec.LookPath("git"); gerr == nil {
		obsGit.GitAvailable = true
	}
	if st.ObsidianVaultPath != "" {
		resolved, verr := s.ValidateObsidianPath(st.ObsidianVaultPath)
		if verr != nil {
			pathError = verr.Error()
		} else {
			pathValid = true
			obsGit = s.inspectGitCached(resolved)
		}
	}
	return StatusResponse{
		ObsidianVaultPath: st.ObsidianVaultPath,
		SyncAssets:        st.SyncAssets,
		LastSyncAt:        st.LastSyncAt,
		TrackedFiles:      len(st.Files),
		PathValid:         pathValid,
		PathError:         pathError,
		VaultPath:         s.vaultDir,
		ObsidianGit:       obsGit,
		VaultGit:          s.inspectGitCached(s.vaultDir),
	}, nil
}

func (s *Service) Configure(obsidianVaultPath string, syncAssets bool) (SyncState, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	st, err := s.loadState()
	if err != nil {
		return SyncState{}, err
	}
	trimmed := strings.TrimSpace(obsidianVaultPath)
	if trimmed == "" {
		st.ObsidianVaultPath = ""
		st.SyncAssets = syncAssets
		st.Files = map[string]SyncHash{}
		st.LastSyncAt = ""
	} else {
		resolved, verr := s.ValidateObsidianPath(trimmed)
		if verr != nil {
			return SyncState{}, verr
		}
		if normalizePathForCompare(st.ObsidianVaultPath) != normalizePathForCompare(resolved) {
			st.Files = map[string]SyncHash{}
			st.LastSyncAt = ""
		}
		st.ObsidianVaultPath = resolved
		st.SyncAssets = syncAssets
	}
	if err := s.saveState(st); err != nil {
		return SyncState{}, err
	}
	return st, nil
}

func (s *Service) Sync(mode string, dryRun bool) (SyncReport, error) {
	return s.SyncContext(context.Background(), mode, dryRun)
}

func (s *Service) SyncContext(ctx context.Context, mode string, dryRun bool) (SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "sync"
	}
	if mode != "import" && mode != "export" && mode != "sync" {
		return SyncReport{}, fmt.Errorf("%w: mode must be import, export, or sync", ErrBadInput)
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	st, err := s.loadState()
	if err != nil {
		return SyncReport{}, err
	}
	resolved, err := s.ValidateObsidianPath(st.ObsidianVaultPath)
	if err != nil {
		return SyncReport{}, err
	}
	report, _, err := s.runObsidianSync(ctx, resolved, mode, st.SyncAssets, dryRun, st)
	return report, err
}

func (s *Service) Git(ctx context.Context, target, action, message string) (GitResult, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return GitResult{}, fmt.Errorf("%w: git is not installed or not on PATH", ErrBadInput)
	}
	target = strings.ToLower(strings.TrimSpace(target))
	action = strings.ToLower(strings.TrimSpace(action))
	if target != "obsidian" && target != "vault" {
		return GitResult{}, fmt.Errorf("%w: target must be obsidian or vault", ErrBadInput)
	}
	if action != "init" && action != "pull" && action != "commit" && action != "push" {
		return GitResult{}, fmt.Errorf("%w: action must be init, pull, commit, or push", ErrBadInput)
	}

	var dir string
	var mu *gosync.Mutex
	if target == "vault" {
		dir = s.vaultDir
		mu = &s.vaultGitMu
	} else {
		s.syncMu.Lock()
		st, err := s.loadState()
		s.syncMu.Unlock()
		if err != nil {
			return GitResult{}, err
		}
		resolved, err := s.ValidateObsidianPath(st.ObsidianVaultPath)
		if err != nil {
			return GitResult{}, err
		}
		dir = resolved
		mu = &s.obsGitMu
	}

	mu.Lock()
	defer mu.Unlock()
	defer s.invalidateGitCache(dir)

	gitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var output string
	var gerr error
	if action == "init" {
		if match, _ := gitToplevelMatches(gitCtx, dir); match {
			return GitResult{}, fmt.Errorf("%w: directory is already a git repository", ErrConflict)
		}
		output, gerr = runGit(gitCtx, dir, "init")
		if gerr == nil && target == "vault" {
			f, openErr := s.root.OpenFile(".gitignore", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if openErr != nil {
				if !errors.Is(openErr, os.ErrExist) {
					gerr = fmt.Errorf("initialized git repo but failed to create .gitignore: %w", openErr)
				}
			} else {
				_, werr := f.WriteString(VaultRepoGitignore)
				cerr := f.Close()
				if werr != nil {
					gerr = fmt.Errorf("initialized git repo but failed to write .gitignore: %w", werr)
				} else if cerr != nil {
					gerr = fmt.Errorf("initialized git repo but failed to close .gitignore: %w", cerr)
				}
			}
		}
	} else {
		match, _ := gitToplevelMatches(gitCtx, dir)
		if !match {
			return GitResult{}, fmt.Errorf("%w: directory does not have its own git repository", ErrBadInput)
		}
		switch action {
		case "pull":
			output, gerr = runGit(gitCtx, dir, "pull", "--ff-only")
		case "commit":
			msg := strings.TrimSpace(message)
			if msg == "" {
				msg = "Update vault notes"
			}
			if len(msg) > 200 {
				return GitResult{}, fmt.Errorf("%w: commit message exceeds 200 characters", ErrBadInput)
			}
			if addOut, addErr := runGit(gitCtx, dir, "add", "-A"); addErr != nil {
				output, gerr = addOut, addErr
				break
			}
			if _, diffErr := runGit(gitCtx, dir, "diff", "--cached", "--quiet"); diffErr == nil {
				output = "Nothing to commit"
				break
			}
			output, gerr = runGit(gitCtx, dir, "commit", "-m", msg)
		case "push":
			output, gerr = runGit(gitCtx, dir, "push")
		}
	}

	status := InspectGit(dir)
	if gerr != nil {
		if output == "" {
			output = gerr.Error()
		}
		return GitResult{
			OK:     false,
			Target: target,
			Action: action,
			Error:  RedactURLCreds(output),
			Status: status,
		}, nil
	}
	return GitResult{
		OK:     true,
		Target: target,
		Action: action,
		Output: RedactURLCreds(output),
		Status: status,
	}, nil
}
