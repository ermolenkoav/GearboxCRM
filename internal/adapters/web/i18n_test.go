package web

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/i18n"
)

var (
	reTpl    = regexp.MustCompile(`[{(]-? *t "([a-z_.0-9]+)"`)
	rePlural = regexp.MustCompile(`\bn "([a-z_.0-9]+)"`)
	reGoT    = regexp.MustCompile(`T\(r, "([a-z_.0-9]+)"`)
	reGoKey  = regexp.MustCompile(`"((?:err|flash)\.[a-z_]+)"`)
)

var pluralForms = map[i18n.Locale][]string{i18n.RU: {"one", "few", "many"}, i18n.EN: {"one", "other"}}

// usedKeys collects keys referenced statically by templates and Go code, plus the
// dynamic families (statuses, units, kinds, roles, moves, months).
func usedKeys(t *testing.T) (plain, plural map[string]bool) {
	t.Helper()
	plain, plural = map[string]bool{}, map[string]bool{}
	err := fs.WalkDir(assets, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(assets, p)
		for _, m := range reTpl.FindAllStringSubmatch(string(b), -1) {
			plain[m[1]] = true
		}
		for _, m := range rePlural.FindAllStringSubmatch(string(b), -1) {
			plural[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, _ := os.ReadFile(p)
		for _, re := range []*regexp.Regexp{reGoT, reGoKey} {
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				plain[m[1]] = true
			}
		}
		return nil
	})
	for _, st := range allStatuses {
		plain["status."+string(st)] = true
	}
	for _, u := range append(domain.Units, "mps", "j") {
		plain["unit."+string(u)] = true
	}
	for _, k := range []string{"kind.component", "kind.consumable", "role.admin", "role.master",
		"move.receipt", "move.consume", "move.return", "move.adjust"} {
		plain[k] = true
	}
	for m := 1; m <= 12; m++ {
		plain[fmt.Sprintf("month.%d", m)] = true
		plain[fmt.Sprintf("month_short.%d", m)] = true
	}
	for k := range plain { // prefixes of dynamic keys ("unit."+u, "kind."+k): their families are listed above
		if strings.HasSuffix(k, ".") {
			delete(plain, k)
		}
	}
	return plain, plural
}

func TestTranslationsComplete(t *testing.T) {
	b, err := i18n.Load(assets, "i18n", true)
	if err != nil {
		t.Fatal(err)
	}
	plain, plural := usedKeys(t)
	for _, loc := range i18n.Supported {
		var missing []string
		for k := range plain {
			if !b.Has(loc, k) {
				missing = append(missing, k)
			}
		}
		for k := range plural {
			for _, f := range pluralForms[loc] {
				if !b.Has(loc, k+"."+f) {
					missing = append(missing, k+"."+f)
				}
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s: missing keys: %s", loc, strings.Join(missing, ", "))
		}
	}
	// both catalogs describe the same messages (modulo plural forms)
	base := func(loc i18n.Locale) map[string]bool {
		m := map[string]bool{}
		for _, k := range b.Keys(loc) {
			for _, f := range []string{".one", ".few", ".many", ".other"} {
				k = strings.TrimSuffix(k, f)
			}
			m[k] = true
		}
		return m
	}
	ru, en := base(i18n.RU), base(i18n.EN)
	for k := range ru {
		if !en[k] {
			t.Errorf("en lacks %q", k)
		}
	}
	for k := range en {
		if !ru[k] {
			t.Errorf("ru lacks %q", k)
		}
	}
}

func TestTemplatesParse(t *testing.T) {
	if _, err := NewRenderer(true, time.UTC); err != nil {
		t.Fatal(err)
	}
}

func TestPlural(t *testing.T) {
	b, _ := i18n.Load(assets, "i18n", true)
	// spec scenario: 3 devices → "3 привода" / "3 devices"
	cases := []struct {
		loc  i18n.Locale
		n    int64
		want string
	}{{i18n.RU, 1, "1 визит"}, {i18n.RU, 3, "3 визита"}, {i18n.RU, 11, "11 визитов"}, {i18n.RU, 22, "22 визита"},
		{i18n.EN, 1, "1 visit"}, {i18n.EN, 3, "3 visits"}}
	for _, c := range cases {
		if got := b.N(c.loc, "devices.visits", c.n); got != c.want {
			t.Errorf("%s %d: %q, want %q", c.loc, c.n, got, c.want)
		}
	}
	if got := i18n.Money(i18n.RU, 123450); got != "1 234,50 ₽" {
		t.Errorf("money ru %q", got)
	}
	if got := i18n.Money(i18n.EN, 123450); got != "₽1,234.50" {
		t.Errorf("money en %q", got)
	}
}

func TestTranslateErrors(t *testing.T) {
	strict, err := i18n.Load(assets, "i18n", true)
	if err != nil {
		t.Fatal(err)
	}
	got := translateErrors(strict, i18n.EN, domain.FieldErrors{
		"a": "err.required",               // key → translated
		"b": literal("Grease: two units"), // already translated → as is
		"c": "err.no_such_key",            // missing → strict marker stays visible
	})
	if got["a"] != "Required" || got["b"] != "Grease: two units" || got["c"] != "⟦err.no_such_key⟧" {
		t.Fatalf("%q", got)
	}
	if translateErrors(strict, i18n.EN, nil) != nil {
		t.Fatal("nil in, nil out")
	}
}
