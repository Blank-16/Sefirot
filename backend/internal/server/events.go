package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	ticketTTL           = 30 * time.Second
	sseHeartbeatPeriod  = 25 * time.Second
	sseDebounceDuration = 75 * time.Millisecond
	sseClientBuffer     = 64
)

type ticketRecord struct {
	purpose   string
	expiresAt time.Time
}

type ticketStore struct {
	mu      sync.Mutex
	tickets map[string]ticketRecord
}

func newTicketStore() *ticketStore {
	return &ticketStore{tickets: make(map[string]ticketRecord)}
}

func (ts *ticketStore) issue(purpose string) (string, error) {
	id, err := randomToken()
	if err != nil {
		return "", err
	}
	now := time.Now()
	ts.mu.Lock()
	for k, rec := range ts.tickets {
		if now.After(rec.expiresAt) {
			delete(ts.tickets, k)
		}
	}
	ts.tickets[id] = ticketRecord{purpose: purpose, expiresAt: now.Add(ticketTTL)}
	ts.mu.Unlock()
	return id, nil
}

func (ts *ticketStore) consume(id, purpose string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	rec, ok := ts.tickets[id]
	if !ok {
		return false
	}
	delete(ts.tickets, id)
	return rec.purpose == purpose && !now.After(rec.expiresAt)
}

type VaultEvent struct {
	Type      string `json:"type"`
	Path      string `json:"path,omitempty"`
	Timestamp string `json:"timestamp"`
}

type eventKey struct {
	eventType string
	path      string
}

type eventClient struct {
	ch   chan VaultEvent
	done chan struct{}
}

type eventHub struct {
	mu      sync.Mutex
	clients map[*eventClient]struct{}
	pending map[eventKey]*time.Timer
	closed  bool
}

func newEventHub() *eventHub {
	return &eventHub{
		clients: make(map[*eventClient]struct{}),
		pending: make(map[eventKey]*time.Timer),
	}
}

func (h *eventHub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	for k, t := range h.pending {
		t.Stop()
		delete(h.pending, k)
	}
	clients := make([]*eventClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
		delete(h.clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		close(c.done)
	}
}

func (h *eventHub) subscribe() (*eventClient, bool) {
	c := &eventClient{ch: make(chan VaultEvent, sseClientBuffer), done: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false
	}
	h.clients[c] = struct{}{}
	return c, true
}

func (h *eventHub) unsubscribe(c *eventClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *eventHub) Broadcast(eventType, relPath string) {
	if h == nil || eventType == "" {
		return
	}
	key := eventKey{eventType: eventType, path: relPath}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	if old, ok := h.pending[key]; ok {
		old.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(sseDebounceDuration, func() {
		h.mu.Lock()
		if h.closed || h.pending[key] != timer {
			h.mu.Unlock()
			return
		}
		delete(h.pending, key)
		evt := VaultEvent{
			Type:      eventType,
			Path:      relPath,
			Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		}
		clients := make([]*eventClient, 0, len(h.clients))
		for c := range h.clients {
			clients = append(clients, c)
		}
		h.mu.Unlock()

		for _, c := range clients {
			select {
			case c.ch <- evt:
			default:
			}
		}
	})
	h.pending[key] = timer
	h.mu.Unlock()
}

func (a *App) emitEvent(eventType, relPath string) {
	if a.events != nil {
		a.events.Broadcast(eventType, relPath)
	}
}

func (a *App) handleEventsTicket(w http.ResponseWriter, r *http.Request) {
	ticket, err := a.tickets.issue("events")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"ticket": ticket, "expiresInSeconds": int(ticketTTL.Seconds())})
}

func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	headerToken := strings.TrimSpace(r.Header.Get("X-Vault-Token"))
	authed := tokenEqual(headerToken, a.token)
	if !authed {
		ticket := r.URL.Query().Get("ticket")
		authed = a.tickets.consume(ticket, "events")
	}
	if !authed {
		jsonError(w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		jsonError(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}
	client, ok := a.events.subscribe()
	if !ok {
		jsonError(w, http.StatusServiceUnavailable, errors.New("server shutting down"))
		return
	}
	defer a.events.unsubscribe(client)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(sseHeartbeatPeriod)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-client.done:
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case evt := <-client.ch:
			data, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
