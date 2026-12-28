package web

import (
	"bytes"
	"testing"
	"time"

	"gearboxcrm/internal/platform/i18n"
)

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		`=HYPERLINK("x")`: `'=HYPERLINK("x")`, "+7": "'+7", "-1": "'-1", "@x": "'@x",
		"": "", "Поршень": "Поршень", "−12,50": "−12,50", "1 234": "1 234",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestMomentsInConfiguredTimezone(t *testing.T) {
	msk := time.FixedZone("MSK", 3*3600)
	r, err := NewRenderer(true, msk)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := r.pages[i18n.RU]["login"].New("moment").Parse(`{{datetime .}}`)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tpl.Execute(&b, time.Date(2026, 1, 1, 22, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if b.String() != "02.01.2026 01:30" {
		t.Fatalf("%s", b.String())
	}
}
