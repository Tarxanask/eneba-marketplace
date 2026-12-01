// Package httpx holds the small amount of HTTP plumbing the handlers share.
package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Error is an error that is safe to show to the client.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func Err(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

var ErrNotFound = Err(http.StatusNotFound, "not_found", "We couldn't find that.")

type Handler func(w http.ResponseWriter, r *http.Request) error

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	err := h(w, r)
	if err == nil {
		return
	}
	var e *Error
	if !errors.As(err, &e) {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		e = Err(http.StatusInternalServerError, "internal", "Something went wrong on our side.")
	}
	_ = JSON(w, e.Status, map[string]any{"error": e})
}

func JSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return Err(http.StatusBadRequest, "bad_json", "The request body is not valid.")
	}
	return nil
}

// CSRF guards cookie-authenticated writes: they must be JSON and, when the browser sends an
// Origin, it must be this host or the configured frontend. Cookies are SameSite=Lax as well.
func CSRF(allowed string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		ok := ct == "application/json"
		if o := r.Header.Get("Origin"); ok && o != "" && o != allowed {
			u, err := url.Parse(o)
			ok = err == nil && u.Host == r.Host
		}
		if !ok {
			_ = JSON(w, http.StatusForbidden, map[string]any{"error": Err(403, "forbidden", "Request rejected.")})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Limiter is a fixed-window counter kept in memory. Fine for one instance;
// with several it would move to Redis or Postgres.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hit
}

type hit struct {
	n     int
	reset time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, hits: map[string]*hit{}}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 10_000 {
		for k, h := range l.hits {
			if now.After(h.reset) {
				delete(l.hits, k)
			}
		}
	}
	h := l.hits[key]
	if h == nil || now.After(h.reset) {
		h = &hit{reset: now.Add(l.window)}
		l.hits[key] = h
	}
	h.n++
	return h.n <= l.max
}

// ClientIP uses the last X-Forwarded-For hop, the one our own proxy appended;
// earlier hops are whatever the client typed.
func ClientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		parts := strings.Split(f, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
