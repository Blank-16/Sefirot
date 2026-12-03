package server

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"sefirot/internal/indexing"
)

func (a *App) handleGraph(w http.ResponseWriter, r *http.Request) {
	nodes, edges, err := a.db.Graph(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"nodes": nodes, "edges": edges})
}

func (a *App) handleAIContext(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.URL.Query().Get("path"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	result, err := a.db.AIContext(r.Context(), rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(strings.ToLower(err.Error()), "no rows") {
			http.NotFound(w, r)
		} else {
			jsonError(w, http.StatusInternalServerError, err)
		}
		return
	}
	writeJSON(w, result)
}
