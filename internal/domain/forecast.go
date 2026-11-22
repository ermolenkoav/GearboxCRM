package domain

import (
	"math"
	"sort"
	"time"
)

// Forecast of yearly need for one part.
type Forecast struct {
	ByRate     Qty  // consumption rate extrapolated to a year
	HasRate    bool // false — too little history
	ByWear     Qty  // expected replacements per year for components
	HasWear    bool
	Annual     Qty // max(ByRate, ByWear)
	HasAnnual  bool
	ToPurchase Qty // for the requested horizon
}

// Consumption is a dated write-off of a part.
type Consumption struct {
	On  time.Time
	Qty Qty
}

// ForecastByRate: consumption of the last 365 days; with a shorter history (≥60
// days since the first write-off) it extrapolates by days.
func ForecastByRate(cs []Consumption, asOf time.Time) (Qty, bool) {
	if len(cs) == 0 {
		return 0, false
	}
	first := cs[0].On
	var lastYear Qty
	yearAgo := asOf.AddDate(-1, 0, 0)
	for _, c := range cs {
		if c.On.Before(first) {
			first = c.On
		}
		if c.On.After(yearAgo) && !c.On.After(asOf) {
			lastYear += c.Qty
		}
	}
	days := DaysBetween(first, asOf)
	switch {
	case days >= 365:
		return lastYear, true
	case days >= MinHistoryDays:
		return Qty(math.Round(float64(lastYear) / float64(days) * 365)), true
	}
	return 0, false
}

// MinWearObservations — closed installations needed for a wear-based forecast.
const MinWearObservations = 3

// ForecastByWear: Σ over active installations of (device yearly shots / median
// lifetime in shots) × installed qty.
func ForecastByWear(lifetimesShots []int64, activeAnnualShots []int64, qtyPerInstall Qty) (Qty, bool) {
	med, ok := MedianInt(lifetimesShots)
	if len(lifetimesShots) < MinWearObservations || !ok || med <= 0 {
		return 0, false
	}
	var replacements float64
	for _, a := range activeAnnualShots {
		replacements += float64(a) / float64(med)
	}
	if qtyPerInstall <= 0 {
		qtyPerInstall = QtyOf(1)
	}
	return Qty(math.Round(replacements * float64(qtyPerInstall))), true
}

// ToPurchase = max(0, annual × horizon/12 + min − onHand).
func ToPurchase(annual Qty, horizonMonths int, minQty, onHand Qty) Qty {
	need := Qty(math.Round(float64(annual)*float64(horizonMonths)/12)) + minQty - onHand
	return max(need, 0)
}

// Combine fills Annual and ToPurchase from rate and wear.
func (f *Forecast) Combine(horizonMonths int, minQty, onHand Qty) {
	f.HasAnnual = f.HasRate || f.HasWear
	f.Annual = max(f.ByRate, f.ByWear)
	if f.HasAnnual {
		f.ToPurchase = ToPurchase(f.Annual, horizonMonths, minQty, onHand)
	}
}

// MedianInt returns the median of xs.
func MedianInt(xs []int64) (int64, bool) {
	if len(xs) == 0 {
		return 0, false
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m], true
	}
	return (s[m-1] + s[m]) / 2, true
}
