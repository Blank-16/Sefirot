package indexing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/fsnotify/fsnotify"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sefirot/internal/database"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	TimestampFormat = "2006-01-02T15:04:05.000000000Z"
	maxFailedLog    = 20
	maxNoteBytes    = 32 << 20
)

var errPermanentNote = errors.New("permanent note error")

func ReadRootFile(root *os.Root, name string) ([]byte, error) {
	data, _, err := ReadRootFileWithInfo(root, name)
	return data, err
}

func ReadRootFileWithInfo(root *os.Root, name string) ([]byte, os.FileInfo, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: vault note is not a regular file", errPermanentNote)
	}
	if info.Size() > maxNoteBytes {
		return nil, nil, fmt.Errorf("%w: HTML note exceeds 32 MiB indexing limit", errPermanentNote)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxNoteBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxNoteBytes {
		return nil, nil, fmt.Errorf("%w: HTML note exceeds 32 MiB indexing limit", errPermanentNote)
	}
	return data, info, nil
}

func IndexFile(root *os.Root, db *database.Database, rel string) error {
	return indexFile(context.Background(), root, db, rel, false)
}

func IndexFileContext(ctx context.Context, root *os.Root, db *database.Database, rel string) error {
	return indexFile(ctx, root, db, rel, false)
}

func buildIndexedNote(rel string, raw []byte, info os.FileInfo, contentHash string, force bool) (database.IndexedNote, error) {
	updatedAt := ""
	var fileSize, mtimeNs int64
	if info != nil {
		updatedAt = info.ModTime().UTC().Format(TimestampFormat)
		fileSize = info.Size()
		mtimeNs = info.ModTime().UnixNano()
	}
	clean := StripSourceComment(raw)
	title, plain, links, relationships, metadata, err := ExtractHTMLDetails(clean)
	if err != nil {
		return database.IndexedNote{}, fmt.Errorf("%w: %v", errPermanentNote, err)
	}
	if title == "" || title == "Untitled" {
		title = strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	}
	if source, isMarkdown := ExtractMarkdownSource(raw); isMarkdown {
		front, _ := ParseFrontMatter(source)
		metadata.Aliases = append(metadata.Aliases, front.list("aliases")...)
		metadata.Tags = append(metadata.Tags, front.list("tags")...)
		if metadata.DocType == "" {
			metadata.DocType = front.first("type")
		}
		if metadata.Description == "" {
			metadata.Description = front.first("description")
		}
		if t := front.first("title"); t != "" {
			title = t
		}
	}
	metadata.Tags = normalizeTags(metadata.Tags)
	metadata.Aliases = dedupePreserveOrder(metadata.Aliases)
	metadata.DocType = strings.TrimSpace(metadata.DocType)
	if metadata.DocType == "" {
		metadata.DocType = "note"
	}
	summary := metadata.Summary
	if summary == "" {
		summary = database.SummarizeDocument(plain)
	}
	shortSummary := database.SummarizeWords(summary, 18)
	detailedSummary := database.SummarizeWords(plain, 120)
	return database.IndexedNote{
		Path:          rel,
		Title:         title,
		PlainText:     plain,
		Summary:       summary,
		SummaryShort:  shortSummary,
		SummaryDetail: detailedSummary,
		Headings:      metadata.Headings,
		Description:   metadata.Description,
		DocType:       metadata.DocType,
		Tags:          metadata.Tags,
		Aliases:       metadata.Aliases,
		ContentHash:   contentHash,
		ContentHTML:   string(raw),
		FileSize:      fileSize,
		MtimeNs:       mtimeNs,
		Links:         links,
		Relationships: relationships,
		UpdatedAt:     updatedAt,
		Force:         force,
	}, nil
}

func indexFile(ctx context.Context, root *os.Root, db *database.Database, rel string, force bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		return nil
	}
	raw, info, err := ReadRootFileWithInfo(root, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return db.Delete(ctx, rel)
		}
		return err
	}
	hash := sha256.Sum256(raw)
	contentHash := hex.EncodeToString(hash[:])
	if !force {
		if same, hashErr := db.HasHash(ctx, rel, contentHash); hashErr != nil {
			return hashErr
		} else if same {
			return nil
		}
	}
	note, err := buildIndexedNote(rel, raw, info, contentHash, force)
	if err != nil {
		return err
	}
	return db.Upsert(ctx, note)
}

