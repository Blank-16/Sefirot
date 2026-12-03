package server

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"sefirot/internal/bibliography"
	"sefirot/internal/database"
)

const (
	maxReferenceImportBytes = 5 << 20
	maxSourceRecordBytes    = 256 << 10
)

type duplicateReference struct {
	Title      string `json:"title"`
	DOI        string `json:"doi"`
	ExistingID int64  `json:"existingId"`
}

type referenceImportReport struct {
	Format     string                   `json:"format"`
	Imported   []database.ResearchPaper `json:"imported"`
	Duplicates []duplicateReference     `json:"duplicates"`
	Errors     []string                 `json:"errors"`
}

func paperFromReference(ref bibliography.Reference, origin string) database.ResearchPaper {
	raw := ref.Raw
	if len(raw) > maxSourceRecordBytes {
		raw = ""
	}
	return database.ResearchPaper{
		Title: ref.Title, Authors: ref.Authors, Abstract: ref.Abstract, DOI: ref.DOI, Publication: ref.Publication,
		PublishedAt: ref.Year, URL: ref.URL, Keywords: ref.Keywords,
		MetadataOrigin: origin, EntryType: ref.EntryType, CiteKey: ref.Key, SourceRecord: raw,
	}
}

func detectReferenceFormat(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "TY  -") {
			return "ris"
		}
		if strings.HasPrefix(trimmed, "@") {
			return "bibtex"
		}
		break
	}
	if strings.Contains(text, "\nTY  -") || strings.HasPrefix(text, "TY  -") {
		return "ris"
	}
	return "bibtex"
}

func (a *App) importReferences(w http.ResponseWriter, r *http.Request, entries []bibliography.Entry, format string, warnings []error) {
	report := referenceImportReport{Format: format, Imported: []database.ResearchPaper{}, Duplicates: []duplicateReference{}, Errors: []string{}}
	for _, e := range warnings {
		report.Errors = append(report.Errors, e.Error())
	}
	if len(entries) == 0 && len(warnings) == 0 {
		jsonError(w, http.StatusBadRequest, errors.New("no references found in the file"))
		return
	}
	for _, entry := range entries {
		ref := bibliography.FromEntry(entry)
		label := firstNonEmptyString(entry.Key, ref.Title)
		if strings.TrimSpace(ref.Title) == "" {
			report.Errors = append(report.Errors, label+": entry has no title and was skipped")
			continue
		}
		if existing, found, err := a.db.FindPaperByDOI(r.Context(), ref.DOI); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		} else if found {
			report.Duplicates = append(report.Duplicates, duplicateReference{Title: ref.Title, DOI: ref.DOI, ExistingID: existing.ID})
			continue
		}
		saved, err := a.db.SaveResearchPaper(r.Context(), paperFromReference(ref, format))
		if err != nil {
			if errors.Is(err, database.ErrDOIConflict) {
				existing, _, _ := a.db.FindPaperByDOI(r.Context(), ref.DOI)
				report.Duplicates = append(report.Duplicates, duplicateReference{Title: ref.Title, DOI: ref.DOI, ExistingID: existing.ID})
				continue
			}
			report.Errors = append(report.Errors, label+": "+err.Error())
			continue
		}
		if err := a.persistResearch(r.Context(), saved.ID); err != nil {
			jsonError(w, http.StatusInternalServerError, err)
			return
		}
		report.Imported = append(report.Imported, saved)
	}
	if len(report.Imported) > 0 {
		a.emitEvent("research-updated", "")
	}
	writeJSON(w, report)
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (a *App) handleResearchImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxReferenceImportBytes+1))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	if len(body) > maxReferenceImportBytes {
		jsonError(w, http.StatusRequestEntityTooLarge, errors.New("reference file exceeds 5 MiB"))
		return
	}
	text := strings.TrimPrefix(string(body), "\ufeff")
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = detectReferenceFormat(text)
	}
	switch format {
	case "bibtex":
		entries, errs := bibliography.ParseBibTeX(text)
		a.importReferences(w, r, entries, "bibtex", errs)
	case "ris":
		entries, errs := bibliography.ParseRIS(text)
		a.importReferences(w, r, entries, "ris", errs)
	default:
		jsonError(w, http.StatusBadRequest, errors.New("format must be bibtex or ris"))
	}
}

