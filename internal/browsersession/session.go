// Package browsersession identifies a browser session for interactive features.
// Sessions are not authenticated user identities.
package browsersession

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type contextKey struct{}

func FromContext(ctx context.Context) string {
	id, _ := ctx.Value(contextKey{}).(string)
	return id
}

type Manager struct{ key [32]byte }

func New() *Manager {
	m := &Manager{}
	if _, err := rand.Read(m.key[:]); err != nil {
		panic("cannot initialize browser sessions")
	}
	return m
}

func (m *Manager) sign(id string) string {
	h := hmac.New(sha256.New, m.key[:])
	h.Write([]byte(id))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
func (m *Manager) verify(cookie string) string {
	id, sig, ok := strings.Cut(cookie, ".")
	if !ok || len(id) != 43 || !hmac.Equal([]byte(sig), []byte(m.sign(id))) {
		return ""
	}
	return id
}

// loopbackHTTP permits plain HTTP only for the local lab. All other cookies
// require HTTPS, including when TLS terminates at a reverse proxy.
func loopbackHTTP(r *http.Request) bool {
	if r.TLS != nil {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

const cookieName = "alwayson_browser_session"

func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id string
		if c, err := r.Cookie(cookieName); err == nil {
			id = m.verify(c.Value)
		}
		// Only the UI entry point establishes sessions. API requests cannot
		// silently replace a missing session during confirmation.
		if id == "" && r.Method == http.MethodGet && r.URL.Path == "/" {
			var b [32]byte
			if _, err := rand.Read(b[:]); err != nil {
				http.Error(w, "session unavailable", http.StatusInternalServerError)
				return
			}
			id = base64.RawURLEncoding.EncodeToString(b[:])
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id + "." + m.sign(id), Path: "/", HttpOnly: true, Secure: !loopbackHTTP(r), SameSite: http.SameSiteStrictMode, MaxAge: int((12 * time.Hour) / time.Second)})
		}
		if id != "" {
			r = r.WithContext(context.WithValue(r.Context(), contextKey{}, id))
		}
		next.ServeHTTP(w, r)
	})
}

// SameOrigin requires the browser origin to match the request authority and
// scheme. Non-loopback HTTP connections are expected to terminate TLS upstream.
func SameOrigin(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || !strings.EqualFold(u.Host, r.Host) {
		return false
	}
	if loopbackHTTP(r) {
		return u.Scheme == "http"
	}
	return u.Scheme == "https"
}
