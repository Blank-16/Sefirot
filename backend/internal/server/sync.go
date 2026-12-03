package server

import (
	"errors"
	"net/http"

	vaultsync "sefirot/internal/sync"
)

func (a *App) handleObsidianStatus(w http.ResponseWriter, r *http.Request) {
	st, err := a.syncSvc.Status()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, st)
}

func (a *App) handleObsidianConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ObsidianVaultPath string `json:"obsidianVaultPath"`
		SyncAssets        bool   `json:"syncAssets"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	st, err := a.syncSvc.Configure(req.ObsidianVaultPath, req.SyncAssets)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vaultsync.ErrBadInput) {
			status = http.StatusBadRequest
		}
		jsonError(w, status, err)
		return
	}
	writeJSON(w, map[string]any{
		"obsidianVaultPath": st.ObsidianVaultPath,
		"syncAssets":        st.SyncAssets,
		"lastSyncAt":        st.LastSyncAt,
		"trackedFiles":      len(st.Files),
	})
}

func (a *App) handleObsidianSync(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode   string `json:"mode"`
		DryRun bool   `json:"dryRun"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	report, err := a.syncSvc.SyncContext(r.Context(), req.Mode, req.DryRun)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vaultsync.ErrBadInput) {
			status = http.StatusBadRequest
		}
		jsonError(w, status, err)
		return
	}
	writeJSON(w, report)
}

func (a *App) handleObsidianGit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target  string `json:"target"`
		Action  string `json:"action"`
		Message string `json:"message"`
	}
	if err := decodeJSON(r, &req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	res, err := a.syncSvc.Git(r.Context(), req.Target, req.Action, req.Message)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, vaultsync.ErrBadInput):
			status = http.StatusBadRequest
		case errors.Is(err, vaultsync.ErrConflict):
			status = http.StatusConflict
		}
		jsonError(w, status, err)
		return
	}
	if !res.OK {
		writeJSONStatus(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, res)
}
