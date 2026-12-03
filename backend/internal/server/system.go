package server

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

func (a *App) handleAgentRuns(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 20
	}
	runs, err := a.db.AgentRuns(r.Context(), limit)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, runs)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	var notes, links int
	if err := a.db.Reader.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notes`).Scan(&notes); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.db.Reader.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM links`).Scan(&links); err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	resp := map[string]any{
		"status":   "ok",
		"notes":    notes,
		"links":    links,
		"database": "sqlite-fts5",
		"index":    "filesystem-reconciled",
	}
	if a.version != "" {
		resp["version"] = a.version
	}
	if a.hasValidToken(r) {
		resp["vaultPath"] = a.vaultDir
		if r.URL.Query().Get("deep") == "1" {
			if err := a.db.QuickCheck(r.Context()); err != nil {
				resp["dbCheck"] = err.Error()
			} else {
				resp["dbCheck"] = "ok"
			}
		}
		if a.embeddings != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
			resp["ollama"] = a.embeddings.Status(ctx)
			cancel()
		}
	}
	writeJSON(w, resp)
}

func (a *App) handleShutdown(w http.ResponseWriter, r *http.Request) {
	a.shutdownOnce.Do(func() { close(a.shutdown) })
	writeJSON(w, map[string]bool{"shuttingDown": true})
}
