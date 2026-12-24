package server

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"sefirot/internal/bibliography"
	"sefirot/internal/database"
	"sefirot/internal/semantic"
	vaultsync "sefirot/internal/sync"
)

type Config struct {
	Root            *os.Root
	VaultDir        string
	DBPath          string
	DB              *database.Database
	WebFS           fs.FS
	AgentGuide      string
	UserPreferences string
	WelcomeHTML     string
	Bind            string
	Port            int
	BaseURL         string
	Token           string
	AllowedHosts    []string
	DevCORS         bool
	Version         string
}

type treeCache struct {
	mu    sync.RWMutex
	node  *TreeNode
	valid bool
	at    time.Time
}

const treeCacheTTL = 5 * time.Second

func (tc *treeCache) get() (TreeNode, bool) {
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	if !tc.valid || tc.node == nil || time.Since(tc.at) > treeCacheTTL {
		return TreeNode{}, false
	}
	return *tc.node, true
}

func (tc *treeCache) set(n TreeNode) {
	copied := n
	tc.mu.Lock()
	tc.node = &copied
	tc.valid = true
	tc.at = time.Now()
	tc.mu.Unlock()
}

func (tc *treeCache) invalidate() {
	tc.mu.Lock()
	tc.valid = false
	tc.node = nil
	tc.mu.Unlock()
}

type profileCacheEntry struct {
	profiles []map[string]any
	expires  time.Time
}

type App struct {
	root            *os.Root
	vaultDir        string
	dbPath          string
	bind            string
	port            int
	baseURL         string
	version         string
	token           string
	isLoopback      bool
	allowedHosts    []string
	strictLoopback  bool
	devCORS         bool
	webFS           fs.FS
	agentGuide      string
	userPreferences string
	welcomeHTML     string

	db           *database.Database
	embeddings   *semantic.EmbeddingService
	settings     *settingsStore
	locks        *PathLocks
	events       *eventHub
	tickets      *ticketStore
	syncSvc      *vaultsync.Service
	tree         treeCache
	crossref     bibliography.Crossref
	shutdown     chan struct{}
	shutdownOnce sync.Once

	terminalMu        sync.Mutex
	terminals         map[string]*terminalSession
	terminalStarting  int
	profileCacheMu    sync.Mutex
	profileCacheValue profileCacheEntry
}

func New(cfg Config) (*App, error) {
	if cfg.Bind == "" {
		cfg.Bind = "127.0.0.1"
	}
	token, isLoopback, err := ValidateBindAndToken(cfg.Bind, cfg.Token)
	if err != nil {
		return nil, err
	}
	allowedHosts := cfg.AllowedHosts
	if len(allowedHosts) == 0 {
		allowedHosts = ParseAllowedHosts(DefaultAllowedHosts)
	}
	strictLoopback := isLoopback && isDefaultLoopbackHosts(allowedHosts)
	webFS := cfg.WebFS
	if webFS != nil {
		if sub, subErr := fs.Sub(webFS, "web"); subErr == nil {
			webFS = sub
		}
	}
	locks := NewPathLocks()
	events := newEventHub()
	stateDir := filepath.Dir(cfg.DBPath)
	if cfg.DBPath == "" {
		stateDir = filepath.Dir(cfg.VaultDir)
	}
	a := &App{
		root:            cfg.Root,
		vaultDir:        cfg.VaultDir,
		dbPath:          cfg.DBPath,
		bind:            cfg.Bind,
		port:            cfg.Port,
		baseURL:         cfg.BaseURL,
		version:         cfg.Version,
		token:           token,
		isLoopback:      isLoopback,
		allowedHosts:    allowedHosts,
		strictLoopback:  strictLoopback,
		devCORS:         cfg.DevCORS,
		webFS:           webFS,
		agentGuide:      cfg.AgentGuide,
		userPreferences: cfg.UserPreferences,
		welcomeHTML:     cfg.WelcomeHTML,
		db:              cfg.DB,
		embeddings:      semantic.NewEmbeddingService(cfg.DB),
		settings:        &settingsStore{path: filepath.Join(stateDir, "settings.json")},
		locks:           locks,
		events:          events,
		tickets:         newTicketStore(),
		shutdown:        make(chan struct{}),
		terminals:       make(map[string]*terminalSession),
	}
	a.syncSvc = vaultsync.NewService(vaultsync.Options{
		Root:      cfg.Root,
		VaultDir:  cfg.VaultDir,
		DB:        cfg.DB,
		StatePath: filepath.Join(stateDir, vaultsync.ObsidianSyncFilename),
		Locker:    locks,
		OnChange: func(event, relPath string) {
			if event == "tree-changed" || event == "note-updated" {
				a.tree.invalidate()
				if a.embeddings != nil {
					a.embeddings.Notify()
				}
			}
			a.emitEvent(event, relPath)
		},
	})
	return a, nil
}

