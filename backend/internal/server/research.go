package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"sefirot/internal/database"
	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

const (
	maxResearchPDFBytes      = 100 << 20
	maxPDFMultipartOverhead  = 4 << 20
	researchUploadTmpDirName = indexing.ReservedDir + "/tmp"
)

func researchID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid research paper id")
	}
	return id, nil
}

func (a *App) handleResearchList(w http.ResponseWriter, r *http.Request) {
	items, err := a.db.ResearchPapers(r.Context())
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (a *App) handleResearchCreate(w http.ResponseWriter, r *http.Request) {
	var p database.ResearchPaper
	if err := decodeJSON(r, &p); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	p.MetadataOrigin, p.SourceRecord = "", ""
	p.EntryType = strings.TrimSpace(p.EntryType)
	p.CiteKey = strings.TrimSpace(p.CiteKey)
	p.SourceFile = ""
	saved, err := a.db.SaveResearchPaper(r.Context(), p)
	if err != nil {
		if errors.Is(err, database.ErrDOIConflict) {
			jsonError(w, http.StatusConflict, err)
			return
		}
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.persistResearch(r.Context(), saved.ID); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(saved.ID, 10))
	writeJSON(w, saved)
}

func (a *App) handleResearchGet(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.db.ResearchPaper(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	citations, err := a.db.ResearchCitations(r.Context(), id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	annotations, err := a.db.ResearchAnnotations(r.Context(), id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"paper": p, "citations": citations, "annotations": annotations})
}

func (a *App) handleResearchGetPDF(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	paper, err := a.db.ResearchPaper(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if paper.SourceFile == "" {
		http.NotFound(w, r)
		return
	}
	rel, err := indexing.SafeRelativePath(paper.SourceFile)
	if err != nil || !strings.HasPrefix(rel, "research/"+strconv.FormatInt(id, 10)+"/") || !strings.EqualFold(path.Ext(rel), ".pdf") {
		http.NotFound(w, r)
		return
	}
	f, err := a.root.Open(rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+path.Base(rel)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, path.Base(rel), info.ModTime(), f)
}

func (a *App) handleResearchUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	var p database.ResearchPaper
	if err := decodeJSON(r, &p); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	existing, err := a.db.ResearchPaper(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	p.ID = id
	p.SourceFile = existing.SourceFile
	p.CreatedAt = existing.CreatedAt
	p.EntryType = strings.TrimSpace(p.EntryType)
	p.CiteKey = strings.TrimSpace(p.CiteKey)
	if p.EntryType == "" {
		p.EntryType = existing.EntryType
	}
	if p.CiteKey == "" {
		p.CiteKey = existing.CiteKey
	}
	saved, err := a.db.SaveResearchPaper(r.Context(), p)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if errors.Is(err, database.ErrDOIConflict) {
			jsonError(w, http.StatusConflict, err)
			return
		}
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.persistResearch(r.Context(), saved.ID); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(saved.ID, 10))
	writeJSON(w, saved)
}

func (a *App) handleResearchDelete(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	paper, err := a.db.ResearchPaper(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	recPath := researchRecordPath(id)
	trashID, err := a.trashLinkedBundle(recPath, paper.SourceFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		jsonError(w, http.StatusInternalServerError, fmt.Errorf("could not move the vault record to trash: %w", err))
		return
	}
	if err := a.db.DeleteResearchPaper(r.Context(), id); err != nil {
		if trashID != "" {
			if _, _, rbErr := a.restoreTrashBundle(trashID, ""); rbErr != nil {
				log.Printf("research delete rollback failed for %d (trash %s): %v", id, trashID, rbErr)
			}
		}
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleResearchCitations(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	items, err := a.db.ResearchCitations(r.Context(), id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (a *App) handleResearchAddCitation(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	var c database.ResearchCitation
	if err := decodeJSON(r, &c); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	c.PaperID = id
	c.Origin = "manual"
	saved, err := a.db.AddResearchCitation(r.Context(), c)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.persistResearch(r.Context(), id); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(id, 10))
	writeJSON(w, saved)
}

func (a *App) handleResearchAnnotations(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	items, err := a.db.ResearchAnnotations(r.Context(), id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"items": items})
}

func (a *App) handleResearchAddAnnotation(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	var item database.ResearchAnnotation
	if err := decodeJSON(r, &item); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	item.Origin = "manual"
	if item.Page < 0 || strings.TrimSpace(item.Note) == "" {
		jsonError(w, http.StatusBadRequest, errors.New("page must be non-negative and note is required"))
		return
	}
	item.PaperID = id
	saved, err := a.db.AddResearchAnnotation(r.Context(), item)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.persistResearch(r.Context(), id); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(id, 10))
	writeJSON(w, saved)
}

func rootRenameWithRetry(root *os.Root, from, to string) error {
	attempts := 1
	if runtime.GOOS == "windows" {
		attempts = 6
	}
	var err error
	for i := 0; i < attempts; i++ {
		if err = root.Rename(from, to); err == nil {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrInvalid) || i == attempts-1 {
			return err
		}
		time.Sleep(time.Duration(i+1) * 15 * time.Millisecond)
	}
	return err
}

func (a *App) streamPDFToTemp(src io.Reader) (string, error) {
	header := make([]byte, 5)
	n, err := io.ReadFull(src, header)
	if err != nil || n < 5 || string(header) != "%PDF-" {
		return "", errors.New("uploaded file is not a PDF")
	}
	if err := indexing.EnsureRootDirs(a.root, researchUploadTmpDirName+"/x"); err != nil {
		return "", err
	}
	rb := make([]byte, 12)
	if _, err := rand.Read(rb); err != nil {
		return "", err
	}
	tmpRel := researchUploadTmpDirName + "/" + hex.EncodeToString(rb) + ".pdf.tmp"
	f, err := a.root.OpenFile(tmpRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = a.root.Remove(tmpRel)
		}
	}()
	if _, err := f.Write(header); err != nil {
		_ = f.Close()
		return "", err
	}
	counter := &limitedCounter{r: src, n: int64(len(header)), limit: maxResearchPDFBytes}
	if _, err := io.Copy(f, counter); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	keep = true
	return tmpRel, nil
}

func (a *App) handleResearchUploadPDF(w http.ResponseWriter, r *http.Request) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	paper, err := a.db.ResearchPaper(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxResearchPDFBytes+maxPDFMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		jsonError(w, http.StatusBadRequest, fmt.Errorf("invalid PDF upload: %w", err))
		return
	}
	var tmpRel string
	found := false
	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			if tmpRel != "" {
				_ = a.root.Remove(tmpRel)
			}
			jsonError(w, http.StatusBadRequest, fmt.Errorf("invalid PDF upload or file exceeds 100 MiB: %w", perr))
			return
		}
		if part.FormName() != "pdf" {
			_ = part.Close()
			continue
		}
		found = true
		tmpRel, err = a.streamPDFToTemp(part)
		_ = part.Close()
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errArchiveLimit) {
				status = http.StatusRequestEntityTooLarge
			}
			jsonError(w, status, err)
			return
		}
		break
	}
	if !found {
		jsonError(w, http.StatusBadRequest, errors.New("select a PDF file using the pdf field"))
		return
	}
	name := fmt.Sprintf("research/%d/%d-source.pdf", id, time.Now().UTC().UnixNano())
	if err := indexing.EnsureRootDirs(a.root, name); err != nil {
		_ = a.root.Remove(tmpRel)
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if err := rootRenameWithRetry(a.root, tmpRel, name); err != nil {
		_ = a.root.Remove(tmpRel)
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if parent, perr := a.root.Open(path.Dir(name)); perr == nil {
		_ = parent.Sync()
		_ = parent.Close()
	}

	oldSource := paper.SourceFile
	paper.SourceFile = path.Clean(name)
	saved, err := a.db.SaveResearchPaper(r.Context(), paper)
	if err != nil {
		_ = a.root.Remove(name)
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if oldSource != "" && oldSource != name {
		if _, err := vaultfs.Trash(a.root, oldSource); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("replaced pdf trash %s: %v", oldSource, err)
		}
	}
	if err := a.persistResearch(r.Context(), id); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(id, 10))
	writeJSON(w, saved)
}

func (a *App) handleResearchDeleteCitation(w http.ResponseWriter, r *http.Request) {
	a.deleteResearchChild(w, r, "cid", a.db.DeleteResearchCitation)
}

func (a *App) handleResearchDeleteAnnotation(w http.ResponseWriter, r *http.Request) {
	a.deleteResearchChild(w, r, "aid", a.db.DeleteResearchAnnotation)
}

func (a *App) deleteResearchChild(w http.ResponseWriter, r *http.Request, param string, del func(context.Context, int64, int64) error) {
	id, err := researchID(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	childID, err := strconv.ParseInt(r.PathValue(param), 10, 64)
	if err != nil || childID < 1 {
		jsonError(w, http.StatusBadRequest, errors.New("invalid id"))
		return
	}
	if err := del(r.Context(), id, childID); errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.persistResearch(r.Context(), id); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	a.emitEvent("research-updated", strconv.FormatInt(id, 10))
	w.WriteHeader(http.StatusNoContent)
}
