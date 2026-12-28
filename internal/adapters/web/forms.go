package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"gearboxcrm/internal/domain"
)

// form wraps parsed form values and collects parse errors as field errors.
type form struct {
	r  *http.Request
	fe domain.FieldErrors
}

func parseForm(r *http.Request) *form {
	_ = r.ParseForm()
	return &form{r: r, fe: domain.FieldErrors{}}
}

// str returns a trimmed value without bytes PostgreSQL text cannot hold (NUL, broken UTF-8).
func (f *form) str(k string) string {
	v := strings.ReplaceAll(f.r.PostForm.Get(k), "\x00", "")
	return strings.TrimSpace(strings.ToValidUTF8(v, ""))
}

func (f *form) bool(k string) bool { v := f.str(k); return v == "on" || v == "true" || v == "1" }

func (f *form) id(k string) int64 {
	n, _ := strconv.ParseInt(f.str(k), 10, 64)
	return n
}

func (f *form) ids(k string) []int64 {
	var out []int64
	for _, v := range f.r.PostForm[k] {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (f *form) money(k string, required bool) *domain.Money {
	v := f.str(k)
	if v == "" {
		if required {
			f.fe.Add(k, "err.required")
		}
		return nil
	}
	m, err := domain.ParseMoney(v)
	if err != nil || m < 0 {
		f.fe.Add(k, "err.number")
		return nil
	}
	return &m
}

func (f *form) qty(k string, required bool) domain.Qty {
	v := f.str(k)
	if v == "" {
		if required {
			f.fe.Add(k, "err.required")
		}
		return 0
	}
	q, err := domain.ParseQty(v)
	if err != nil || q < 0 {
		f.fe.Add(k, "err.number")
		return 0
	}
	return q
}

func (f *form) int64Ptr(k string) *int64 {
	v := strings.ReplaceAll(f.str(k), " ", "")
	if v == "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		f.fe.Add(k, "err.number")
		return nil
	}
	return &n
}

func (f *form) float(k string, def float64) float64 {
	v := strings.ReplaceAll(f.str(k), ",", ".")
	if v == "" {
		return def
	}
	x, err := strconv.ParseFloat(v, 64)
	if err != nil {
		f.fe.Add(k, "err.number")
		return def
	}
	return x
}

func (f *form) date(k string) time.Time {
	v := f.str(k)
	if v == "" {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		f.fe.Add(k, "err.date")
	}
	return t
}

// speed reads a value with its unit selector (<k>_unit = mps|fps).
func (f *form) speed(k string) *domain.Speed {
	v := strings.ReplaceAll(f.str(k), ",", ".")
	if v == "" {
		return nil
	}
	x, err := strconv.ParseFloat(v, 64)
	if err != nil || x <= 0 {
		f.fe.Add(k, "err.speed")
		return nil
	}
	s := domain.Speed(x)
	if f.str(k+"_unit") == "fps" {
		s = domain.SpeedFromFPS(x)
	}
	return &s
}

func (f *form) err() error { return f.fe.Err() }

// pathID reads a numeric path value.
func pathID(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n
}

func queryInt(r *http.Request, name string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil {
		return n
	}
	return def
}
