package domain

import (
	"testing"
	"time"
)

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
func p(n int64) *int64     { return &n }

func TestResourceOf(t *testing.T) {
	// spec: установлен 1 марта; визиты 1 июня (8 000) и 1 сентября (6 000), снят 1 сентября
	removed := d("2026-09-01")
	inst := Installation{InstalledOn: d("2026-03-01"), RemovedOn: &removed}
	visits := []Visit{
		{ReceivedOn: d("2026-03-01"), Shots: p(5000)}, // визит установки — не в интервале
		{ReceivedOn: d("2026-06-01"), Shots: p(8000)},
		{ReceivedOn: d("2026-09-01"), Shots: p(6000)},
		{ReceivedOn: d("2026-10-01"), Shots: p(1000)}, // после снятия
	}
	r := ResourceOf(inst, visits, d("2026-11-22"))
	if r.Days != 184 || r.Shots != 14000 || r.Observations != 2 {
		t.Fatalf("%+v", r)
	}
	inst.RemovedOn = nil
	if r := ResourceOf(inst, visits, d("2026-11-22")); r.Shots != 15000 || r.Days != 266 {
		t.Fatalf("open: %+v", r)
	}
}

func TestShotStatsAnnual(t *testing.T) {
	// spec: за 182 дня наблюдения настреляно 15 000 → ≈30 082 в год
	visits := []Visit{
		{ReceivedOn: d("2026-05-24"), Shots: p(999)}, // первый визит — до наблюдения
		{ReceivedOn: d("2026-08-01"), Shots: p(7000)},
		{ReceivedOn: d("2026-11-22"), Shots: p(8000)},
	}
	s := ShotStatsOf(visits, d("2026-11-22"))
	if !s.HasAnnualRate || s.AnnualRate != 30082 {
		t.Fatalf("%+v", s)
	}
	if s.Total != 15999 || s.Reports != 3 {
		t.Fatalf("%+v", s)
	}
	short := ShotStatsOf(visits[2:], d("2026-11-22"))
	if short.HasAnnualRate {
		t.Fatal("too short history must not extrapolate")
	}
}
