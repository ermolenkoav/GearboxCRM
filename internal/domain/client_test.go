package domain

import "testing"

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"8 (916) 123-45-67": "+79161234567", "+7 916 123 45 67": "+79161234567",
		"9161234567": "+79161234567", "+375 29 123 45 67": "+375291234567",
	}
	for in, want := range cases {
		if got, ok := NormalizePhone(in); !ok || got != want {
			t.Errorf("NormalizePhone(%q) = %q %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := NormalizePhone("12345"); ok {
		t.Error("short phone must be invalid")
	}
}
