package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"sefirot/internal/database"
	"sefirot/internal/indexing"
	"sefirot/internal/instance"
	"sefirot/internal/server"
	"sefirot/internal/vaultfs"
)

var version = "dev"

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envBoolOrDefault(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func writeReadyFileAtomic(dest, contents string) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sefirot-ready-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(contents); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func localURLForBind(bind string, port int) string {
	if ip := net.ParseIP(bind); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			return fmt.Sprintf("http://127.0.0.1:%d", port)
		}
		return fmt.Sprintf("http://[::1]:%d", port)
	}
	return "http://" + net.JoinHostPort(bind, strconv.Itoa(port))
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("sefirot %s\n", version)
		return
	}

	dataDirFlag := flag.String("data-dir", "", "SEFIROT data directory (contains vault/ and index.db)")
	vaultDirFlag := flag.String("vault-dir", "", "override the vault directory")
	dbPathFlag := flag.String("db-path", "", "override the SQLite database path")
	bindFlag := flag.String("bind", envOrDefault("SEFIROT_BIND", "127.0.0.1"), "bind address (default 127.0.0.1)")
	portFlag := flag.Int("port", envIntOrDefault("SEFIROT_PORT", 8080), "HTTP port; 0 selects an available port")
	tokenFlag := flag.String("token", os.Getenv("SEFIROT_TOKEN"), "auth token (required when --bind is non-loopback)")
	allowHostFlag := flag.String("allow-host", envOrDefault("SEFIROT_ALLOWED_HOSTS", server.DefaultAllowedHosts), "comma-separated allowed Host values")
	devCORSFlag := flag.Bool("dev-cors", envBoolOrDefault("SEFIROT_DEV_CORS", false), "allow loopback http://localhost:3000 and http://127.0.0.1:3000 origins")
	readyFile := flag.String("ready-file", "", "write the URL and auth token to this file atomically (desktop wrapper)")
	flag.Parse()

	if err := run(*dataDirFlag, *vaultDirFlag, *dbPathFlag, *bindFlag, *portFlag, *tokenFlag, *allowHostFlag, *devCORSFlag, *readyFile); err != nil {
		log.Fatal(err)
	}
}

func run(dataDir, vaultDir, dbPath, bind string, port int, token, allowHost string, devCORS bool, readyFile string) error {
	effectiveToken, isLoopback, err := server.ValidateBindAndToken(bind, token)
	if err != nil {
		return err
	}
	if port < 0 || port > 65535 {
		return fmt.Errorf("invalid port %d", port)
	}

	paths, err := server.ResolveAppPaths(dataDir, vaultDir, dbPath)
	if err != nil {
		return err
	}
	if warning := instance.PathWarning(paths.DataDir); warning != "" {
		log.Printf("WARNING: %s", warning)
	}
	if err := os.MkdirAll(paths.DataDir, 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(paths.VaultDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return errors.New("vault directory must be a real directory, not a symlink or file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if err := os.MkdirAll(paths.VaultDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(paths.DBPath), 0o755); err != nil {
		return err
	}

	lock, err := instance.Acquire(filepath.Dir(paths.DBPath))
	if err != nil {
		return err
	}
	defer lock.Release()

	root, err := os.OpenRoot(paths.VaultDir)
	if err != nil {
		return err
	}
	defer root.Close()

	db, err := database.OpenDatabase(paths.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()

	listenAddr := net.JoinHostPort(bind, strconv.Itoa(port))
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil && isLoopback && port == 8080 {
		log.Printf("port 8080 is unavailable (%v); selecting an ephemeral loopback port", err)
		listener, err = net.Listen("tcp", net.JoinHostPort(bind, "0"))
	}
	if err != nil {
		return err
	}
	defer listener.Close()

	actualPort := listener.Addr().(*net.TCPAddr).Port
	baseURL := localURLForBind(bind, actualPort)

	app, err := server.New(server.Config{
		Root:            root,
		VaultDir:        paths.VaultDir,
		DBPath:          paths.DBPath,
		DB:              db,
		WebFS:           webFiles,
		AgentGuide:      agentGuide,
		UserPreferences: userPreferences,
		WelcomeHTML:     welcomeHTML,
		Bind:            bind,
		Port:            actualPort,
		BaseURL:         baseURL,
		Token:           effectiveToken,
		AllowedHosts:    server.ParseAllowedHosts(allowHost),
		DevCORS:         devCORS,
		Version:         version,
	})
	if err != nil {
		return err
	}
	defer app.Close()

	ctx, stop := signal.NotifyContext(context.Background(), server.TerminationSignals()...)
	defer stop()

	go func() {
		select {
		case <-lock.Lost():
			log.Printf("ERROR: another SEFIROT process took over this data directory; initiating graceful shutdown")
			stop()
		case <-ctx.Done():
		}
	}()

	if err := db.QuickCheck(ctx); err != nil {
		log.Printf("WARNING: SQLite quick_check reported an issue: %v (delete index.db and restart to rebuild from vault/)", err)
	}
	if n, err := db.MarkStaleAgentRunsInterrupted(ctx); err != nil {
		log.Printf("agent run recovery: %v", err)
	} else if n > 0 {
		log.Printf("marked %d stale agent run(s) as interrupted", n)
	}

	if err := app.Bootstrap(); err != nil {
		return err
	}
	if err := indexing.RebuildIndexContext(ctx, root, db); err != nil {
		return err
	}
	if n, err := app.RebuildResearch(ctx); err != nil {
		log.Printf("research rebuild: %v", err)
	} else if n > 0 {
		log.Printf("restored %d research records from the vault", n)
	}
	if _, err := db.PruneOrphanRevisions(ctx, time.Now().Add(-vaultfs.TrashRetention)); err != nil {
		log.Printf("revision retention: %v", err)
	}

	watcher, err := indexing.StartWatcher(root, db, paths.VaultDir)
	if err != nil {
		return err
	}
	defer watcher.Close()

	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := db.PruneOrphanRevisions(ctx, time.Now().Add(-vaultfs.TrashRetention)); err != nil && !errors.Is(err, context.Canceled) {
					log.Printf("periodic revision retention: %v", err)
				}
			}
		}
	}()

	app.Embeddings().Start(ctx)

	httpServer := &http.Server{
		Handler:           app.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("SEFIROT running at %s (bind %s:%d)", baseURL, bind, actualPort)
	log.Printf("Vault: %s", paths.VaultDir)
	log.Printf("Database: %s", paths.DBPath)
	if readyFile != "" {
		if err := writeReadyFileAtomic(readyFile, baseURL+"\n"+app.Token()); err != nil {
			return err
		}
	}

	go func() {
		select {
		case <-ctx.Done():
		case <-app.ShutdownChan():
			stop()
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("HTTP server: %v", err)
		return err
	}
	return nil
}
