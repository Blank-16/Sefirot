package server

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strings"

	"sefirot/internal/indexing"
)

var (
	maxArchiveBytes   int64 = 2 << 30
	maxEntryBytes     int64 = 128 << 20
	maxExpandedBytes  int64 = 2 << 30
	maxArchiveEntries       = 100000
)

var errArchiveLimit = errors.New("archive entry exceeds size limit")

var precompressedExts = map[string]bool{
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".webp":  true,
	".gif":   true,
	".pdf":   true,
	".zip":   true,
	".gz":    true,
	".mp4":   true,
	".webm":  true,
	".woff":  true,
	".woff2": true,
}

func (a *App) handleExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="sefirot-archive.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	if err := a.writeArchive(zw); err != nil {
		log.Printf("vault export: %v", err)
	}
}

func (a *App) writeArchive(zw *zip.Writer) error {
	var walk func(string) error
	walk = func(dir string) error {
		entries, err := indexing.ReadDir(a.root, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			rel := entry.Name()
			if dir != "." {
				rel = path.Join(dir, entry.Name())
			}
			if indexing.IsReserved(rel) || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if entry.IsDir() {
				if err := walk(rel); err != nil {
					return err
				}
				continue
			}
			if err := a.addToArchive(zw, rel); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk("."); err != nil {
		_ = zw.Close()
		return err
	}
	return zw.Close()
}

func (a *App) addToArchive(zw *zip.Writer, rel string) error {
	f, err := a.root.Open(rel)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if info.Size() > maxEntryBytes {
		return fmt.Errorf("%s exceeds the %d MiB per-file export limit", rel, maxEntryBytes>>20)
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = rel
	if precompressedExts[strings.ToLower(path.Ext(rel))] {
		header.Method = zip.Store
	} else {
		header.Method = zip.Deflate
	}
	dst, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, f)
	return err
}

type importReport struct {
	Imported    []string `json:"imported"`
	Skipped     []string `json:"skipped"`
	IndexErrors []string `json:"indexErrors"`
	Count       int      `json:"count"`
}

type limitedCounter struct {
	r     io.Reader
	n     int64
	limit int64
}

func (l *limitedCounter) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += int64(n)
	if l.n > l.limit {
		return n, errArchiveLimit
	}
	return n, err
}

func shouldSkipImportFile(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	if base == "index.db" {
		return true
	}
	if strings.HasSuffix(base, ".db-wal") || strings.HasSuffix(base, ".db-shm") || strings.HasSuffix(base, ".db-journal") {
		return true
	}
	if strings.Contains(base, ".pre-v") && strings.HasSuffix(base, ".bak") {
		return true
	}
	return false
}

func (a *App) handleImport(w http.ResponseWriter, r *http.Request) {
	tmp, err := os.CreateTemp("", "sefirot-import-*.zip")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(r.Body, maxArchiveBytes+1))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if n > maxArchiveBytes {
		jsonError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("archive exceeds %d GiB limit", maxArchiveBytes>>30))
		return
	}
	reader, err := zip.NewReader(tmp, n)
	if err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("invalid ZIP archive: %w", err))
		return
	}
	if len(reader.File) > maxArchiveEntries {
		jsonError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("archive has more than %d entries", maxArchiveEntries))
		return
	}

	type planned struct {
		file *zip.File
		rel  string
	}
	var plan []planned
	report := importReport{Imported: []string{}, Skipped: []string{}, IndexErrors: []string{}}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if file.Mode()&os.ModeSymlink != 0 {
			jsonError(w, http.StatusBadRequest, errors.New("symbolic links are not allowed in vault imports"))
			return
		}
		rel, perr := indexing.SafeRelativePath(file.Name)
		if perr != nil || strings.Contains(file.Name, `\`) || rel != file.Name {
			jsonError(w, http.StatusBadRequest, fmt.Errorf("unsafe archive path: %q", file.Name))
			return
		}
		if shouldSkipImportFile(rel) {
			report.Skipped = append(report.Skipped, rel)
			continue
		}
		if file.UncompressedSize64 > uint64(maxEntryBytes) {
			jsonError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("archive entry %s exceeds %d MiB limit", rel, maxEntryBytes>>20))
			return
		}
		plan = append(plan, planned{file, rel})
	}

	paths := make([]string, 0, len(plan))
	for _, item := range plan {
		paths = append(paths, item.rel)
	}
	unlock := a.locks.LockPaths(paths...)
	defer unlock()

	var created []string
	touchedDirs := map[string]struct{}{}
	rollback := func() {
		for _, rel := range created {
			_ = a.root.Remove(rel)
		}
	}
	var expanded int64
	for _, item := range plan {
		if _, openErr := a.root.Lstat(item.rel); openErr == nil {
			report.Skipped = append(report.Skipped, item.rel)
			continue
		} else if !errors.Is(openErr, os.ErrNotExist) {
			rollback()
			jsonError(w, http.StatusBadRequest, openErr)
			return
		}
		if err := indexing.EnsureRootDirs(a.root, item.rel); err != nil {
			rollback()
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		src, err := item.file.Open()
		if err != nil {
			rollback()
			jsonError(w, http.StatusBadRequest, err)
			return
		}
		dst, err := a.root.OpenFile(item.rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, os.ErrExist) {
			_ = src.Close()
			report.Skipped = append(report.Skipped, item.rel)
			continue
		}
		if err != nil {
			_ = src.Close()
			rollback()
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		counter := &limitedCounter{r: src, limit: maxEntryBytes}
		written, copyErr := io.Copy(dst, counter)
		_ = src.Close()
		syncErr := error(nil)
		if copyErr == nil {
			syncErr = dst.Sync()
		}
		closeErr := dst.Close()
		if copyErr != nil {
			_ = a.root.Remove(item.rel)
			rollback()
			status := http.StatusInternalServerError
			if errors.Is(copyErr, errArchiveLimit) {
				status = http.StatusRequestEntityTooLarge
			}
			jsonError(w, status, fmt.Errorf("%s: %w", item.rel, copyErr))
			return
		}
		if syncErr != nil || closeErr != nil {
			_ = a.root.Remove(item.rel)
			rollback()
			if syncErr != nil {
				jsonError(w, http.StatusInternalServerError, syncErr)
			} else {
				jsonError(w, http.StatusInternalServerError, closeErr)
			}
			return
		}
		expanded += written
		if expanded > maxExpandedBytes {
			_ = a.root.Remove(item.rel)
			rollback()
			jsonError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("expanded archive exceeds %d GiB limit", maxExpandedBytes>>30))
			return
		}
		created = append(created, item.rel)
		touchedDirs[path.Dir(item.rel)] = struct{}{}
		report.Imported = append(report.Imported, item.rel)
	}
	for dir := range touchedDirs {
		if df, err := a.root.Open(dir); err == nil {
			_ = df.Sync()
			_ = df.Close()
		}
	}
	for _, rel := range created {
		if strings.EqualFold(path.Ext(rel), ".html") {
			if err := indexing.IndexFileContext(r.Context(), a.root, a.db, rel); err != nil {
				report.IndexErrors = append(report.IndexErrors, rel+": "+err.Error())
			}
		}
	}
	if _, err := a.RebuildResearch(r.Context()); err != nil {
		report.IndexErrors = append(report.IndexErrors, "research: "+err.Error())
	}
	if len(created) > 0 {
		a.tree.invalidate()
		if a.embeddings != nil {
			a.embeddings.Notify()
		}
		a.emitEvent("tree-changed", "")
		a.emitEvent("research-updated", "")
	}
	report.Count = len(report.Imported)
	writeJSON(w, report)
}
