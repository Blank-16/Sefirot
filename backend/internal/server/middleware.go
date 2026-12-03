package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const DefaultAllowedHosts = "127.0.0.1,localhost"

var devCORSOrigins = map[string]bool{
	"http://127.0.0.1:3000": true,
	"http://localhost:3000": true,
}

func IsLoopbackBind(bind string) bool {
	b := strings.TrimSpace(bind)
	if b == "" {
		return true
	}
	if strings.EqualFold(b, "localhost") {
		return true
	}
	ip := net.ParseIP(b)
	return ip != nil && ip.IsLoopback()
}

func ValidateBindAndToken(bind, token string) (effectiveToken string, isLoopback bool, err error) {
	isLoopback = IsLoopbackBind(bind)
	trimmedToken := strings.TrimSpace(token)
	if !isLoopback && trimmedToken == "" {
		return "", false, errors.New("refusing to bind to non-loopback address without --token or SEFIROT_TOKEN")
	}
	if trimmedToken == "" {
		effectiveToken, err = randomToken()
		if err != nil {
			return "", isLoopback, err
		}
		return effectiveToken, isLoopback, nil
	}
	return trimmedToken, isLoopback, nil
}

func ParseAllowedHosts(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		raw = DefaultAllowedHosts
	}
	seen := make(map[string]bool)
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		h := strings.ToLower(strings.TrimSpace(part))
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	if len(out) == 0 {
		return []string{"127.0.0.1", "localhost"}
	}
	return out
}

func isDefaultLoopbackHosts(hosts []string) bool {
	for _, h := range hosts {
		if h != "127.0.0.1" && h != "localhost" && h != "::1" && h != "[::1]" {
			return false
		}
	}
	return true
}

func splitHostOptionalPort(hostHeader string) (host, port string, hasPort bool, ok bool) {
	if strings.TrimSpace(hostHeader) == "" {
		return "", "", false, false
	}
	if strings.Contains(hostHeader, ":") {
		if h, p, err := net.SplitHostPort(hostHeader); err == nil {
			return strings.ToLower(h), p, true, true
		}
		// Bare IPv6 without brackets/port or bracketed IPv6 without port.
		trimmed := strings.TrimSuffix(strings.TrimPrefix(hostHeader, "["), "]")
		if net.ParseIP(trimmed) != nil {
			return strings.ToLower(trimmed), "", false, true
		}
		return "", "", false, false
	}
	return strings.ToLower(hostHeader), "", false, true
}

func hostAllowed(hostHeader string, port int, allowedHosts []string, strictLoopback bool) bool {
	reqHost, reqPort, hasPort, ok := splitHostOptionalPort(hostHeader)
	if !ok {
		return false
	}
	wantPort := strconv.Itoa(port)
	if strictLoopback {
		if !hasPort || reqPort != wantPort {
			return false
		}
		for _, allowed := range allowedHosts {
			if reqHost == allowed {
				return true
			}
		}
		return false
	}
	for _, allowed := range allowedHosts {
		if aHost, aPort, aHasPort, aOK := splitHostOptionalPort(allowed); aOK && aHasPort {
			if reqHost == aHost && hasPort && reqPort == aPort {
				return true
			}
			continue
		}
		if reqHost == allowed {
			return true
		}
	}
	return false
}

func localOnly(next http.Handler, port int) http.Handler {
	return hostAndOriginGuard(next, port, []string{"127.0.0.1", "localhost"}, true, false)
}

func hostAndOriginGuard(next http.Handler, port int, allowedHosts []string, strictLoopback bool, devCORS bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host, port, allowedHosts, strictLoopback) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		publicAsset := (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(r.URL.Path, "/vendor/")
		origin := r.Header.Get("Origin")
		if origin != "" && !publicAsset {
			if devCORS && devCORSOrigins[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Vault-Token")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			} else {
				u, err := url.Parse(origin)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "cross-origin request blocked", http.StatusForbidden)
					return
				}
			}
		} else if devCORS && r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) allowedOrigin(origin string) bool {
	if a.devCORS && devCORSOrigins[origin] {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if a.strictLoopback {
		if u.Scheme != "http" {
			return false
		}
	} else if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return hostAllowed(u.Host, a.port, a.allowedHosts, a.strictLoopback)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.hasValidToken(r) {
			jsonError(w, http.StatusUnauthorized, errors.New("unauthorized"))
			return
		}
		next(w, r)
	}
}

func (a *App) requireTokenIfNonLoopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.isLoopback && !a.hasValidToken(r) {
			jsonError(w, http.StatusUnauthorized, errors.New("unauthorized"))
			return
		}
		next(w, r)
	}
}

func (a *App) hasValidToken(r *http.Request) bool {
	return tokenEqual(strings.TrimSpace(r.Header.Get("X-Vault-Token")), a.token)
}

func tokenEqual(got, expected string) bool {
	if len(expected) == 0 || len(got) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func decodeJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("request body must contain one JSON value")
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, status int, err error) {
	writeJSONStatus(w, status, map[string]string{"error": err.Error()})
}

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
