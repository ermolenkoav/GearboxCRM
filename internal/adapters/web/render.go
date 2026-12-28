package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/i18n"
)

//go:embed templates static i18n
var assets embed.FS

// Renderer holds a parsed template set per locale and page: layout + partials + page.
type Renderer struct {
	pages  map[i18n.Locale]map[string]*template.Template
	bundle *i18n.Bundle
	tz     *time.Location // moments (status log, stock moves, sessions) are shown in it
}

func NewRenderer(strict bool, tz *time.Location) (*Renderer, error) {
	bundle, err := i18n.Load(assets, "i18n", strict)
	if err != nil {
		return nil, err
	}
	r := &Renderer{pages: map[i18n.Locale]map[string]*template.Template{}, bundle: bundle, tz: tz}
	partials, err := fs.Glob(assets, "templates/partials/*.html")
	if err != nil {
		return nil, err
	}
	var pages []string
	err = fs.WalkDir(assets, "templates/pages", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".html") {
			pages = append(pages, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, loc := range i18n.Supported {
		r.pages[loc] = map[string]*template.Template{}
		for _, p := range pages {
			name := strings.TrimSuffix(strings.TrimPrefix(p, "templates/pages/"), ".html")
			files := append([]string{"templates/layout.html"}, partials...)
			t, err := template.New(path.Base(p)).Funcs(r.funcs(loc)).ParseFS(assets, append(files, p)...)
			if err != nil {
				return nil, fmt.Errorf("template %s: %w", name, err)
			}
			r.pages[loc][name] = t
		}
	}
	return r, nil
}

func (r *Renderer) Bundle() *i18n.Bundle { return r.bundle }

//nolint:gocognit // a flat FuncMap: the closures are independent, their complexity just adds up
func (r *Renderer) funcs(loc i18n.Locale) template.FuncMap {
	b := r.bundle
	l := string(loc)
	return template.FuncMap{
		"t":     func(key string, args ...any) string { return b.T(loc, key, args...) },
		"n":     func(key string, n any, args ...any) string { return b.N(loc, key, toInt64(n), args...) },
		"money": func(m domain.Money) string { return i18n.Money(loc, int64(m)) },
		"num":   func(q domain.Qty) string { return i18n.Number(loc, int64(q), 3, 0) },
		"qty": func(q domain.Qty, u domain.Unit) string {
			return i18n.Number(loc, int64(q), 3, 0) + " " + b.T(loc, "unit."+string(u))
		},
		"int": func(n any) string { return i18n.Number(loc, toInt64(n), 0, 0) },
		"pct": func(f float64) string { return i18n.Number(loc, int64(math.Round(f*10)), 1, 0) + "%" },
		"date": func(t any) string {
			switch v := t.(type) {
			case time.Time:
				return i18n.Date(loc, v)
			case *time.Time:
				if v != nil {
					return i18n.Date(loc, *v)
				}
			}
			return ""
		},
		"datetime": func(t time.Time) string { return i18n.DateTime(loc, t.In(r.tz)) },
		"isodate": func(t any) string {
			switch v := t.(type) {
			case time.Time:
				if !v.IsZero() {
					return v.Format("2006-01-02")
				}
			case *time.Time:
				if v != nil {
					return v.Format("2006-01-02")
				}
			}
			return ""
		},
		"month": func(t time.Time) string { return b.T(loc, fmt.Sprintf("month.%d", t.Month())) },
		"speed": func(s *domain.Speed) string {
			if s == nil {
				return "—"
			}
			return fmt.Sprintf("%s %s · %s fps", i18n.Number(loc, int64(math.Round(s.MPS()*100)), 2, 0), b.T(loc, "unit.mps"),
				i18n.Number(loc, int64(s.FPS()), 0, 0))
		},
		"joules": func(s *domain.Speed, mass float64) string {
			if s == nil {
				return ""
			}
			return i18n.Number(loc, int64(math.Round(s.Joules(mass)*100)), 2, 0) + " " + b.T(loc, "unit.j")
		},
		"mps": func(s *domain.Speed) string {
			if s == nil {
				return ""
			}
			return fmt.Sprintf("%.2f", s.MPS())
		},
		"status": func(s domain.OrderStatus) string { return b.T(loc, "status."+string(s)) },
		"category": func(code *string, cats map[string]domain.PartCategory) string {
			if code == nil {
				return ""
			}
			if c, ok := cats[*code]; ok {
				return c.Name(l)
			}
			return *code
		},
		"catname": func(c domain.PartCategory) string { return c.Name(l) },
		"catByCode": func(code string, cats map[string]domain.PartCategory) string {
			if c, ok := cats[code]; ok {
				return c.Name(l)
			}
			return code
		},
		"moneyIn": func(m domain.Money) string { return trimZeros(fmt.Sprintf("%d.%02d", int64(m)/100, abs(int64(m))%100)) },
		"qtyIn":   func(q domain.Qty) string { return trimZeros(fmt.Sprintf("%d.%03d", int64(q)/1000, abs(int64(q))%1000)) },
		"locale":  func() string { return l },
		"deref": func(p *int64) int64 {
			if p == nil {
				return 0
			}
			return *p
		},
		"derefStr": func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		},
		"has": func(ids []int64, id int64) bool {
			for _, x := range ids {
				if x == id {
					return true
				}
			}
			return false
		},
		"add": func(a, b int) int { return a + b },
		"seq": func(n int) []int {
			s := make([]int, n)
			for i := range s {
				s[i] = i + 1
			}
			return s
		},
		"query": func(v url.Values, k string, val any) string {
			c := url.Values{}
			for kk, vv := range v {
				c[kk] = vv
			}
			c.Set(k, fmt.Sprint(val))
			return "?" + c.Encode()
		},
		"bar": func(v, max domain.Money) int {
			if max <= 0 || v <= 0 {
				return 0
			}
			return int(math.Round(float64(v) * 100 / float64(max)))
		},
		"financeChart": financeChart,
		"dec":          func(f float64) string { return i18n.Number(loc, int64(math.Round(f*10)), 1, 0) },
		"round":        func(f float64) int64 { return int64(math.Round(f)) },
		"shotsIn": func(p *int64) string {
			if p == nil {
				return ""
			}
			return strconv.FormatInt(*p, 10)
		},
		"monthShort": func(m int) string { return b.T(loc, fmt.Sprintf("month_short.%d", m)) },
		"dict": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[fmt.Sprint(kv[i])] = kv[i+1]
			}
			return m
		},
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func trimZeros(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func toInt64(n any) int64 {
	switch v := n.(type) {
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case *int64:
		if v != nil {
			return *v
		}
	case domain.Qty:
		return int64(v) / domain.QtyScale
	}
	return 0
}

// View is the data passed to every template.
type View struct {
	User    *domain.User
	Locale  string
	Path    string
	Title   string
	Flash   string
	Errors  domain.FieldErrors
	Error   string // general error (i18n key already translated)
	Form    url.Values
	Query   url.Values
	Data    any
	Version string
	Nav     string
}

// Err returns the translated error key for a field (templates: {{.Err "phone"}}).
func (v View) Err(field string) string { return v.Errors[field] }

// Val returns the submitted value of a field.
func (v View) Val(field string) string { return v.Form.Get(field) }

// ValOr returns the submitted value if the field was submitted (re-render after an
// error keeps what the user typed), otherwise def (the stored value).
func (v View) ValOr(field, def string) string {
	if vs, ok := v.Form[field]; ok && len(vs) > 0 {
		return vs[0]
	}
	return def
}

func (s *Server) view(r *http.Request, nav string, data any) View {
	v := View{Locale: string(localeFrom(r)), Path: r.URL.Path, Query: r.URL.Query(), Data: data, Version: s.version, Nav: nav,
		Form: url.Values{}}
	if u, ok := userFrom(r); ok {
		v.User = &u
	}
	if c, err := r.Cookie(flashCookie); err == nil {
		v.Flash = s.T(r, c.Value) // flash cookies carry i18n keys (ASCII)
	}
	return v
}

// render writes a full page (or, for non-boosted HTMX requests, just the "content" block).
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, v View) {
	block := "layout"
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" && r.Header.Get("HX-Target") == "main" {
		block = "content"
	}
	s.exec(w, r, status, page, block, v)
}