func RebuildIndex(root *os.Root, db *database.Database) error {
	return RebuildIndexContext(context.Background(), root, db)
}

const rebuildBatchSize = 64

func RebuildIndexContext(ctx context.Context, root *os.Root, db *database.Database) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	force := db.ReindexRequired(ctx)
	var stats map[string]database.NoteStat
	var statsErr error
	if !force {
		stats, statsErr = db.NoteStats(ctx)
	}
	permanentFailures := 0
	transientFailures := 0
	var failedPaths []string
	recordFailure := func(rel string, err error) {
		if errors.Is(err, errPermanentNote) {
			permanentFailures++
		} else {
			transientFailures++
		}
		if len(failedPaths) < maxFailedLog {
			failedPaths = append(failedPaths, rel)
		}
		log.Printf("index %s: %v", rel, err)
	}
	batch := make([]database.IndexedNote, 0, rebuildBatchSize)
	flushBatch := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := db.UpsertBatch(ctx, batch); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			for _, note := range batch {
				if uerr := db.Upsert(ctx, note); uerr != nil {
					if errors.Is(uerr, context.Canceled) || errors.Is(uerr, context.DeadlineExceeded) {
						return uerr
					}
					recordFailure(note.Path, uerr)
				}
			}
		}
		batch = batch[:0]
		return nil
	}
	existing := map[string]struct{}{}
	var walk func(string) error
	walk = func(dir string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := ReadDir(root, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			rel := entry.Name()
			if dir != "." && dir != "" {
				rel = path.Join(dir, entry.Name())
			}
			if IsReserved(rel) {
				continue
			}
			if entry.IsDir() {
				if err := walk(rel); err != nil {
					return err
				}
				continue
			}
			if !strings.EqualFold(path.Ext(entry.Name()), ".html") {
				continue
			}
			existing[rel] = struct{}{}
			var cached database.NoteStat
			hasCached := false
			if !force && statsErr == nil {
				cached, hasCached = stats[rel]
				if hasCached && cached.ContentHash != "" {
					if info, infoErr := entry.Info(); infoErr == nil && cached.FileSize == info.Size() && cached.MtimeNs == info.ModTime().UnixNano() {
						continue
					}
				}
			}
			raw, info, err := ReadRootFileWithInfo(root, rel)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return err
				}
				recordFailure(rel, err)
				continue
			}
			hash := sha256.Sum256(raw)
			contentHash := hex.EncodeToString(hash[:])
			if !force && hasCached && info != nil && cached.ContentHash == contentHash && cached.FileSize == info.Size() && cached.MtimeNs == info.ModTime().UnixNano() {
				continue
			}
			note, err := buildIndexedNote(rel, raw, info, contentHash, force)
			if err != nil {
				recordFailure(rel, err)
				continue
			}
			batch = append(batch, note)
			if len(batch) >= rebuildBatchSize {
				if err := flushBatch(); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk("."); err != nil {
		return err
	}
	if err := flushBatch(); err != nil {
		return err
	}
	if err := db.PruneMissing(ctx, existing); err != nil {
		return err
	}
	if force {
		totalFailures := permanentFailures + transientFailures
		omitted := totalFailures - len(failedPaths)
		suffix := ""
		if omitted > 0 {
			suffix = fmt.Sprintf(" (and %d more)", omitted)
		}
		if transientFailures > 0 {
			log.Printf("reindex hit %d transient and %d permanent failure(s): %s%s; keeping reindex flag", transientFailures, permanentFailures, strings.Join(failedPaths, ", "), suffix)
			return nil
		}
		if permanentFailures > 0 {
			log.Printf("reindex finished with %d permanent failure(s): %s%s; clearing reindex flag", permanentFailures, strings.Join(failedPaths, ", "), suffix)
		}
		return db.ClearReindexRequired(ctx)
	}
	return nil
}

