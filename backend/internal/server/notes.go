package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strings"

	"sefirot/internal/database"
	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

type noteRequest struct {
	Path         string `json:"path"`
	Content      string `json:"content"`
	IsMarkdown   bool   `json:"isMarkdown"`
	CreateOnly   bool   `json:"createOnly,omitempty"`
	ExpectedHash string `json:"expectedHash,omitempty"`
	Force        bool   `json:"force,omitempty"`
}

type renameRequest struct {
	OldPath string `json:"oldPath"`
	NewPath string `json:"newPath"`
}

type NoteResponse struct {
	Path          string                     `json:"path"`
	Title         string                     `json:"title"`
	Content       string                     `json:"content"`
	RenderedHTML  string                     `json:"renderedHtml"`
	IsMarkdown    bool                       `json:"isMarkdown"`
	Backlinks     []database.Backlink        `json:"backlinks"`
	Summary       string                     `json:"summary"`
	SummaryShort  string                     `json:"summaryShort"`
	SummaryDetail string                     `json:"summaryDetail"`
	Headings      []database.DocumentHeading `json:"headings"`
	Description   string                     `json:"description"`
	DocType       string                     `json:"type"`
	Tags          []string                   `json:"tags"`
	ContentHash   string                     `json:"contentHash"`
	UpdatedAt     string                     `json:"updatedAt"`
}

type TreeNode struct {
	Name     string     `json:"name"`
	Path     string     `json:"path"`
	Type     string     `json:"type"`
	Title    string     `json:"title,omitempty"`
	Children []TreeNode `json:"children,omitempty"`
}

func (a *App) handleTree(w http.ResponseWriter, r *http.Request) {
	if cached, ok := a.tree.get(); ok {
		writeJSON(w, cached)
		return
	}
	titles, err := a.db.Titles(r.Context())
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	rootNode := TreeNode{Name: "Vault", Path: "", Type: "folder", Children: []TreeNode{}}
	var add func(*TreeNode, string) error
	add = func(parent *TreeNode, rel string) error {
		entries, err := indexing.ReadDir(a.root, rel)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			childRel := e.Name()
			if rel != "." && rel != "" {
				childRel = path.Join(rel, e.Name())
			}
			if indexing.IsReserved(childRel) {
				continue
			}
			if e.IsDir() {
				node := TreeNode{Name: e.Name(), Path: childRel, Type: "folder", Children: []TreeNode{}}
				if err := add(&node, childRel); err != nil {
					return err
				}
				parent.Children = append(parent.Children, node)
			} else if strings.EqualFold(path.Ext(e.Name()), ".html") {
				title := titles[childRel]
				if title == "" {
					title = strings.TrimSuffix(e.Name(), path.Ext(e.Name()))
				}
				parent.Children = append(parent.Children, TreeNode{Name: e.Name(), Path: childRel, Type: "note", Title: title})
			}
		}
		return nil
	}
	if err := add(&rootNode, "."); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.tree.set(rootNode)
	writeJSON(w, rootNode)
}

func (a *App) handleGetNote(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("notes must use .html extension"))
		return
	}
	raw, info, err := indexing.ReadRootFileWithInfo(a.root, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			jsonError(w, http.StatusInternalServerError, err)
		}
		return
	}
	sum := sha256.Sum256(raw)
	contentHash := hex.EncodeToString(sum[:])
	if same, hashErr := a.db.HasHash(r.Context(), rel, contentHash); hashErr != nil {
		jsonError(w, http.StatusInternalServerError, hashErr)
		return
	} else if !same {
		if err := a.indexRawNote(r.Context(), rel, raw, info, contentHash); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
	}
	payload, err := a.notePayloadFromRaw(r.Context(), rel, raw)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, payload)
}

func (a *App) indexRawNote(ctx context.Context, rel string, raw []byte, info os.FileInfo, contentHash string) error {
	clean := indexing.StripSourceComment(raw)
	title, plain, links, relationships, metadata, err := indexing.ExtractHTMLDetails(clean)
	if err != nil {
		return err
	}
	if title == "" || title == "Untitled" {
		title = strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	}
	if source, isMarkdown := indexing.ExtractMarkdownSource(raw); isMarkdown {
		front, _ := indexing.ParseFrontMatter(source)
		if v, ok := front["aliases"]; ok {
			metadata.Aliases = append(metadata.Aliases, v...)
		}
		if v, ok := front["tags"]; ok {
			metadata.Tags = append(metadata.Tags, v...)
		}
		if metadata.DocType == "" {
			if v, ok := front["type"]; ok && len(v) > 0 {
				metadata.DocType = v[0]
			}
		}
		if metadata.Description == "" {
			if v, ok := front["description"]; ok && len(v) > 0 {
				metadata.Description = v[0]
			}
		}
		if v, ok := front["title"]; ok && len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			title = strings.TrimSpace(v[0])
		}
	}
	metadata.Tags = normalizeUniqueStrings(metadata.Tags, true)
	metadata.Aliases = normalizeUniqueStrings(metadata.Aliases, false)
	metadata.DocType = strings.TrimSpace(metadata.DocType)
	if metadata.DocType == "" {
		metadata.DocType = "note"
	}
	summary := metadata.Summary
	if summary == "" {
		summary = database.SummarizeDocument(plain)
	}
	var updatedAt string
	var fileSize, mtimeNs int64
	if info != nil {
		updatedAt = info.ModTime().UTC().Format(indexing.TimestampFormat)
		fileSize = info.Size()
		mtimeNs = info.ModTime().UnixNano()
	}
	return a.db.Upsert(ctx, database.IndexedNote{
		Path:          rel,
		Title:         title,
		PlainText:     plain,
		Summary:       summary,
		SummaryShort:  database.SummarizeWords(summary, 18),
		SummaryDetail: database.SummarizeWords(plain, 120),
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
	})
}

