package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var terminalIdleTimeout = 10 * time.Minute

const (
	terminalReplayBytes = 256 << 10
	terminalMaxSessions = 4
	profileCacheTTL     = 30 * time.Second
	wsWriteTimeout      = 10 * time.Second
	wsPingPeriod        = 25 * time.Second
	wsPongWait          = 60 * time.Second
	maxResizeDim        = 500
)

type ringBuffer struct {
	buf   []byte
	start int
	size  int
}

func newRingBuffer(capacity int) *ringBuffer {
	return &ringBuffer{buf: make([]byte, capacity)}
}

func (r *ringBuffer) Write(p []byte) {
	capLen := len(r.buf)
	if capLen == 0 || len(p) == 0 {
		return
	}
	if len(p) >= capLen {
		copy(r.buf, p[len(p)-capLen:])
		r.start = 0
		r.size = capLen
		return
	}
	end := (r.start + r.size) % capLen
	first := capLen - end
	if first >= len(p) {
		copy(r.buf[end:], p)
	} else {
		copy(r.buf[end:], p[:first])
		copy(r.buf[0:], p[first:])
	}
	if r.size+len(p) <= capLen {
		r.size += len(p)
	} else {
		overflow := (r.size + len(p)) - capLen
		r.start = (r.start + overflow) % capLen
		r.size = capLen
	}
}

func (r *ringBuffer) Bytes() []byte {
	if r.size == 0 {
		return nil
	}
	out := make([]byte, r.size)
	capLen := len(r.buf)
	first := capLen - r.start
	if first >= r.size {
		copy(out, r.buf[r.start:r.start+r.size])
	} else {
		copy(out, r.buf[r.start:])
		copy(out[first:], r.buf[:r.size-first])
	}
	return out
}

type terminalSubscriber struct {
	ch   chan []byte
	stop chan struct{}
	conn *websocket.Conn
	once sync.Once
}

func (sub *terminalSubscriber) release() {
	sub.once.Do(func() { close(sub.stop) })
}

func (sub *terminalSubscriber) dropSlow() {
	sub.release()
	_ = sub.conn.Close()
}

type terminalSession struct {
	id            string
	profile       string
	startedAt     time.Time
	process       terminalProcess
	closeOnce     sync.Once
	closeErr      error
	mu            sync.Mutex
	runID         int64
	finished      chan struct{}
	done          chan struct{}
	stopRequested bool
	replay        *ringBuffer
	sub           *terminalSubscriber
	idle          *time.Timer
	exited        bool
}

func (s *terminalSession) closeProcess() error {
	s.closeOnce.Do(func() { s.closeErr = s.process.Close() })
	return s.closeErr
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

type terminalStartRequest struct {
	Profile string `json:"profile"`
}

type terminalStartResponse struct {
	ID string `json:"id"`
}

func setEnvironmentValue(env []string, key, value string) []string {
	prefix := key + "="
	for i, item := range env {
		matches := strings.HasPrefix(item, prefix)
		if runtime.GOOS == "windows" && len(item) >= len(prefix) {
			matches = strings.EqualFold(item[:len(prefix)], prefix)
		}
		if matches {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func (a *App) terminalProfiles() []map[string]any {
	a.profileCacheMu.Lock()
	if time.Now().Before(a.profileCacheValue.expires) && a.profileCacheValue.profiles != nil {
		cached := a.profileCacheValue.profiles
		a.profileCacheMu.Unlock()
		return cached
	}
	a.profileCacheMu.Unlock()

	avail := terminalBackendAvailable()
	specs := []struct{ id, label, bin string }{
		{"shell", "Shell", ""},
		{"wsl", "WSL", "wsl.exe"},
		{"claude", "Claude Code", "claude"},
		{"codex", "Codex CLI", "codex"},
		{"gemini", "Gemini CLI", "gemini"},
		{"aider", "Aider", "aider"},
		{"agy", "AGY (custom executable)", "agy"},
	}
	profiles := make([]map[string]any, 0, len(specs))
	for _, p := range specs {
		if p.id == "wsl" && runtime.GOOS != "windows" {
			continue
		}
		if !avail {
			profiles = append(profiles, map[string]any{"id": p.id, "label": p.label, "available": false})
			continue
		}
		if p.id == "shell" {
			profiles = append(profiles, map[string]any{"id": p.id, "label": p.label, "available": true})
			continue
		}
		_, err := exec.LookPath(p.bin)
		profiles = append(profiles, map[string]any{"id": p.id, "label": p.label, "available": err == nil})
	}

	a.profileCacheMu.Lock()
	a.profileCacheValue = profileCacheEntry{profiles: profiles, expires: time.Now().Add(profileCacheTTL)}
	a.profileCacheMu.Unlock()
	return profiles
}

func (a *App) handleTerminalConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"profiles":       a.terminalProfiles(),
		"platform":       runtime.GOOS,
		"inWSL":          runningInWSL(),
		"defaultProfile": "shell",
	})
}

func (a *App) handleTerminalTicket(w http.ResponseWriter, r *http.Request) {
	ticket, err := a.tickets.issue("terminal")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"ticket": ticket, "expiresInSeconds": int(ticketTTL.Seconds())})
}

