package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLocalOnlyUsesSelectedPort(t *testing.T) {
	called := false
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}), 43127)

	allowed := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43127/", nil)
	allowed.Host = "127.0.0.1:43127"
	response := httptest.NewRecorder()
	h.ServeHTTP(response, allowed)
	if response.Code != http.StatusNoContent || !called {
		t.Fatalf("expected selected loopback port to pass, status=%d", response.Code)
	}

	called = false
	blocked := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/", nil)
	blocked.Host = "127.0.0.1:8080"
	response = httptest.NewRecorder()
	h.ServeHTTP(response, blocked)
	if response.Code != http.StatusForbidden || called {
		t.Fatalf("expected mismatched port to be blocked, status=%d", response.Code)
	}
}

func TestAllowedOriginMatchesSelectedLoopbackPort(t *testing.T) {
	a := &App{port: 43127, allowedHosts: []string{"127.0.0.1", "localhost"}, strictLoopback: true}
	for _, origin := range []string{"http://127.0.0.1:43127", "http://localhost:43127"} {
		if !a.allowedOrigin(origin) {
			t.Errorf("expected origin to be allowed: %s", origin)
		}
	}
	for _, origin := range []string{"http://127.0.0.1:8080", "https://127.0.0.1:43127", "http://example.com:43127", "http://127.0.0.1:43127/evil"} {
		if a.allowedOrigin(origin) {
			t.Errorf("expected origin to be rejected: %s", origin)
		}
	}
}

func TestNonLoopbackBindRequiresToken(t *testing.T) {
	if _, isLoop, err := ValidateBindAndToken("0.0.0.0", ""); err == nil || isLoop {
		t.Fatalf("expected 0.0.0.0 without token to fail, got isLoop=%v err=%v", isLoop, err)
	}
	if _, _, err := ValidateBindAndToken("192.168.1.5", "   "); err == nil {
		t.Fatal("expected LAN bind with blank token to fail")
	}
	tok, isLoop, err := ValidateBindAndToken("0.0.0.0", "secret-token")
	if err != nil || isLoop || tok != "secret-token" {
		t.Fatalf("unexpected non-loopback result: tok=%q isLoop=%v err=%v", tok, isLoop, err)
	}
	gen, isLoop, err := ValidateBindAndToken("127.0.0.1", "")
	if err != nil || !isLoop || len(gen) != 64 {
		t.Fatalf("unexpected loopback auto-token: len=%d isLoop=%v err=%v", len(gen), isLoop, err)
	}
}

func TestDevCORSAndAllowedHosts(t *testing.T) {
	h := hostAndOriginGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), 8080, ParseAllowedHosts("127.0.0.1,localhost,sefirot.local"), false, true)

	req := httptest.NewRequest(http.MethodOptions, "http://sefirot.local/api/notes", nil)
	req.Host = "sefirot.local"
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("dev CORS preflight failed: code=%d headers=%v", rec.Code, rec.Header())
	}

	req = httptest.NewRequest(http.MethodGet, "http://evil.local/api/health", nil)
	req.Host = "evil.local"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disallowed host must fail: %d", rec.Code)
	}
}

func TestCentralAuthMiddleware(t *testing.T) {
	a := newTestApp(t)
	protected := [][2]string{
		{"POST", "/api/notes"},
		{"PUT", "/api/notes/markdown?path=a.md"},
		{"POST", "/api/notes/rename"},
		{"DELETE", "/api/notes?path=a.html"},
		{"POST", "/api/notes/restore"},
		{"POST", "/api/folders"},
		{"PUT", "/api/settings"},
		{"POST", "/api/import"},
		{"GET", "/api/export"},
		{"POST", "/api/trash/restore"},
		{"DELETE", "/api/trash?id=0123456789abcdef"},
		{"POST", "/api/research"},
		{"POST", "/api/research/import"},
		{"GET", "/api/research/export"},
		{"POST", "/api/research/lookup-doi"},
		{"GET", "/api/sync/obsidian/status"},
		{"POST", "/api/sync/obsidian/config"},
		{"POST", "/api/sync/obsidian"},
		{"POST", "/api/sync/obsidian/git"},
		{"POST", "/api/terminal/start"},
		{"POST", "/api/terminal/stop"},
		{"GET", "/api/terminal/sessions"},
		{"POST", "/api/terminal/ticket"},
		{"POST", "/api/events/ticket"},
		{"POST", "/api/shutdown"},
	}
	for _, tc := range protected {
		rec, _ := a.doNoToken(t, tc[0], tc[1], map[string]any{})
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token = %d, want 401", tc[0], tc[1], rec.Code)
		}
	}

	rec, health := a.doNoToken(t, "GET", "/api/health", nil)
	expect(t, rec, 200)
	if _, leaked := health["vaultPath"]; leaked {
		t.Fatalf("unauthenticated /api/health leaked vaultPath: %v", health)
	}
	rec, healthAuth := a.do(t, "GET", "/api/health", nil)
	expect(t, rec, 200)
	if healthAuth["vaultPath"] != a.vaultDir {
		t.Fatalf("authenticated /api/health should include vaultPath: %v", healthAuth)
	}
}

func TestShutdownRequiresPerProcessToken(t *testing.T) {
	a := newTestApp(t)
	rec, _ := a.doNoToken(t, "POST", "/api/shutdown", nil)
	expect(t, rec, 401)
	select {
	case <-a.shutdown:
		t.Fatal("unauthorized request triggered shutdown")
	default:
	}
	rec, _ = a.do(t, "POST", "/api/shutdown", nil)
	expect(t, rec, 200)
	select {
	case <-a.shutdown:
	default:
		t.Fatal("authorized request did not trigger shutdown")
	}
}

