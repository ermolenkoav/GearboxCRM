// Package i18n provides message catalogs (ru, en), plural rules and locale-aware
// formatting of dates, numbers and money. No external i18n library: a catalog is
// a flat map loaded from TOML (nested tables become dotted keys).
package i18n

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"golang.org/x/text/language"
)

type Locale string

const (
	RU Locale = "ru"
	EN Locale = "en"
)

var Supported = []Locale{RU, EN}

const Default = RU

// Parse returns a supported locale or ok=false.
func Parse(s string) (Locale, bool) {
	switch l := Locale(strings.ToLower(strings.TrimSpace(s))); l {
	case RU, EN:
		return l, true
	}
	return Default, false
}

var matcher = language.NewMatcher([]language.Tag{language.Russian, language.English})

// FromAcceptLanguage picks the best supported locale for an Accept-Language header.
func FromAcceptLanguage(h string) Locale {
	tags, _, err := language.ParseAcceptLanguage(h)
	if err != nil || len(tags) == 0 {
		return Default
	}
	_, idx, conf := matcher.Match(tags...)
	if conf == language.No {
		return Default
	}
	return Supported[idx]
}

// Bundle holds catalogs for all locales.
type Bundle struct {
	cat    map[Locale]map[string]string
	strict bool // dev: missing keys render as ⟦key⟧
}

// Load reads <dir>/<locale>.toml for every supported locale.
func Load(fsys fs.FS, dir string, strict bool) (*Bundle, error) {
	b := &Bundle{cat: map[Locale]map[string]string{}, strict: strict}
	for _, l := range Supported {
		var raw map[string]any
		if _, err := toml.DecodeFS(fsys, path.Join(dir, string(l)+".toml"), &raw); err != nil {
			return nil, fmt.Errorf("i18n %s: %w", l, err)
		}
		m := map[string]string{}
		flatten("", raw, m)
		b.cat[l] = m
	}
	return b, nil
}

func flatten(prefix string, in map[string]any, out map[string]string) {
	for k, v := range in {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch t := v.(type) {
		case map[string]any:
			flatten(key, t, out)
		case string:
			out[key] = t
		default:
			out[key] = fmt.Sprint(t)
		}
	}
}

// Keys returns all keys of a locale (for completeness tests).
func (b *Bundle) Keys(l Locale) []string {
	ks := make([]string, 0, len(b.cat[l]))
	for k := range b.cat[l] {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func (b *Bundle) Has(l Locale, key string) bool { _, ok := b.cat[l][key]; return ok }

// T translates key; args fill fmt verbs in the message.
func (b *Bundle) T(l Locale, key string, args ...any) string {
	msg, ok := b.cat[l][key]
	if !ok {
		if b.strict {
			return "⟦" + key + "⟧"
		}
		if msg, ok = b.cat[Default][key]; !ok {
			return key
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// N translates a plural message: key.one / key.few / key.many (ru) or key.one / key.other (en);
// the message receives n as its first argument.
func (b *Bundle) N(l Locale, key string, n int64, args ...any) string {
	return b.T(l, key+"."+pluralForm(l, n), append([]any{n}, args...)...)
}

func pluralForm(l Locale, n int64) string {
	if n < 0 {
		n = -n
	}
	if l == RU {
		switch {
		case n%10 == 1 && n%100 != 11:
			return "one"
		case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
			return "few"
		default:
			return "many"
		}
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

// Date formats a calendar date.
func Date(l Locale, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if l == RU {
		return t.Format("02.01.2006")
	}
	return t.Format("2006-01-02")
}

func DateTime(l Locale, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if l == RU {
		return t.Format("02.01.2006 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// Number formats a fixed-point value v / 10^scale, trimming trailing fractional zeros
// down to minFrac digits.
func Number(l Locale, v int64, scale, minFrac int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	pow := int64(1)
	for range scale {
		pow *= 10
	}
	intPart, frac := v/pow, v%pow
	fs := ""
	if scale > 0 {
		fs = fmt.Sprintf("%0*d", scale, frac)
		for len(fs) > minFrac && strings.HasSuffix(fs, "0") {
			fs = fs[:len(fs)-1]
		}
	}
	group, dec := " ", ","
	if l == EN {
		group, dec = ",", "."
	}
	s := groupDigits(strconv.FormatInt(intPart, 10), group)
	if fs != "" {
		s += dec + fs
	}
	if neg {
		s = "−" + s
	}
	return s
}

func groupDigits(s, sep string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteString(sep)
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// Money formats kopecks as rubles: "1 234,50 ₽" / "₽1,234.50"; whole rubles drop the kopecks.
func Money(l Locale, kopecks int64) string {
	minFrac := 2
	if kopecks%100 == 0 {
		minFrac = 0
	}
	n := Number(l, kopecks, 2, minFrac)
	if l == EN {
		if strings.HasPrefix(n, "−") {
			return "−₽" + strings.TrimPrefix(n, "−")
		}
		return "₽" + n
	}
	return n + " ₽"
}
