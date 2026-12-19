package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func startLiveServer(t *testing.T) (*testApp, int) {
	t.Helper()
	a := newTestApp(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	a.port = port
	a.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	a.h = a.Routes()
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: a.h}}
	srv.Start()
	t.Cleanup(func() { a.Close(); srv.Close() })
	return a, port
}

func (a *testApp) liveJSON(t *testing.T, method, host string, port int, reqPath string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = strings.NewReader(string(raw))
	}
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, reqPath), reader)
	req.Host = fmt.Sprintf("%s:%d", host, port)
	req.Header.Set("X-Vault-Token", a.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (a *testApp) mintWSTicket(t *testing.T, port int) string {
	t.Helper()
	status, out := a.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/ticket", nil)
	if status != 200 {
		t.Fatalf("mint ticket failed: %d %v", status, out)
	}
	return out["ticket"].(string)
}

func dialTerminalWithTicket(port int, host, origin, id, ticket string) (*websocket.Conn, *http.Response, error) {
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	header.Set("Host", fmt.Sprintf("%s:%d", host, port))
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	return dialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/api/terminal/ws?id=%s&ticket=%s", port, id, ticket), header)
}

func readUntil(t *testing.T, conn *websocket.Conn, marker string) string {
	t.Helper()
	var seen strings.Builder
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		seen.Write(msg)
		if strings.Contains(seen.String(), marker) {
			return seen.String()
		}
	}
	t.Fatalf("did not see %q in %q", marker, seen.String())
	return ""
}

func TestWindowsBatchCommandEscaping(t *testing.T) {
	c1 := windowsBatchCommand("cmd.exe", `C:\Program Files (x86)\A & B\cli.cmd`)
	want1 := []string{"cmd.exe", "/d", "/s", "/c", "call", `C:\Program Files (x86)\A & B\cli.cmd`}
	if strings.Join(c1.Args, "|") != strings.Join(want1, "|") {
		t.Fatalf("spaced batch args = %#v, want %#v", c1.Args, want1)
	}
	c2 := windowsBatchCommand("cmd.exe", `C:\Tools(x86)\A&B\cli.cmd`)
	want2 := []string{"cmd.exe", "/d", "/s", "/c", "call", `C:\Tools^(x86^)\A^&B\cli.cmd`}
	if strings.Join(c2.Args, "|") != strings.Join(want2, "|") {
		t.Fatalf("unspaced batch args = %#v, want %#v", c2.Args, want2)
	}
}

func TestRingBufferWrapAround(t *testing.T) {
	rb := newRingBuffer(8)
	rb.Write([]byte("abcd"))
	rb.Write([]byte("efgh"))
	if got := string(rb.Bytes()); got != "abcdefgh" {
		t.Fatalf("got %q", got)
	}
	rb.Write([]byte("123"))
	if got := string(rb.Bytes()); got != "defgh123" {
		t.Fatalf("wrap got %q", got)
	}
	rb.Write([]byte("0123456789"))
	if got := string(rb.Bytes()); got != "23456789" {
		t.Fatalf("overwrite got %q", got)
	}
}

func TestResizeControlBounds(t *testing.T) {
	var r, c uint16
	if !validResizeControl([]byte(`{"type":"resize","rows":30,"cols":100}`), &r, &c) || r != 30 || c != 100 {
		t.Fatal("valid resize rejected")
	}
	for _, bad := range []string{
		`{"type":"resize","rows":0,"cols":100}`,
		`{"type":"resize","rows":30,"cols":501}`,
		`{"type":"other","rows":30,"cols":100}`,
		`not json`,
	} {
		if validResizeControl([]byte(bad), &r, &c) {
			t.Errorf("should reject %q", bad)
		}
	}
}

func TestTerminalProfilesHideWSLAndTokenOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("profile list differs on Windows")
	}
	a := newTestApp(t)
	rec, cfg := a.doNoToken(t, "GET", "/api/terminal/config", nil)
	expect(t, rec, 200)
	if _, leaked := cfg["token"]; leaked {
		t.Fatalf("/api/terminal/config must not leak token: %v", cfg)
	}
	for _, p := range cfg["profiles"].([]any) {
		m := p.(map[string]any)
		if m["id"] == "wsl" {
			t.Fatal("the wsl profile must not be offered on a non-Windows host")
		}
		if _, isBool := m["available"].(bool); !isBool {
			t.Fatalf("available must be boolean, got %T (%v)", m["available"], m["available"])
		}
	}
	if cfg["defaultProfile"] != "shell" || cfg["platform"] != runtime.GOOS {
		t.Fatalf("config = %v", cfg)
	}
	a2, port := startLiveServer(t)
	status, _ := a2.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/start", map[string]string{"profile": "wsl"})
	if status != 400 {
		t.Fatalf("starting the wsl profile on Linux must be refused, got %d", status)
	}
}

