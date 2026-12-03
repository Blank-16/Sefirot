package server

import (
	"errors"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"sefirot/internal/indexing"
)

const shellCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; frame-src 'self' data: blob:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

func (a *App) readWebFile(rel string) ([]byte, error) {
	if a.webFS == nil {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(a.webFS, rel)
}

func (a *App) serveShellHTML(w http.ResponseWriter, b []byte, injectMeta bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", shellCSP)
	out := string(b)
	if injectMeta && a.isLoopback {
		meta := `<meta name="vault-token" content="` + html.EscapeString(a.token) + `"><meta name="vault-path" content="` + html.EscapeString(a.vaultDir) + `">`
		out = strings.Replace(out, "</head>", meta+"</head>", 1)
	}
	_, _ = w.Write([]byte(out))
}

func (a *App) handleStaticOrIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		b, err := a.readWebFile("index.html")
		if err != nil {
			http.Error(w, "UI unavailable", http.StatusInternalServerError)
			return
		}
		a.serveShellHTML(w, b, true)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		jsonError(w, http.StatusNotFound, errors.New("unknown API route"))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/_next/") || strings.HasPrefix(r.URL.Path, "/vendor/") || strings.HasPrefix(r.URL.Path, "/vault-assets/") {
		http.NotFound(w, r)
		return
	}
	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean == "" || clean == "." || strings.Contains(clean, ":") || strings.HasPrefix(clean, "../") {
		http.NotFound(w, r)
		return
	}
	if b, err := a.readWebFile(clean); err == nil {
		if strings.EqualFold(path.Ext(clean), ".html") {
			a.serveShellHTML(w, b, strings.EqualFold(clean, "index.html"))
			return
		}
		ct := contentTypeFor(clean)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(b)
		return
	}
	if !strings.Contains(path.Base(clean), ".") {
		if b, err := a.readWebFile(clean + ".html"); err == nil {
			a.serveShellHTML(w, b, false)
			return
		}
	}
	http.NotFound(w, r)
}

func (a *App) handleNextStatic(w http.ResponseWriter, r *http.Request) {
	rel := path.Clean(r.PathValue("path"))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, ":") {
		http.NotFound(w, r)
		return
	}
	b, err := a.readWebFile("_next/static/" + rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(rel))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(b)
}

func (a *App) handleJS(w http.ResponseWriter, r *http.Request) {
	b, err := a.readWebFile("app.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (a *App) handleStyles(w http.ResponseWriter, r *http.Request) {
	b, err := a.readWebFile("visual-system.css")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (a *App) handleBrand(w http.ResponseWriter, r *http.Request) {
	b, err := a.readWebFile("brand.svg")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}

func (a *App) handleTailwindCSS(w http.ResponseWriter, r *http.Request) {
	b, err := a.readWebFile("tailwind.css")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(b)
}

func (a *App) handleVendor(w http.ResponseWriter, r *http.Request) {
	rel := path.Clean(r.PathValue("path"))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, ":") {
		http.NotFound(w, r)
		return
	}
	b, err := a.readWebFile("vendor/" + rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(rel))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	// Bundled third-party assets are public; sandboxed note previews have an opaque origin and need CORS to load fonts.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(b)
}

func (a *App) handleAsset(w http.ResponseWriter, r *http.Request) {
	rel, err := indexing.SafeRelativePath(r.PathValue("path"))
	if err != nil {
		http.Error(w, "invalid asset path", http.StatusBadRequest)
		return
	}
	lower := strings.ToLower(rel)
	if lower == "research" || strings.HasPrefix(lower, "research/") {
		http.Error(w, "forbidden asset path", http.StatusForbidden)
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
	w.Header().Set("Content-Type", contentTypeFor(rel))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch strings.ToLower(path.Ext(rel)) {
	case ".svg":
		w.Header().Set("Content-Security-Policy", "sandbox")
	case ".html", ".htm", ".xhtml", ".xml":
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(path.Base(rel), `"`, "")+`"`)
	}
	http.ServeContent(w, r, path.Base(rel), info.ModTime(), f)
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ico":
		return "image/x-icon"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".xhtml":
		return "application/xhtml+xml; charset=utf-8"
	case ".xml":
		return "application/xml; charset=utf-8"
	default:
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}

func (a *App) handleJSModule(w http.ResponseWriter, r *http.Request) {
	rel := path.Clean(r.PathValue("path"))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || !strings.HasSuffix(rel, ".js") {
		http.NotFound(w, r)
		return
	}
	b, err := a.readWebFile("js/" + rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}
