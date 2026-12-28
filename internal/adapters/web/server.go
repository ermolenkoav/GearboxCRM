// Package web is the HTTP adapter: handlers, middleware, templates (HTMX).
package web

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/bootstrap"
	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/metrics"
)

type Server struct {
	svc     *bootstrap.Services
	tpl     *Renderer
	secure  bool // Secure cookies (HTTPS)
	version string
	clock   app.Clock
}

type Options struct {
	Secure  bool
	Dev     bool
	Version string
	Clock   app.Clock
}

func New(svc *bootstrap.Services, o Options) (*Server, error) {
	tpl, err := NewRenderer(o.Dev, o.Clock.Now().Location())
	if err != nil {
		return nil, err
	}
	return &Server{svc: svc, tpl: tpl, secure: o.Secure, version: o.Version, clock: o.Clock}, nil
}

// Handler is the public application (behind TLS in prod).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, static, "favicon.ico")
	})
	mux.HandleFunc("GET /manifest.webmanifest", s.manifest)

	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /logout", requireAuth(s.logout))
	mux.HandleFunc("POST /locale", s.setLocale)

	mux.HandleFunc("GET /{$}", requireAuth(s.home))
	mux.HandleFunc("GET /profile", requireAuth(s.profile))
	mux.HandleFunc("POST /profile/password", requireAuth(s.changePassword))
	mux.HandleFunc("POST /profile/sessions/{id}/revoke", requireAuth(s.revokeSession))
	mux.HandleFunc("POST /profile/sessions/revoke-others", requireAuth(s.revokeOtherSessions))

	mux.HandleFunc("GET /admin/users", requireAdmin(s.users))
	mux.HandleFunc("POST /admin/users", requireAdmin(s.createUser))
	mux.HandleFunc("POST /admin/users/{id}/active", requireAdmin(s.setUserActive))
	mux.HandleFunc("POST /admin/users/{id}/password", requireAdmin(s.resetPassword))

	s.clientRoutes(mux)
	s.catalogRoutes(mux)
	s.stockRoutes(mux)
	s.orderRoutes(mux)
	s.analyticsRoutes(mux)

	var h http.Handler = mux
	h = http.NewCrossOriginProtection().Handler(h)
	h = s.session(h)
	h = limitBody(h)
	h = securityHeaders(h)
	h = logRequests(h)
	h = metrics.Instrument(mux, h)
	return recoverer(h)
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	_, _ = w.Write([]byte(`{"name":"GearboxCRM","short_name":"Gearbox","start_url":"/","display":"standalone",` +
		`"background_color":"#f4f7fb","theme_color":"#1565c0","icons":[` +
		`{"src":"/static/icons/icon-192.png","sizes":"192x192","type":"image/png"},` +
		`{"src":"/static/icons/icon-256.png","sizes":"256x256","type":"image/png"}]}`))
}

// fail maps a use-case error to a response. Field errors are handled by callers
// (they re-render forms); everything here is a page-level error.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ins *domain.InsufficientStockError
	switch {
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrForbidden):
		s.errorPage(w, r, http.StatusNotFound, "err.not_found")
	case errors.Is(err, domain.ErrConflict):
		s.errorPage(w, r, http.StatusConflict, "err.in_use")
	case errors.Is(err, domain.ErrFrozen):
		s.errorPage(w, r, http.StatusConflict, "err.frozen")
	case errors.Is(err, domain.ErrReplaced):
		s.errorPage(w, r, http.StatusConflict, "err.reopen_replaced")
	case errors.Is(err, domain.ErrInvalidStatus):
		s.errorPage(w, r, http.StatusConflict, "err.invalid_status")
	case errors.As(err, &ins):
		s.errorPage(w, r, http.StatusConflict, "err.insufficient")
	default:
		slog.Error("request failed", "request_id", requestID(r), "path", r.URL.Path, "err", err)
		s.errorPage(w, r, http.StatusInternalServerError, "err.internal")
	}
}

func (s *Server) errorPage(w http.ResponseWriter, r *http.Request, code int, key string) {
	if r.Header.Get("HX-Request") == "true" {
		// a fragment request (e.g. the order's work block) must not get a page nested inside it
		w.Header().Set("HX-Retarget", "body")
		w.Header().Set("HX-Reswap", "innerHTML")
	}
	v := s.view(r, "", nil)
	if code >= 500 {
		v.Data = requestID(r) // shown on the page: the user can quote it, the log has it
	}
	v.Error = s.T(r, key)
	v.Title = v.Error
	s.render(w, r, code, "error", v)
}

// userMessage turns known errors into an inline message for HTMX fragments.
func (s *Server) userMessage(r *http.Request, err error) (string, bool) {
	var ins *domain.InsufficientStockError
	switch {
	case errors.As(err, &ins):
		avail := s.T(r, "unit."+string(ins.Unit))
		return s.T(r, "err.insufficient_detail", ins.PartName, qtyText(localeFrom(r), ins.Available)+" "+avail), true
	case errors.Is(err, domain.ErrFrozen):
		return s.T(r, "err.frozen"), true
	case errors.Is(err, domain.ErrReplaced):
		return s.T(r, "err.reopen_replaced"), true
	case errors.Is(err, domain.ErrConflict):
		return s.T(r, "err.in_use"), true
	case errors.Is(err, domain.ErrInvalidStatus):
		return s.T(r, "err.invalid_status"), true
	}
	return "", false
}

func isFieldErr(err error) (domain.FieldErrors, bool) {
	var fe domain.FieldErrors
	ok := errors.As(err, &fe)
	return fe, ok
}

func isDuplicateClient(err error) (*app.DuplicateClientError, bool) {
	var d *app.DuplicateClientError
	ok := errors.As(err, &d)
	return d, ok
}

func backTo(r *http.Request, def string) string {
	if ref := r.Header.Get("Referer"); ref != "" {
		if i := strings.Index(ref, "://"); i >= 0 {
			if j := strings.Index(ref[i+3:], "/"); j >= 0 {
				return ref[i+3+j:]
			}
		}
	}
	return def
}
