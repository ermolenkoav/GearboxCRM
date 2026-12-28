package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/i18n"
)

const (
	sessionCookie = "gb_session"
	langCookie    = "gb_lang"
	flashCookie   = "gb_flash"
)

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	localeKey
	logKey
)

// reqLog lets inner middleware (session) annotate the access log written by the outer one.
type reqLog struct {
	id     string
	userID int64
}

// requestID returns the id of the current request (also sent as X-Request-ID).
func requestID(r *http.Request) string {
	if l, ok := r.Context().Value(logKey).(*reqLog); ok {
		return l.id
	}
	return ""
}

func newRequestID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func userFrom(r *http.Request) (domain.User, bool) {
	u, ok := r.Context().Value(userKey).(domain.User)
	return u, ok
}

func sessionFrom(r *http.Request) domain.Session {
	s, _ := r.Context().Value(sessionKey).(domain.Session)
	return s
}

func localeFrom(r *http.Request) i18n.Locale {
	if l, ok := r.Context().Value(localeKey).(i18n.Locale); ok {
		return l
	}
	return i18n.Default
}

// scope is the current master's data scope (handlers behind requireAuth only).
func scope(r *http.Request) domain.Scope {
	u, _ := userFrom(r)
	return u.Scope()
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// session resolves the session cookie and the locale (user setting → cookie → Accept-Language).
func (s *Server) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") { // no user needed: spare the query
			next.ServeHTTP(w, r)
			return
		}
		ctx := r.Context()
		loc := i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
		if c, err := r.Cookie(langCookie); err == nil {
			if l, ok := i18n.Parse(c.Value); ok {
				loc = l
			}
		}
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			u, sess, err := s.svc.Auth.Authenticate(ctx, c.Value)
			switch {
			case err == nil:
				if l, ok := ctx.Value(logKey).(*reqLog); ok {
					l.userID = u.ID
				}
				ctx = context.WithValue(ctx, userKey, u)
				ctx = context.WithValue(ctx, sessionKey, sess)
				if l, ok := i18n.Parse(u.Locale); ok {
					loc = l
				}
			case errors.Is(err, domain.ErrUnauthorized):
				s.clearSession(w)
			default: // the database is down: the user is not logged out, so no redirect to /login
				s.fail(w, r.WithContext(context.WithValue(ctx, localeKey, loc)), err)
				return
			}
		}
		ctx = context.WithValue(ctx, localeKey, loc)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// setCookie: every cookie of the app — HttpOnly, SameSite=Lax, Secure behind HTTPS. maxAge < 0 deletes.
func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	//nolint:gosec // G124: Secure is off only in dev over plain HTTP (Options.Secure = TLS enabled)
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
}

func (s *Server) setSession(w http.ResponseWriter, token string) {
	s.setCookie(w, sessionCookie, token, int((30 * 24 * time.Hour).Seconds()))
}

func (s *Server) clearSession(w http.ResponseWriter) {
	s.setCookie(w, sessionCookie, "", -1)
}

// requireAuth redirects anonymous users to the login page.
func requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := userFrom(r); !ok {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r)
	}
}

// requireAdmin answers 404 to non-admins (the section does not exist for them).
func requireAdmin(h http.HandlerFunc) http.HandlerFunc {
	return requireAuth(func(w http.ResponseWriter, r *http.Request) {
		if u, _ := userFrom(r); !u.IsAdmin() {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// maxBody caps request bodies: the app has only text forms, and /login is open to anyone.
const maxBody = 256 << 10

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "value", v, "path", r.URL.Path, "stack", string(debug.Stack()))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// logRequests writes one structured line per request (no query strings: they may hold phones).
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &codeRecorder{ResponseWriter: w, code: 200}
		info := &reqLog{id: newRequestID()}
		w.Header().Set("X-Request-ID", info.id)
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), logKey, info)))
		if strings.HasPrefix(r.URL.Path, "/static/") {
			return
		}
		attrs := []any{"request_id", info.id, "method", r.Method, "path", r.URL.Path, "code", rec.code, "ms", time.Since(start).Milliseconds()}
		if info.userID != 0 {
			attrs = append(attrs, "user", info.userID)
		}
		slog.Info("http", attrs...)
	})
}

type codeRecorder struct {
	http.ResponseWriter
	code int
}

func (c *codeRecorder) WriteHeader(code int)        { c.code = code; c.ResponseWriter.WriteHeader(code) }
func (c *codeRecorder) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// setFlash shows a one-time message on the next page.
func (s *Server) setFlash(w http.ResponseWriter, msg string) {
	s.setCookie(w, flashCookie, msg, 60)
}

// redirect answers with 303 (works for plain forms and boosted HTMX).
func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}
