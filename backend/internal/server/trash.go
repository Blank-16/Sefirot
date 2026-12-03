package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"time"

	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

const trashBaseDir = indexing.ReservedDir + "/trash"

type linkedTrashEntry struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	DeletedAt      string `json:"deletedAt"`
	Size           int64  `json:"size"`
	AttachmentPath string `json:"attachmentPath,omitempty"`
	AttachmentSize int64  `json:"attachmentSize,omitempty"`
}

func validTrashID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (a *App) trashLinkedBundle(mainRel, attachmentRel string) (string, error) {
	mainInfo, err := a.root.Lstat(mainRel)
	if err != nil {
		return "", err
	}
	if !mainInfo.Mode().IsRegular() {
		return "", fmt.Errorf("only regular files can be trashed")
	}
	if attachmentRel == "" {
		entry, err := vaultfs.Trash(a.root, mainRel)
		return entry.ID, err
	}
	var attInfo os.FileInfo
	hasAtt := false
	if info, aerr := a.root.Lstat(attachmentRel); aerr == nil && info.Mode().IsRegular() {
		attInfo = info
		hasAtt = true
	}
	if !hasAtt {
		entry, err := vaultfs.Trash(a.root, mainRel)
		return entry.ID, err
	}

	rb := make([]byte, 12)
	if _, err := rand.Read(rb); err != nil {
		return "", err
	}
	id := hex.EncodeToString(rb)
	dir := trashBaseDir + "/" + id
	entry := linkedTrashEntry{
		ID:             id,
		Path:           mainRel,
		DeletedAt:      time.Now().UTC().Format(time.RFC3339),
		Size:           mainInfo.Size(),
		AttachmentPath: attachmentRel,
		AttachmentSize: attInfo.Size(),
	}
	meta, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	if err := vaultfs.WriteAtomic(a.root, dir+"/entry.json", meta); err != nil {
		return "", err
	}
	if err := rootRenameWithRetry(a.root, mainRel, dir+"/content"); err != nil {
		_ = a.root.Remove(dir + "/entry.json")
		_ = a.root.Remove(dir)
		return "", err
	}
	if err := rootRenameWithRetry(a.root, attachmentRel, dir+"/attachment"); err != nil {
		_ = rootRenameWithRetry(a.root, dir+"/content", mainRel)
		_ = a.root.Remove(dir + "/entry.json")
		_ = a.root.Remove(dir)
		return "", err
	}
	return id, nil
}

func (a *App) readLinkedTrashEntry(id string) (linkedTrashEntry, error) {
	var entry linkedTrashEntry
	if !validTrashID(id) {
		return entry, errors.New("invalid trash id")
	}
	raw, err := indexing.ReadRootFile(a.root, trashBaseDir+"/"+id+"/entry.json")
	if err != nil {
		return entry, err
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return entry, err
	}
	if entry.ID != id {
		return entry, errors.New("corrupt trash entry")
	}
	if _, err := indexing.SafeRelativePath(entry.Path); err != nil {
		return entry, err
	}
	if entry.AttachmentPath != "" {
		if _, err := indexing.SafeRelativePath(entry.AttachmentPath); err != nil {
			return entry, err
		}
	}
	return entry, nil
}

func (a *App) restoreTrashBundle(id, target string) (dest string, attDest string, err error) {
	entry, err := a.readLinkedTrashEntry(id)
	if err != nil {
		return "", "", err
	}
	if entry.AttachmentPath == "" {
		dest, err = vaultfs.RestoreTrash(a.root, id, target)
		return dest, "", err
	}
	dest = entry.Path
	if target != "" {
		if dest, err = indexing.SafeRelativePath(target); err != nil {
			return "", "", err
		}
	}
	dir := trashBaseDir + "/" + id
	if err := vaultfs.Move(a.root, dir+"/content", dest); err != nil {
		return "", "", err
	}
	attDest = entry.AttachmentPath
	if err := vaultfs.Move(a.root, dir+"/attachment", attDest); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = vaultfs.Move(a.root, dest, dir+"/content")
		return "", "", err
	}
	_ = a.root.Remove(dir + "/entry.json")
	_ = a.root.Remove(dir)
	return dest, attDest, nil
}

func (a *App) handleTrashList(w http.ResponseWriter, r *http.Request) {
	items, err := vaultfs.ListTrash(a.root)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"items": items, "retentionDays": int(vaultfs.TrashRetention.Hours() / 24)})
}

func (a *App) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Path string `json:"path,omitempty"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	entry, err := a.readLinkedTrashEntry(req.ID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			jsonError(w, http.StatusBadRequest, err)
		}
		return
	}
	lockTargets := []string{entry.Path}
	if req.Path != "" {
		lockTargets = append(lockTargets, req.Path)
	}
	if entry.AttachmentPath != "" {
		lockTargets = append(lockTargets, entry.AttachmentPath)
	}
	unlock := a.locks.LockPaths(lockTargets...)
	defer unlock()

	dest, _, err := a.restoreTrashBundle(req.ID, req.Path)
	switch {
	case errors.Is(err, vaultfs.ErrExists):
		jsonError(w, http.StatusConflict, err)
		return
	case errors.Is(err, os.ErrNotExist):
		http.NotFound(w, r)
		return
	case err != nil:
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	isResearch := path.Base(dest) == researchRecordName && path.Dir(path.Dir(dest)) == "research"
	if isResearch {
		if _, err := a.RebuildResearch(r.Context()); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		a.emitEvent("research-updated", path.Base(path.Dir(dest)))
	}
	if err := indexing.IndexFileContext(r.Context(), a.root, a.db, dest); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.tree.invalidate()
	if a.embeddings != nil {
		a.embeddings.Notify()
	}
	if !isResearch {
		a.emitEvent("note-updated", dest)
		a.emitEvent("tree-changed", dest)
	}
	writeJSON(w, map[string]string{"path": dest})
}

func (a *App) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !validTrashID(id) {
		jsonError(w, http.StatusBadRequest, errors.New("invalid trash id"))
		return
	}
	_ = a.root.Remove(trashBaseDir + "/" + id + "/attachment")
	if err := vaultfs.PurgeTrash(a.root, id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
