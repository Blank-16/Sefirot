package server

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"

	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

type restoreRequest struct {
	Path       string `json:"path"`
	RevisionID int64  `json:"revisionId"`
}

func (a *App) handleRevisions(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("revision history is available for HTML notes only"))
		return
	}
	items, err := a.db.Revisions(r.Context(), rel)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, items)
}

func (a *App) handleRevisionContent(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("revision history is available for HTML notes only"))
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("id")), 10, 64)
	if err != nil || id <= 0 {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("id must be positive"))
		return
	}
	content, err := a.db.RevisionContent(r.Context(), id, rel)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			jsonError(w, http.StatusNotFound, err)
			return
		}
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	sum := sha256.Sum256([]byte(content))
	writeJSON(w, map[string]any{
		"id":          id,
		"path":        rel,
		"content":     content,
		"contentHash": hex.EncodeToString(sum[:]),
	})
}

func (a *App) handleRestoreRevision(w http.ResponseWriter, r *http.Request) {
	var req restoreRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	rel, err := indexing.SafeRelativePath(req.Path)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if !strings.EqualFold(path.Ext(rel), ".html") {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("only HTML notes can be restored"))
		return
	}
	if req.RevisionID <= 0 {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("revisionId must be positive"))
		return
	}

	unlock := a.locks.LockPaths(rel)
	defer unlock()

	content, err := a.db.RevisionContent(r.Context(), req.RevisionID, rel)
	if err != nil {
		jsonError(w, http.StatusNotFound, err)
		return
	}
	if err = a.db.SnapshotRevision(r.Context(), rel); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	raw := []byte(content)
	if err = vaultfs.WriteAtomic(a.root, rel, raw); err != nil {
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
	payload, err := a.notePayloadFromRaw(r.Context(), rel, raw)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, payload)
}