// fragment renders a named block of a page (HTMX partial update).
func (s *Server) fragment(w http.ResponseWriter, r *http.Request, status int, page, block string, v View) {
	s.exec(w, r, status, page, block, v)
}

func (s *Server) exec(w http.ResponseWriter, r *http.Request, status int, page, block string, v View) {
	loc := localeFrom(r)
	t, ok := s.tpl.pages[loc][page]
	if !ok {
		slog.Error("unknown page", "page", page)
		http.Error(w, "template not found", http.StatusInternalServerError)
		return
	}
	v.Errors = translateErrors(s.tpl.bundle, loc, v.Errors)
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, block, v); err != nil {
		slog.Error("render", "page", page, "block", block, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	if v.Flash != "" {
		s.setCookie(w, flashCookie, "", -1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// personal data, and one URL answers with a page or a fragment: nothing to keep in caches
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// T translates for the request's locale (for flashes and CSV headers).
func (s *Server) T(r *http.Request, key string, args ...any) string {
	return s.tpl.bundle.T(localeFrom(r), key, args...)
}

func qtyText(loc i18n.Locale, q domain.Qty) string { return i18n.Number(loc, int64(q), 3, 0) }

// literalPrefix marks a field error that is already translated (a message with
// arguments); every other value is an i18n key.
const literalPrefix = "\x00"

// literal wraps an already translated message for domain.FieldErrors.
func literal(msg string) string { return literalPrefix + msg }

func translateErrors(b *i18n.Bundle, loc i18n.Locale, fe domain.FieldErrors) domain.FieldErrors {
	if fe == nil {
		return nil
	}
	out := domain.FieldErrors{}
	for field, v := range fe {
		if msg, ok := strings.CutPrefix(v, literalPrefix); ok {
			out[field] = msg
		} else {
			out[field] = b.T(loc, v) // default-locale fallback, ⟦key⟧ in strict mode
		}
	}
	return out
}