func (a *App) buildTerminalCommand(profile string) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	switch profile {
	case "shell":
		cmd = defaultShellCommand()
	case "wsl":
		if runtime.GOOS != "windows" {
			return nil, errors.New("the WSL profile is only available on Windows; use the shell profile")
		}
		cmd = exec.Command("wsl.exe")
	case "claude":
		cmd = exec.Command("claude")
	case "codex":
		cmd = exec.Command("codex")
	case "gemini":
		cmd = exec.Command("gemini")
	case "aider":
		cmd = exec.Command("aider")
	case "agy":
		cmd = exec.Command("agy")
	default:
		return nil, errors.New("unknown terminal profile")
	}
	return cmd, nil
}

func escapeCmdMeta(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '(', ')', '&', '|', '<', '>', '^':
			b.WriteByte('^')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func windowsBatchCommand(cmdExe, bin string) *exec.Cmd {
	target := bin
	if !strings.ContainsAny(bin, " \t") {
		target = escapeCmdMeta(bin)
	}
	return &exec.Cmd{
		Path: cmdExe,
		Args: []string{cmdExe, "/d", "/s", "/c", "call", target},
	}
}

func (a *App) handleTerminalStart(w http.ResponseWriter, r *http.Request) {
	var req terminalStartRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	cmd, err := a.buildTerminalCommand(req.Profile)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}

	a.terminalMu.Lock()
	if len(a.terminals)+a.terminalStarting >= terminalMaxSessions {
		a.terminalMu.Unlock()
		jsonError(w, http.StatusTooManyRequests, fmt.Errorf("terminal session limit reached (%d)", terminalMaxSessions))
		return
	}
	a.terminalStarting++
	a.terminalMu.Unlock()

	releaseSlot := func() {
		a.terminalMu.Lock()
		a.terminalStarting--
		a.terminalMu.Unlock()
	}

	bin, err := exec.LookPath(cmd.Path)
	if err != nil {
		releaseSlot()
		jsonError(w, http.StatusNotFound, fmt.Errorf("%s is not installed or not on PATH", cmd.Path))
		return
	}
	cmd.Path = bin
	if len(cmd.Args) > 0 {
		cmd.Args[0] = bin
	} else {
		cmd.Args = []string{bin}
	}
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Ext(bin)) {
		case ".cmd", ".bat":
			cmdExe := "cmd.exe"
			if resolved, cerr := exec.LookPath("cmd.exe"); cerr == nil {
				cmdExe = resolved
			}
			cmd = windowsBatchCommand(cmdExe, bin)
		}
	}
	cwd, err := filepath.Abs(a.vaultDir)
	if err != nil {
		releaseSlot()
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	cmd.Dir = cwd
	cmd.Env = setEnvironmentValue(os.Environ(), "TERM", "xterm-256color")
	cmd.Env = setEnvironmentValue(cmd.Env, "COLORTERM", "truecolor")
	cmd.Env = setEnvironmentValue(cmd.Env, "SEFIROT_URL", a.baseURL)

	process, err := startTerminalProcess(cmd)
	if err != nil {
		releaseSlot()
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	id, err := randomToken()
	if err != nil {
		_ = process.Close()
		_, _ = process.Wait()
		releaseSlot()
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	runID, runErr := a.db.StartAgentRun(context.Background(), req.Profile, cwd)
	if runErr != nil {
		_ = process.Close()
		_, _ = process.Wait()
		releaseSlot()
		jsonError(w, http.StatusInternalServerError, runErr)
		return
	}

	s := &terminalSession{
		id:        id,
		profile:   req.Profile,
		startedAt: time.Now(),
		process:   process,
		runID:     runID,
		finished:  make(chan struct{}),
		done:      make(chan struct{}),
		replay:    newRingBuffer(terminalReplayBytes),
	}
	a.terminalMu.Lock()
	a.terminalStarting--
	a.terminals[id] = s
	a.terminalMu.Unlock()

	go s.pump()
	s.armIdleTimer()
	go func() {
		exitCode, waitErr := process.Wait()
		s.mu.Lock()
		stopped := s.stopRequested
		s.stopIdleTimer()
		s.mu.Unlock()
		status := "completed"
		if stopped {
			status = "stopped"
		} else if waitErr != nil {
			status = "failed"
		}
		_ = a.db.FinishAgentRun(context.Background(), runID, status, exitCode)
		close(s.finished)
		if closeErr := s.closeProcess(); closeErr != nil {
			log.Printf("terminal %s cleanup: %v", shortID(id), closeErr)
		}
		a.terminalMu.Lock()
		if a.terminals[id] == s {
			delete(a.terminals, id)
		}
		a.terminalMu.Unlock()
		close(s.done)
	}()
	writeJSON(w, terminalStartResponse{ID: id})
}

func (s *terminalSession) pump() {
	buf := make([]byte, 8192)
	for {
		n, err := s.process.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.mu.Lock()
			s.replay.Write(chunk)
			sub := s.sub
			s.mu.Unlock()
			if sub != nil {
				select {
				case sub.ch <- chunk:
				case <-sub.stop:
				default:
					sub.dropSlow()
				}
			}
		}
		if err != nil {
			s.mu.Lock()
			s.exited = true
			sub := s.sub
			s.sub = nil
			s.mu.Unlock()
			if sub != nil {
				close(sub.ch)
			}
			return
		}
	}
}

func (s *terminalSession) armIdleTimer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited {
		return
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.idle = time.AfterFunc(terminalIdleTimeout, func() {
		s.mu.Lock()
		attached := s.sub != nil
		if !attached {
			s.stopRequested = true
		}
		s.mu.Unlock()
		if !attached {
			log.Printf("terminal %s ended after %s without a browser attached", shortID(s.id), terminalIdleTimeout)
			_ = s.closeProcess()
		}
	})
}

func (s *terminalSession) detachBrowser() {
	s.mu.Lock()
	sub := s.sub
	s.mu.Unlock()
	if sub != nil {
		sub.release()
		_ = sub.conn.Close()
	}
}

func (s *terminalSession) stopIdleTimer() {
	if s.idle != nil {
		s.idle.Stop()
	}
}

func validResizeControl(msg []byte, rows, cols *uint16) bool {
	if len(msg) == 0 || len(msg) >= 256 || msg[0] != '{' {
		return false
	}
	var control struct {
		Type string `json:"type"`
		Rows uint16 `json:"rows"`
		Cols uint16 `json:"cols"`
	}
	if json.Unmarshal(msg, &control) != nil || control.Type != "resize" {
		return false
	}
	if control.Rows < 1 || control.Rows > maxResizeDim || control.Cols < 1 || control.Cols > maxResizeDim {
		return false
	}
	*rows = control.Rows
	*cols = control.Cols
	return true
}

func (a *App) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	if !a.tickets.consume(r.URL.Query().Get("ticket"), "terminal") {
		jsonError(w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	a.terminalMu.Lock()
	s := a.terminals[r.URL.Query().Get("id")]
	a.terminalMu.Unlock()
	if s == nil {
		jsonError(w, http.StatusNotFound, errors.New("terminal session not found"))
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			return origin == "" || a.allowedOrigin(origin)
		},
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})

	sub := &terminalSubscriber{ch: make(chan []byte, 256), stop: make(chan struct{}), conn: conn}
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "process ended"))
		return
	}
	previous := s.sub
	s.sub = sub
	s.stopIdleTimer()
	replay := s.replay.Bytes()
	s.mu.Unlock()
	if previous != nil {
		previous.release()
		_ = previous.conn.Close()
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		ticker := time.NewTicker(wsPingPeriod)
		defer ticker.Stop()
		if len(replay) > 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if conn.WriteMessage(websocket.BinaryMessage, replay) != nil {
				_ = conn.Close()
				return
			}
		}
		for {
			select {
			case chunk, ok := <-sub.ch:
				if !ok {
					select {
					case <-s.finished:
					case <-sub.stop:
						return
					case <-time.After(150 * time.Millisecond):
					}
					_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
					_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "process ended"))
					_ = conn.Close()
					return
				}
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
				if conn.WriteMessage(websocket.BinaryMessage, chunk) != nil {
					_ = conn.Close()
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
				if conn.WriteMessage(websocket.PingMessage, nil) != nil {
					_ = conn.Close()
					return
				}
			case <-sub.stop:
				return
			}
		}
	}()

	for {
		_, msg, e := conn.ReadMessage()
		if e != nil {
			break
		}
		var rows, cols uint16
		if validResizeControl(msg, &rows, &cols) {
			_ = s.process.Resize(rows, cols)
			continue
		}
		if len(msg) > 0 && msg[0] == '{' && len(msg) < 256 {
			var control struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(msg, &control) == nil && control.Type == "resize" {
				continue
			}
		}
		if _, e = s.process.Write(msg); e != nil {
			break
		}
	}
	_ = conn.Close()
	sub.release()
	<-writerDone
	s.mu.Lock()
	detached := s.sub == sub
	if detached {
		s.sub = nil
	}
	exited := s.exited
	s.mu.Unlock()
	if detached && !exited {
		s.armIdleTimer()
	}
}