func paperToReference(p database.ResearchPaper) bibliography.Reference {
	base := strings.TrimSuffix(p.MetadataOrigin, "-edited")
	return bibliography.Reference{
		Key: p.CiteKey, EntryType: p.EntryType, Title: p.Title, Authors: p.Authors, Publication: p.Publication,
		Year: p.PublishedAt, DOI: p.DOI, URL: p.URL, Abstract: p.Abstract, Keywords: p.Keywords,
		Raw: p.SourceRecord, Format: base, Edited: strings.HasSuffix(p.MetadataOrigin, "-edited"),
	}
}

func (a *App) selectedReferences(r *http.Request) ([]bibliography.Reference, error) {
	idsParam := strings.TrimSpace(r.URL.Query().Get("ids"))
	if idsParam != "" {
		seen := map[int64]bool{}
		ids := []int64{}
		for _, part := range strings.Split(idsParam, ",") {
			if part = strings.TrimSpace(part); part != "" {
				id, err := strconv.ParseInt(part, 10, 64)
				if err != nil || id < 1 {
					return nil, fmt.Errorf("invalid id %q", part)
				}
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		refs := make([]bibliography.Reference, 0, len(ids))
		for _, id := range ids {
			p, err := a.db.ResearchPaper(r.Context(), id)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			refs = append(refs, paperToReference(p))
		}
		return refs, nil
	}
	papers, err := a.db.ResearchPapers(r.Context())
	if err != nil {
		return nil, err
	}
	refs := make([]bibliography.Reference, 0, len(papers))
	for i := len(papers) - 1; i >= 0; i-- {
		refs = append(refs, paperToReference(papers[i]))
	}
	return refs, nil
}

func (a *App) handleResearchExport(w http.ResponseWriter, r *http.Request) {
	refs, err := a.selectedReferences(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	var body, name string
	switch strings.ToLower(r.URL.Query().Get("format")) {
	case "", "bibtex":
		body, name = bibliography.FormatBibTeX(refs), "sefirot-references.bib"
	case "ris":
		body, name = bibliography.FormatRIS(refs), "sefirot-references.ris"
	default:
		jsonError(w, http.StatusBadRequest, errors.New("format must be bibtex or ris"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = io.WriteString(w, body)
}

func (a *App) handleResearchBibliography(w http.ResponseWriter, r *http.Request) {
	refs, err := a.selectedReferences(r)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	style := strings.ToLower(r.URL.Query().Get("style"))
	if style == "" {
		style = "apa"
	}
	out, err := bibliography.FormatBibliography(refs, style)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, out)
}

func (a *App) handleResearchLookupDOI(w http.ResponseWriter, r *http.Request) {
	s, err := a.settings.load()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if !s.DOILookup {
		jsonError(w, http.StatusForbidden, errors.New("DOI lookup is turned off. Enable it in the research settings; it sends the DOI to api.crossref.org."))
		return
	}
	var req struct {
		DOI string `json:"doi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	doi := bibliography.NormalizeDOI(req.DOI)
	if !bibliography.ValidDOI(doi) {
		jsonError(w, http.StatusBadRequest, errors.New("not a valid DOI"))
		return
	}
	if existing, found, err := a.db.FindPaperByDOI(r.Context(), doi); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	} else if found {
		writeJSON(w, map[string]any{"duplicate": true, "paper": existing})
		return
	}
	entry, err := a.crossref.Lookup(r.Context(), doi)
	if err != nil {
		jsonError(w, http.StatusBadGateway, err)
		return
	}
	saved, err := a.db.SaveResearchPaper(r.Context(), paperFromReference(bibliography.FromEntry(entry), "crossref"))
	if err != nil {
		if errors.Is(err, database.ErrDOIConflict) {
			existing, found, ferr := a.db.FindPaperByDOI(r.Context(), doi)
			if ferr == nil && found {
				writeJSON(w, map[string]any{"duplicate": true, "paper": existing})
				return
			}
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
	writeJSON(w, map[string]any{"duplicate": false, "paper": saved})
}