func (a *App) Token() string                          { return a.token }
func (a *App) ShutdownChan() <-chan struct{}          { return a.shutdown }
func (a *App) Embeddings() *semantic.EmbeddingService { return a.embeddings }
func (a *App) SyncService() *vaultsync.Service        { return a.syncSvc }
func (a *App) Close() {
	if a.events != nil {
		a.events.Close()
	}
	a.StopTerminals()
	if a.embeddings != nil {
		a.embeddings.Close()
	}
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	// Static shell and assets
	mux.HandleFunc("GET /", a.handleStaticOrIndex)
	mux.HandleFunc("GET /_next/static/{path...}", a.handleNextStatic)
	mux.HandleFunc("GET /vendor/{path...}", a.handleVendor)
	mux.HandleFunc("GET /vault-assets/{path...}", a.requireTokenIfNonLoopback(a.handleAsset))
	mux.HandleFunc("GET /brand.svg", a.handleBrand)
	mux.HandleFunc("GET /visual-system.css", a.handleStyles)
	mux.HandleFunc("GET /tailwind.css", a.handleTailwindCSS)
	mux.HandleFunc("GET /app.js", a.handleJS)
	mux.HandleFunc("GET /js/{path...}", a.handleJSModule)

	// Public health and non-secret terminal config (gated on non-loopback binds)
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/terminal/config", a.requireTokenIfNonLoopback(a.handleTerminalConfig))

	// SSE and WebSocket ticket endpoints
	mux.HandleFunc("POST /api/events/ticket", a.requireToken(a.handleEventsTicket))
	mux.HandleFunc("GET /api/events", a.handleEvents)
	mux.HandleFunc("POST /api/terminal/ticket", a.requireToken(a.handleTerminalTicket))
	mux.HandleFunc("GET /api/terminal/ws", a.handleTerminalWS)

	// Read endpoints (require token on non-loopback binds; open on loopback for local agents)
	mux.HandleFunc("GET /api/tree", a.requireTokenIfNonLoopback(a.handleTree))
	mux.HandleFunc("GET /api/notes", a.requireTokenIfNonLoopback(a.handleGetNote))
	mux.HandleFunc("GET /api/notes/revisions", a.requireTokenIfNonLoopback(a.handleRevisions))
	mux.HandleFunc("GET /api/search", a.requireTokenIfNonLoopback(a.handleSearch))
	mux.HandleFunc("GET /api/graph", a.requireTokenIfNonLoopback(a.handleGraph))
	mux.HandleFunc("GET /api/ai/context", a.requireTokenIfNonLoopback(a.handleAIContext))
	mux.HandleFunc("GET /api/ai/search", a.requireTokenIfNonLoopback(a.handleAISearch))
	mux.HandleFunc("GET /api/tags", a.requireTokenIfNonLoopback(a.handleTags))
	mux.HandleFunc("GET /api/recent", a.requireTokenIfNonLoopback(a.handleRecent))
	mux.HandleFunc("GET /api/agents/runs", a.requireTokenIfNonLoopback(a.handleAgentRuns))
	mux.HandleFunc("GET /api/semantic/status", a.requireTokenIfNonLoopback(a.handleSemanticStatus))
	mux.HandleFunc("GET /api/semantic/search", a.requireTokenIfNonLoopback(a.handleSemanticSearch))
	mux.HandleFunc("GET /api/hybrid/search", a.requireTokenIfNonLoopback(a.handleHybridSearch))
	mux.HandleFunc("GET /api/settings", a.requireTokenIfNonLoopback(a.handleSettingsGet))
	mux.HandleFunc("GET /api/integrity", a.requireTokenIfNonLoopback(a.handleIntegrity))
	mux.HandleFunc("GET /api/resolve", a.requireTokenIfNonLoopback(a.handleResolve))
	mux.HandleFunc("GET /api/trash", a.requireTokenIfNonLoopback(a.handleTrashList))
	mux.HandleFunc("GET /api/research", a.requireTokenIfNonLoopback(a.handleResearchList))
	mux.HandleFunc("GET /api/research/{id}", a.requireTokenIfNonLoopback(a.handleResearchGet))
	mux.HandleFunc("GET /api/research/{id}/pdf", a.requireTokenIfNonLoopback(a.handleResearchGetPDF))
	mux.HandleFunc("GET /api/research/{id}/citations", a.requireTokenIfNonLoopback(a.handleResearchCitations))
	mux.HandleFunc("GET /api/research/{id}/annotations", a.requireTokenIfNonLoopback(a.handleResearchAnnotations))
	mux.HandleFunc("GET /api/research/bibliography", a.requireTokenIfNonLoopback(a.handleResearchBibliography))

	// Sensitive GET routes (always require token)
	mux.HandleFunc("GET /api/notes/revisions/content", a.requireToken(a.handleRevisionContent))
	mux.HandleFunc("GET /api/export", a.requireToken(a.handleExport))
	mux.HandleFunc("GET /api/research/export", a.requireToken(a.handleResearchExport))
	mux.HandleFunc("GET /api/terminal/sessions", a.requireToken(a.handleTerminalSessions))
	mux.HandleFunc("GET /api/sync/obsidian/status", a.requireToken(a.handleObsidianStatus))

	// Mutating routes (always require token)
	mux.HandleFunc("PUT /api/notes/markdown", a.requireToken(a.handleSaveMarkdown))
	mux.HandleFunc("POST /api/notes", a.requireToken(a.handleSaveNote))
	mux.HandleFunc("POST /api/notes/rename", a.requireToken(a.handleRename))
	mux.HandleFunc("DELETE /api/notes", a.requireToken(a.handleDeleteNote))
	mux.HandleFunc("POST /api/notes/restore", a.requireToken(a.handleRestoreRevision))
	mux.HandleFunc("POST /api/folders", a.requireToken(a.handleCreateFolder))
	mux.HandleFunc("POST /api/shutdown", a.requireToken(a.handleShutdown))
	mux.HandleFunc("POST /api/import", a.requireToken(a.handleImport))
	mux.HandleFunc("PUT /api/settings", a.requireToken(a.handleSettingsPut))
	mux.HandleFunc("POST /api/trash/restore", a.requireToken(a.handleTrashRestore))
	mux.HandleFunc("DELETE /api/trash", a.requireToken(a.handleTrashPurge))
	mux.HandleFunc("POST /api/research", a.requireToken(a.handleResearchCreate))
	mux.HandleFunc("PUT /api/research/{id}", a.requireToken(a.handleResearchUpdate))
	mux.HandleFunc("DELETE /api/research/{id}", a.requireToken(a.handleResearchDelete))
	mux.HandleFunc("POST /api/research/{id}/citations", a.requireToken(a.handleResearchAddCitation))
	mux.HandleFunc("POST /api/research/{id}/annotations", a.requireToken(a.handleResearchAddAnnotation))
	mux.HandleFunc("POST /api/research/{id}/pdf", a.requireToken(a.handleResearchUploadPDF))
	mux.HandleFunc("DELETE /api/research/{id}/citations/{cid}", a.requireToken(a.handleResearchDeleteCitation))
	mux.HandleFunc("DELETE /api/research/{id}/annotations/{aid}", a.requireToken(a.handleResearchDeleteAnnotation))
	mux.HandleFunc("POST /api/research/import", a.requireToken(a.handleResearchImport))
	mux.HandleFunc("POST /api/research/lookup-doi", a.requireToken(a.handleResearchLookupDOI))
	mux.HandleFunc("POST /api/terminal/start", a.requireToken(a.handleTerminalStart))
	mux.HandleFunc("POST /api/terminal/stop", a.requireToken(a.handleTerminalStop))
	mux.HandleFunc("POST /api/sync/obsidian/config", a.requireToken(a.handleObsidianConfig))
	mux.HandleFunc("POST /api/sync/obsidian", a.requireToken(a.handleObsidianSync))
	mux.HandleFunc("POST /api/sync/obsidian/git", a.requireToken(a.handleObsidianGit))

	return securityHeaders(hostAndOriginGuard(mux, a.port, a.allowedHosts, a.strictLoopback, a.devCORS))
}