func TestStaticShellCSPAndCaching(t *testing.T) {
	a := newTestApp(t)
	rec, _ := a.doNoToken(t, "GET", "/", nil)
	expect(t, rec, 200)
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing CSP header: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("shell HTML must be no-store, got %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), `<meta name="vault-token" content="t">`) {
		t.Fatalf("missing vault-token meta tag: %s", rec.Body.String())
	}

	rec, _ = a.doNoToken(t, "GET", "/_next/static/chunks/app.js", nil)
	expect(t, rec, 200)
	if rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable cache header, got %q", rec.Header().Get("Cache-Control"))
	}
	for _, missing := range []string{"/_next/missing.js", "/vendor/missing.js", "/api/missing", "/vault-assets/missing.png"} {
		rec, _ = a.doNoToken(t, "GET", missing, nil)
		expect(t, rec, 404)
	}
	rec, _ = a.doNoToken(t, "GET", "/boot", nil)
	expect(t, rec, 200)
	if strings.Contains(rec.Body.String(), "vault-token") || strings.Contains(rec.Body.String(), "vault-path") {
		t.Fatalf("boot.html must not receive injected meta tags: %s", rec.Body.String())
	}
	rec, _ = a.doNoToken(t, "GET", "/boot.html", nil)
	expect(t, rec, 200)
	if strings.Contains(rec.Body.String(), "vault-token") {
		t.Fatalf("boot.html must not receive injected meta tags: %s", rec.Body.String())
	}
	rec, _ = a.doNoToken(t, "GET", "/js/core.js", nil)
	expect(t, rec, 200)
	if !strings.Contains(rec.Body.String(), "const state") {
		t.Fatal("expected js module body")
	}
}

func TestNonLoopbackShellAndReadGuards(t *testing.T) {
	a := newTestApp(t)
	a.isLoopback = false
	a.strictLoopback = false
	a.allowedHosts = []string{"sefirot.internal"}
	a.h = a.Routes()

	req := httptest.NewRequest(http.MethodGet, "http://sefirot.internal/", nil)
	req.Host = "sefirot.internal"
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	expect(t, rec, 200)
	if strings.Contains(rec.Body.String(), "vault-token") || strings.Contains(rec.Body.String(), "vault-path") {
		t.Fatalf("non-loopback GET / must not inject vault-token or vault-path: %s", rec.Body.String())
	}

	for _, protectedPath := range []string{"/api/terminal/config", "/vault-assets/pic.png"} {
		r := httptest.NewRequest(http.MethodGet, "http://sefirot.internal"+protectedPath, nil)
		r.Host = "sefirot.internal"
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("non-loopback unauthenticated GET %s = %d, want 401", protectedPath, w.Code)
		}
	}

	authedCfg := httptest.NewRequest(http.MethodGet, "http://sefirot.internal/api/terminal/config", nil)
	authedCfg.Host = "sefirot.internal"
	authedCfg.Header.Set("X-Vault-Token", a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, authedCfg)
	if w.Code != http.StatusOK {
		t.Fatalf("non-loopback authenticated GET /api/terminal/config = %d, want 200", w.Code)
	}
}

func TestIsDefaultLoopbackHostsIncludesIPv6(t *testing.T) {
	if !isDefaultLoopbackHosts([]string{"127.0.0.1", "localhost", "::1", "[::1]"}) {
		t.Fatal("expected IPv4 and IPv6 loopback hosts to be treated as default loopback")
	}
	if isDefaultLoopbackHosts([]string{"127.0.0.1", "example.com"}) {
		t.Fatal("external host must not be treated as default loopback")
	}
}

func TestSSEEventsAndSingleUseTicket(t *testing.T) {
	a, port := startLiveServer(t)
	tokReq, _ := http.NewRequest(http.MethodGet, a.baseURL+"/api/events?token="+a.token, nil)
	tokResp, err := http.DefaultClient.Do(tokReq)
	if err != nil {
		t.Fatal(err)
	}
	tokResp.Body.Close()
	if tokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/events?token= = %d, want 401", tokResp.StatusCode)
	}

	_, tokOut := a.liveJSON(t, "POST", "127.0.0.1", port, "/api/events/ticket", nil)
	liveTicket := tokOut["ticket"].(string)
	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer scancel()
	evReq, _ := http.NewRequestWithContext(sctx, http.MethodGet, a.baseURL+"/api/events?ticket="+liveTicket, nil)
	evResp, err := http.DefaultClient.Do(evReq)
	if err != nil {
		t.Fatal(err)
	}
	defer evResp.Body.Close()
	if evResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", evResp.StatusCode)
	}

	reuseReq, _ := http.NewRequest(http.MethodGet, a.baseURL+"/api/events?ticket="+liveTicket, nil)
	reuseResp, err := http.DefaultClient.Do(reuseReq)
	if err != nil {
		t.Fatal(err)
	}
	reuseResp.Body.Close()
	if reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused ticket must fail with 401, got %d", reuseResp.StatusCode)
	}

	reader := bufio.NewReader(evResp.Body)
	_, _ = reader.ReadString('\n')
	a.liveJSON(t, "POST", "127.0.0.1", port, "/api/notes", map[string]any{"path": "sse.html", "content": "# hi", "isMarkdown": true})
	found := false
	for !found {
		line, rerr := reader.ReadString('\n')
		if rerr != nil {
			t.Fatalf("SSE read failed before note-updated event: %v", rerr)
		}
		if strings.Contains(line, "note-updated") {
			found = true
		}
	}
}