func normalizeUniqueStrings(items []string, lowercase bool) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if lowercase {
			v = strings.ToLower(v)
		}
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

func (a *App) notePayloadFromRaw(ctx context.Context, rel string, raw []byte) (NoteResponse, error) {
	content, isMD := indexing.ExtractMarkdownSource(raw)
	stripped := indexing.StripSourceComment(raw)
	rendered := string(stripped)
	title, _, _, err := indexing.ExtractHTML(stripped)
	if err != nil {
		return NoteResponse{}, err
	}
	backlinks, err := a.db.Backlinks(ctx, rel)
	if err != nil {
		return NoteResponse{}, err
	}
	details, err := a.db.Details(ctx, rel)
	if err != nil {
		return NoteResponse{}, err
	}
	return NoteResponse{
		Path:          rel,
		Title:         title,
		Content:       content,
		RenderedHTML:  rendered,
		IsMarkdown:    isMD,
		Backlinks:     backlinks,
		Summary:       details.Summary,
		SummaryShort:  details.SummaryShort,
		SummaryDetail: details.SummaryDetail,
		Headings:      details.Headings,
		Description:   details.Description,
		DocType:       details.DocType,
		Tags:          details.Tags,
		ContentHash:   details.ContentHash,
		UpdatedAt:     details.UpdatedAt,
	}, nil
}

func (a *App) handleSaveNote(w http.ResponseWriter, r *http.Request) {
	var req noteRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	a.saveNote(w, r, req)
}

const maxMarkdownBodyBytes = 4 << 20

func (a *App) handleSaveMarkdown(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMarkdownBodyBytes))
	if err != nil {
		jsonError(w, http.StatusRequestEntityTooLarge, errors.New("note exceeds 4 MiB"))
		return
	}
	query := r.URL.Query()
	notePath := strings.TrimSpace(query.Get("path"))
	switch ext := strings.ToLower(path.Ext(notePath)); ext {
	case ".html":
	case ".md", ".markdown", "":
		notePath = strings.TrimSuffix(notePath, path.Ext(notePath)) + ".html"
	default:
		jsonError(w, http.StatusBadRequest, fmt.Errorf("note path must end in .html or .md, not %s", ext))
		return
	}
	truthy := func(v string) bool { return v == "1" || strings.EqualFold(v, "true") }
	a.saveNote(w, r, noteRequest{
		Path:         notePath,
		Content:      string(body),
		IsMarkdown:   true,
		CreateOnly:   truthy(query.Get("createOnly")),
		ExpectedHash: query.Get("expectedHash"),
		Force:        truthy(query.Get("force")),
	})
}

func (a *App) saveNote(w http.ResponseWriter, r *http.Request, req noteRequest) {
	rel, err := indexing.SafeRelativePath(req.Path)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("note path must end in .html"))
		return
	}
	var output string
	if req.IsMarkdown {
		output, _, err = indexing.RenderMarkdown(req.Content)
	} else {
		output = req.Content
		if strings.TrimSpace(output) == "" {
			output = "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>Untitled</title></head><body></body></html>"
		}
	}
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}

	unlock := a.locks.LockPaths(rel)
	defer unlock()

	existed := false
	if _, statErr := a.root.Lstat(rel); statErr == nil {
		existed = true
	}

	if req.ExpectedHash != "" && !req.Force && !req.CreateOnly {
		current, readErr := indexing.ReadRootFile(a.root, rel)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				jsonError(w, http.StatusConflict, fmt.Errorf("note was removed outside SEFIROT"))
				return
			}
			jsonError(w, http.StatusInternalServerError, readErr)
			return
		}
		currentHash := sha256.Sum256(current)
		if hex.EncodeToString(currentHash[:]) != req.ExpectedHash {
			jsonError(w, http.StatusConflict, fmt.Errorf("note changed outside SEFIROT; reload it or explicitly overwrite the external changes"))
			return
		}
	}
	if req.Force && req.ExpectedHash != "" {
		if _, readErr := indexing.ReadRootFile(a.root, rel); readErr == nil {
			if indexErr := indexing.IndexFileContext(r.Context(), a.root, a.db, rel); indexErr != nil {
				jsonError(w, http.StatusInternalServerError, indexErr)
				return
			}
		} else if !errors.Is(readErr, os.ErrNotExist) {
			jsonError(w, http.StatusInternalServerError, readErr)
			return
		}
	}
	if err = indexing.EnsureRootDirs(a.root, rel); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	rawOut := []byte(output)
	if req.CreateOnly {
		created, createErr := vaultfs.WriteExclusive(a.root, rel, rawOut)
		if createErr != nil {
			jsonError(w, http.StatusInternalServerError, createErr)
			return
		}
		if !created {
			jsonError(w, http.StatusConflict, fmt.Errorf("a note already exists at %s", rel))
			return
		}
	} else if err = vaultfs.WriteAtomic(a.root, rel, rawOut); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if err = indexing.IndexFileContext(r.Context(), a.root, a.db, rel); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.tree.invalidate()
	if a.embeddings != nil {
		a.embeddings.Notify()
	}
	a.emitEvent("note-updated", rel)
	if !existed {
		a.emitEvent("tree-changed", rel)
	}
	payload, err := a.notePayloadFromRaw(r.Context(), rel, rawOut)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, payload)
}