func (a *App) handleTerminalSessions(w http.ResponseWriter, r *http.Request) {
	type item struct {
		ID        string `json:"id"`
		Profile   string `json:"profile"`
		StartedAt string `json:"startedAt"`
		Attached  bool   `json:"attached"`
	}
	out := []item{}
	a.terminalMu.Lock()
	for _, s := range a.terminals {
		s.mu.Lock()
		if !s.exited {
			out = append(out, item{
				ID:        s.id,
				Profile:   s.profile,
				StartedAt: s.startedAt.UTC().Format(time.RFC3339),
				Attached:  s.sub != nil,
			})
		}
		s.mu.Unlock()
	}
	a.terminalMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt < out[j].StartedAt })
	writeJSON(w, map[string]any{"sessions": out, "idleTimeoutMinutes": int(terminalIdleTimeout.Minutes())})
}

func (a *App) handleTerminalStop(w http.ResponseWriter, r *http.Request) {
	var req terminalStartResponse
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, err)
		return
	}
	a.terminalMu.Lock()
	s := a.terminals[req.ID]
	delete(a.terminals, req.ID)
	a.terminalMu.Unlock()
	if s != nil {
		s.mu.Lock()
		s.stopRequested = true
		s.mu.Unlock()
		s.detachBrowser()
		_ = s.closeProcess()
		<-s.done
	}
	writeJSON(w, map[string]bool{"stopped": true})
}

func (a *App) StopTerminals() {
	a.terminalMu.Lock()
	sessions := make([]*terminalSession, 0, len(a.terminals))
	for id, s := range a.terminals {
		s.mu.Lock()
		s.stopRequested = true
		s.mu.Unlock()
		sessions = append(sessions, s)
		delete(a.terminals, id)
	}
	a.terminalMu.Unlock()
	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Add(1)
		go func(s *terminalSession) {
			defer wg.Done()
			s.detachBrowser()
			_ = s.closeProcess()
			<-s.done
		}(s)
	}
	wg.Wait()
}

func runningInWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	raw, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(raw)), "microsoft")
}
