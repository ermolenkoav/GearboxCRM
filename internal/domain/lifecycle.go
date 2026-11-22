package domain

import (
	"math"
	"sort"
	"time"
)

type Installation struct {
	ID             int64
	DeviceID       int64
	PartID         int64
	Part           Part
	Qty            Qty
	InstalledOn    time.Time
	InstalledOrder *int64 // order id; nil — manual
	Approximate    bool
	RemovedOn      *time.Time
	RemovedOrder   *int64
}

func (i Installation) Active() bool { return i.RemovedOn == nil }

// Visit is a device's arrival with the client's answer "shots since the last visit".
type Visit struct {
	ReceivedOn time.Time
	Shots      *int64
}

// Resource is how long an installation served (closed) or has served so far (open).
type Resource struct {
	Days  int
	Shots int64
	// Observations is the number of visits whose shot reports fell into the interval.
	Observations int
}

// ResourceOf computes days and shots between installation and removal (or asOf for
// an open installation). The shot report given at visit N covers the period between
// visits N-1 and N, so visits with ReceivedOn in (installed, removed] count.
func ResourceOf(inst Installation, visits []Visit, asOf time.Time) Resource {
	end := asOf
	if inst.RemovedOn != nil {
		end = *inst.RemovedOn
	}
	r := Resource{Days: DaysBetween(inst.InstalledOn, end)}
	for _, v := range visits {
		if v.ReceivedOn.After(inst.InstalledOn) && !v.ReceivedOn.After(end) && v.Shots != nil {
			r.Shots += *v.Shots
			r.Observations++
		}
	}
	return r
}

// DaysBetween counts calendar days between two dates (time of day ignored).
func DaysBetween(a, b time.Time) int {
	da := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	db := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(math.Round(db.Sub(da).Hours() / 24))
}

// ShotStats summarises a device's shot reports.
type ShotStats struct {
	Total         int64
	Reports       int
	AvgPerVisit   int64
	AvgVisitDays  int   // average interval between visits
	AnnualRate    int64 // estimated shots per year; 0 if history is too short
	HasAnnualRate bool
}

// MinHistoryDays is the minimal history to extrapolate yearly figures.
const MinHistoryDays = 60

// ShotStatsOf computes device shot statistics as of a date. Annual rate uses reports
// of the last 365 days; with a shorter history it extrapolates by days (≥60 days).
func ShotStatsOf(visits []Visit, asOf time.Time) ShotStats {
	vs := append([]Visit(nil), visits...)
	sort.Slice(vs, func(i, j int) bool { return vs[i].ReceivedOn.Before(vs[j].ReceivedOn) })
	var s ShotStats
	for _, v := range vs {
		if v.Shots != nil {
			s.Total += *v.Shots
			s.Reports++
		}
	}
	if s.Reports > 0 {
		s.AvgPerVisit = s.Total / int64(s.Reports)
	}
	if len(vs) > 1 {
		s.AvgVisitDays = DaysBetween(vs[0].ReceivedOn, vs[len(vs)-1].ReceivedOn) / (len(vs) - 1)
	}
	if len(vs) == 0 {
		return s
	}
	yearAgo := asOf.AddDate(-1, 0, 0)
	var lastYear int64
	for _, v := range vs {
		if v.Shots != nil && v.ReceivedOn.After(yearAgo) && !v.ReceivedOn.After(asOf) {
			lastYear += *v.Shots
		}
	}
	// History starts at the first visit (shots reported at it cover unknown time before),
	// so the observed window is first visit → asOf, capped at a year.
	first := vs[0].ReceivedOn
	days := DaysBetween(first, asOf)
	switch {
	case days >= 365:
		s.AnnualRate, s.HasAnnualRate = lastYear, true
	case days >= MinHistoryDays:
		// reports at the first visit describe the period before it — exclude them
		var observed int64
		for _, v := range vs {
			if v.Shots != nil && v.ReceivedOn.After(first) && !v.ReceivedOn.After(asOf) {
				observed += *v.Shots
			}
		}
		s.AnnualRate, s.HasAnnualRate = int64(math.Round(float64(observed)/float64(days)*365)), true
	}
	return s
}