type VaultWatcher struct {
	watcher *fsnotify.Watcher
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	once    sync.Once
	wg      sync.WaitGroup
	timerWG sync.WaitGroup
}

func (v *VaultWatcher) Close() error {
	var err error
	v.once.Do(func() {
		v.cancel()
		close(v.done)
		err = v.watcher.Close()
		v.wg.Wait()
		v.timerWG.Wait()
	})
	return err
}

func StartWatcher(root *os.Root, db *database.Database, vaultDir string) (*VaultWatcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	v := &VaultWatcher{watcher: w, ctx: ctx, cancel: cancel, done: make(chan struct{})}
	vaultPath, err := filepath.Abs(vaultDir)
	if err != nil {
		cancel()
		_ = w.Close()
		return nil, err
	}
	addTree := func(start string) {
		_ = filepath.WalkDir(start, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				return nil
			}
			if d.IsDir() {
				if relPath, relErr := filepath.Rel(vaultPath, p); relErr == nil && IsReserved(filepath.ToSlash(relPath)) {
					return filepath.SkipDir
				}
				if err := w.Add(p); err != nil {
					log.Printf("watch %s: %v", p, err)
				}
			}
			return nil
		})
	}
	addTree(vaultPath)
	var mu sync.Mutex
	timers := map[string]*time.Timer{}
	v.wg.Add(2)
	go func() {
		defer v.wg.Done()
		for {
			select {
			case <-v.done:
				return
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if ev.Op&fsnotify.Create != 0 {
					rel, relErr := filepath.Rel(vaultPath, ev.Name)
					if relErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						if f, openErr := root.Open(filepath.ToSlash(rel)); openErr == nil {
							info, statErr := f.Stat()
							_ = f.Close()
							if statErr == nil && info.IsDir() {
								addTree(ev.Name)
							}
						}
					}
				}
				if relEvent, relErr := filepath.Rel(vaultPath, ev.Name); relErr == nil && IsReserved(filepath.ToSlash(relEvent)) {
					continue
				}
				if !strings.EqualFold(filepath.Ext(ev.Name), ".html") || ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
					continue
				}
				name := ev.Name
				mu.Lock()
				if v.ctx.Err() != nil {
					mu.Unlock()
					return
				}
				if old := timers[name]; old != nil {
					if old.Stop() {
						v.timerWG.Done()
					}
				}
				v.timerWG.Add(1)
				var timer *time.Timer
				timer = time.AfterFunc(150*time.Millisecond, func() {
					defer v.timerWG.Done()
					if v.ctx.Err() != nil {
						return
					}
					rel, e := filepath.Rel(vaultPath, name)
					if e == nil {
						if e = IndexFileContext(v.ctx, root, db, filepath.ToSlash(rel)); e != nil && !errors.Is(e, os.ErrNotExist) && !errors.Is(e, context.Canceled) {
							log.Printf("index watcher: %v", e)
						}
					}
					mu.Lock()
					if timers[name] == timer {
						delete(timers, name)
					}
					mu.Unlock()
				})
				timers[name] = timer
				mu.Unlock()
			case e, ok := <-w.Errors:
				if !ok {
					return
				}
				log.Printf("watcher: %v", e)
				if errors.Is(e, fsnotify.ErrEventOverflow) {
					if rebuildErr := RebuildIndexContext(v.ctx, root, db); rebuildErr != nil && !errors.Is(rebuildErr, context.Canceled) {
						log.Printf("index overflow recovery: %v", rebuildErr)
					}
				}
			}
		}
	}()
	go func() {
		defer v.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-v.done:
				mu.Lock()
				for _, t := range timers {
					if t.Stop() {
						v.timerWG.Done()
					}
				}
				timers = map[string]*time.Timer{}
				mu.Unlock()
				return
			case <-ticker.C:
				if err := RebuildIndexContext(v.ctx, root, db); err != nil && !errors.Is(err, context.Canceled) {
					log.Printf("index reconciliation: %v", err)
				}
			}
		}
	}()
	return v, nil
}

func ReadDir(root *os.Root, name string) ([]os.DirEntry, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name()) })
	return entries, nil
}
