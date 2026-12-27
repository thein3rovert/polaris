// Package auth provides session cookie authentication for /admin UIs,
// X-API-Key header auth for API endpoints, password verification, and short IDs.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/thein3rovert/polaris/pkg/web"
)

const base62 = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// ShortID generates a cryptographically random alphanumeric ID of length n.
func ShortID(n int) (string, error) {
	if n <= 0 {
		n = 10
	}
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i, b := range raw {
		out[i] = base62[int(b)%len(base62)]
	}
	return string(out), nil
}

// VerifyPassword checks candidate against expected, which may be either a
// bcrypt hash ($2a$/$2b$/$2y$) or a plaintext secret (constant-time compared).
func VerifyPassword(expected, candidate string) bool {
	if expected == "" || candidate == "" {
		return false
	}
	if strings.HasPrefix(expected, "$2a$") || strings.HasPrefix(expected, "$2b$") || strings.HasPrefix(expected, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(expected), []byte(candidate)) == nil
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(candidate)) == 1
}

// SessionStore is an in-memory HTTP session store suitable for single-user
// personal Polaris apps.
type SessionStore struct {
	mu         sync.RWMutex
	cookieName string
	ttl        time.Duration
	sessions   map[string]time.Time
}

func NewSessionStore(cookieName string, ttl time.Duration) *SessionStore {
	if cookieName == "" {
		cookieName = "polaris_session"
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	return &SessionStore{
		cookieName: cookieName,
		ttl:        ttl,
		sessions:   make(map[string]time.Time),
	}
}

func (s *SessionStore) Create(w http.ResponseWriter, r *http.Request) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := hex.EncodeToString(raw)
	exp := time.Now().Add(s.ttl)

	s.mu.Lock()
	s.sessions[token] = exp
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	})
	return nil
}

func (s *SessionStore) Valid(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName)
	if err != nil || c.Value == "" {
		return false
	}
	s.mu.RLock()
	exp, ok := s.sessions[c.Value]
	s.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
		return false
	}
	return true
}

func (s *SessionStore) Clear(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cookieName); err == nil && c.Value != "" {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// RequireAPIKey returns middleware enforcing X-API-Key (or Bearer token).
// When apiKey is empty, API write routes are disabled (403).
func RequireAPIKey(apiKey string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if apiKey == "" {
			web.WriteError(w, http.StatusForbidden, "API writes disabled (NOW_API_KEY not set)")
			return
		}
		got := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if got == "" {
			if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
				got = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
			}
		}
		if subtle.ConstantTimeCompare([]byte(apiKey), []byte(got)) != 1 {
			web.WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}