func TestTerminalHostOriginAndSingleUseTicket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY test targets Unix")
	}
	a, port := startLiveServer(t)
	status, started := a.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/start", map[string]string{"profile": "shell"})
	if status != 200 {
		t.Fatalf("start shell: %d %v", status, started)
	}
	id := started["id"].(string)

	// Long-lived ?token= must be rejected on WebSocket URL.
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, resp, err := dialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/api/terminal/ws?id=%s&token=%s", port, id, a.token), nil)
	if err == nil {
		conn.Close()
		t.Fatal("WS URL ?token= must be rejected")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for ?token=, got %d", resp.StatusCode)
	}

	for _, c := range []struct {
		host, origin string
		ok           bool
	}{
		{"127.0.0.1", fmt.Sprintf("http://127.0.0.1:%d", port), true},
		{"localhost", fmt.Sprintf("http://localhost:%d", port), true},
		{"127.0.0.1", "", true},
		{"127.0.0.1", fmt.Sprintf("http://evil.example:%d", port), false},
		{"127.0.0.1", "http://localhost:1", false},
		{"evil.example", fmt.Sprintf("http://evil.example:%d", port), false},
	} {
		ticket := a.mintWSTicket(t, port)
		ws, _, derr := dialTerminalWithTicket(port, c.host, c.origin, id, ticket)
		if c.ok && derr != nil {
			t.Errorf("host=%s origin=%q should connect: %v", c.host, c.origin, derr)
		}
		if !c.ok && derr == nil {
			t.Errorf("host=%s origin=%q must be rejected", c.host, c.origin)
		}
		if ws != nil {
			ws.Close()
		}
	}

	// Reusing a ticket must fail.
	usedTicket := a.mintWSTicket(t, port)
	ws, _, derr := dialTerminalWithTicket(port, "127.0.0.1", "", id, usedTicket)
	if derr != nil {
		t.Fatalf("first ticket dial failed: %v", derr)
	}
	ws.Close()
	if ws2, _, derr2 := dialTerminalWithTicket(port, "127.0.0.1", "", id, usedTicket); derr2 == nil {
		ws2.Close()
		t.Fatal("reused WS ticket must be rejected")
	}
}

func TestTerminalSessionSurvivesDisconnectAndReplays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY test targets Unix")
	}
	a, port := startLiveServer(t)
	_, started := a.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/start", map[string]string{"profile": "shell"})
	id, _ := started["id"].(string)
	if id == "" {
		t.Fatalf("no session: %v", started)
	}
	origin := fmt.Sprintf("http://127.0.0.1:%d", port)
	conn, _, err := dialTerminalWithTicket(port, "127.0.0.1", origin, id, a.mintWSTicket(t, port))
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.WriteMessage(websocket.BinaryMessage, []byte("echo MARK$((20+22))\n"))
	readUntil(t, conn, "MARK42")
	conn.Close()
	time.Sleep(300 * time.Millisecond)

	_, list := a.liveJSON(t, "GET", "127.0.0.1", port, "/api/terminal/sessions", nil)
	sessions := list["sessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["attached"] != false {
		t.Fatalf("a closed browser must leave the session running and detached: %v", list)
	}

	again, _, err := dialTerminalWithTicket(port, "localhost", fmt.Sprintf("http://localhost:%d", port), id, a.mintWSTicket(t, port))
	if err != nil {
		t.Fatalf("reattach failed: %v", err)
	}
	defer again.Close()
	readUntil(t, again, "MARK42")
	_ = again.WriteMessage(websocket.BinaryMessage, []byte("echo SECOND$((1+1))\n"))
	readUntil(t, again, "SECOND2")

	takeover, _, err := dialTerminalWithTicket(port, "127.0.0.1", origin, id, a.mintWSTicket(t, port))
	if err != nil {
		t.Fatalf("takeover by a reloaded page failed: %v", err)
	}
	defer takeover.Close()
	readUntil(t, takeover, "SECOND2")

	a.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/stop", map[string]string{"id": id})
	_, list = a.liveJSON(t, "GET", "127.0.0.1", port, "/api/terminal/sessions", nil)
	if len(list["sessions"].([]any)) != 0 {
		t.Fatalf("explicit stop must end the session: %v", list)
	}
}

func TestDetachedTerminalIsEndedAfterIdleTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY test targets Unix")
	}
	old := terminalIdleTimeout
	terminalIdleTimeout = 400 * time.Millisecond
	defer func() { terminalIdleTimeout = old }()
	a, port := startLiveServer(t)
	_, started := a.liveJSON(t, "POST", "127.0.0.1", port, "/api/terminal/start", map[string]string{"profile": "shell"})
	id := started["id"].(string)
	conn, _, err := dialTerminalWithTicket(port, "127.0.0.1", "", id, a.mintWSTicket(t, port))
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		_, list := a.liveJSON(t, "GET", "127.0.0.1", port, "/api/terminal/sessions", nil)
		if len(list["sessions"].([]any)) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("an unattended session must be ended after the idle timeout")
}

func TestExitedTerminalExcludedFromSessionsList(t *testing.T) {
	a := newTestApp(t)
	s := &terminalSession{
		id:        "exited-session",
		profile:   "shell",
		startedAt: time.Now(),
		exited:    true,
		finished:  make(chan struct{}),
		done:      make(chan struct{}),
		replay:    newRingBuffer(64),
	}
	a.terminalMu.Lock()
	a.terminals[s.id] = s
	a.terminalMu.Unlock()
	defer func() {
		a.terminalMu.Lock()
		delete(a.terminals, s.id)
		a.terminalMu.Unlock()
		close(s.done)
	}()

	rec, body := a.do(t, "GET", "/api/terminal/sessions", nil)
	expect(t, rec, 200)
	sessions := body["sessions"].([]any)
	if len(sessions) != 0 {
		t.Fatalf("exited session must not be listed while pending cleanup: %v", sessions)
	}
}
