package domain

import (
	"math"
	"testing"
)

func TestParseMoney(t *testing.T) {
	cases := map[string]Money{"1234": 123400, "1 234,50": 123450, "0.5": 50, "12.34": 1234, " 7 ": 700, "-3": -300}
	for in, want := range cases {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "1.234", "1..2", "+-1"} {
		if _, err := ParseMoney(bad); err == nil {
			t.Errorf("ParseMoney(%q) expected error", bad)
		}
	}
}

func TestQtyAndMoneyMul(t *testing.T) {
	q, err := ParseQty("2,5")
	if err != nil || q != 2500 {
		t.Fatalf("ParseQty = %d %v", q, err)
	}
	if got := Money(800).Mul(q); got != 2000 { // 8 ₽/г × 2.5 г = 20 ₽
		t.Errorf("Mul = %d", got)
	}
	if got := Money(333).Mul(Qty(500)); got != 167 { // rounding half up
		t.Errorf("Mul round = %d", got)
	}
}

func TestSpeed(t *testing.T) {
	s := SpeedFromFPS(400)
	if s.MPS() != 121.92 {
		t.Errorf("mps = %v", s.MPS())
	}
	if s.FPS() != 400 {
		t.Errorf("fps = %v", s.FPS())
	}
	if j := s.Joules(0.20); j != 1.49 {
		t.Errorf("joules = %v", j)
	}
}

func TestPartCanMergeInto(t *testing.T) {
	a := Part{ID: 1, Kind: KindConsumable, Unit: UnitG}
	if err := a.CanMergeInto(Part{ID: 2, Kind: KindConsumable, Unit: UnitG}); err != nil {
		t.Fatal(err)
	}
	if a.CanMergeInto(a) == nil {
		t.Error("self-merge must fail")
	}
	if a.CanMergeInto(Part{ID: 3, Kind: KindConsumable, Unit: UnitML}) == nil {
		t.Error("g → ml must fail")
	}
	if a.CanMergeInto(Part{ID: 4, Kind: KindComponent, Unit: UnitG}) == nil {
		t.Error("consumable → component must fail")
	}
}

func TestNaNIsNotValid(t *testing.T) {
	if Speed(math.NaN()).Valid() || Speed(0).Valid() || Speed(301).Valid() || !Speed(120).Valid() {
		t.Error("speed validation")
	}
	if ValidBBMass(math.NaN()) || ValidBBMass(0) || !ValidBBMass(0.2) {
		t.Error("BB mass validation")
	}
}