func (a *App) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	rel, err := indexing.SafeRelativePath(req.Path)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	unlock := a.locks.LockPaths(rel)
	defer unlock()
	current := ""
	for _, part := range strings.Split(rel, "/") {
		current = path.Join(current, part)
		if err := a.root.Mkdir(current, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			jsonError(w, http.StatusBadRequest, err)
			return
		}
	}
	a.tree.invalidate()
	a.emitEvent("tree-changed", rel)
	writeJSON(w, map[string]string{"path": rel})
}

func (a *App) handleRename(w http.ResponseWriter, r *http.Request) {
	var req renameRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	oldPath, err := indexing.SafeRelativePath(req.OldPath)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	newPath, err := indexing.SafeRelativePath(req.NewPath)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(oldPath), ".html") || !strings.EqualFold(path.Ext(newPath), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("both paths must end in .html"))
		return
	}
	if oldPath == newPath {
		writeJSON(w, map[string]string{"path": newPath})
		return
	}

	unlock := a.locks.LockPaths(oldPath, newPath)
	defer unlock()

	if _, err := a.root.Lstat(oldPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			jsonError(w, http.StatusBadRequest, err)
		}
		return
	}
	if _, err := a.root.Lstat(newPath); err == nil {
		jsonError(w, http.StatusConflict, fmt.Errorf("destination already exists: %s", newPath))
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		jsonError(w, http.StatusBadRequest, err)
		return
	}

	if err = vaultfs.Move(a.root, oldPath, newPath); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, vaultfs.ErrExists) {
			status = http.StatusConflict
		}
		jsonError(w, status, err)
		return
	}
	if err = a.db.Rename(r.Context(), oldPath, newPath); err != nil {
		if rbErr := vaultfs.Move(a.root, newPath, oldPath); rbErr != nil {
			log.Printf("rename rollback %s -> %s failed: %v; triggering rebuild", newPath, oldPath, rbErr)
			go func() {
				if rebErr := indexing.RebuildIndexContext(context.Background(), a.root, a.db); rebErr != nil {
					log.Printf("post-rename rebuild failed: %v", rebErr)
				}
			}()
		}
		if errors.Is(err, sql.ErrNoRows) {
			jsonError(w, http.StatusNotFound, err)
			return
		}
		jsonError(w, http.StatusConflict, err)
		return
	}
	if err = indexing.IndexFileContext(r.Context(), a.root, a.db, newPath); err != nil {
		jsonError(w, http.StatusInternalServerError, fmt.Errorf("file renamed but index update failed: %w", err))
		return
	}
	a.tree.invalidate()
	if a.embeddings != nil {
		a.embeddings.Notify()
	}
	a.emitEvent("note-deleted", oldPath)
	a.emitEvent("note-updated", newPath)
	a.emitEvent("tree-changed", newPath)
	writeJSON(w, map[string]string{"path": newPath})
}

func (a *App) handleDeleteNote(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("only .html notes can be deleted"))
		return
	}
	unlock := a.locks.LockPaths(rel)
	defer unlock()

	entry, err := vaultfs.Trash(a.root, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			jsonError(w, http.StatusBadRequest, err)
		}
		return
	}
	if err = a.db.Delete(r.Context(), rel); err != nil {
		if _, rbErr := vaultfs.RestoreTrash(a.root, entry.ID, rel); rbErr != nil {
			log.Printf("delete rollback failed for %s (trash %s): %v", rel, entry.ID, rbErr)
		}
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.tree.invalidate()
	if a.embeddings != nil {
		a.embeddings.Notify()
	}
	a.emitEvent("note-deleted", rel)
	a.emitEvent("tree-changed", rel)
	writeJSON(w, map[string]any{"ok": true, "trashId": entry.ID})
}
