package app

import (
	"context"
	"sort"
	"time"

	"gearboxcrm/internal/domain"
)

// AnalyticsService: a master's reports and the purchase forecast.
type AnalyticsService struct {
	repo  AnalyticsRepo
	stock StockRepo
	clock Clock
	tz    string
}

func NewAnalyticsService(r AnalyticsRepo, s StockRepo, c Clock, tz string) *AnalyticsService {
	return &AnalyticsService{repo: r, stock: s, clock: c, tz: tz}
}

func yearRange(year int) (time.Time, time.Time) {
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
}

// FinanceReport: 12 months of a year plus year totals and the previous year's totals.
type FinanceReport struct {
	Year   int
	Months []MonthFinance
	Total  MonthFinance
	Prev   MonthFinance
}

func (a *AnalyticsService) Finance(ctx context.Context, sc domain.Scope, year int) (FinanceReport, error) {
	rep := FinanceReport{Year: year}
	months, total, err := a.finance(ctx, sc, year)
	if err != nil {
		return rep, err
	}
	rep.Months, rep.Total = months, total
	_, rep.Prev, err = a.finance(ctx, sc, year-1)
	return rep, err
}

// Months: the 12 months of one year (without the previous-year comparison) — the home page.
func (a *AnalyticsService) Months(ctx context.Context, sc domain.Scope, year int) ([]MonthFinance, error) {
	months, _, err := a.finance(ctx, sc, year)
	return months, err
}

func (a *AnalyticsService) finance(ctx context.Context, sc domain.Scope, year int) ([]MonthFinance, MonthFinance, error) {
	from, to := yearRange(year)
	rows, err := a.repo.MonthlyFinance(ctx, sc, from, to)
	if err != nil {
		return nil, MonthFinance{}, err
	}
	wo, err := a.repo.MonthlyWriteOffs(ctx, sc, a.tz, from, to)
	if err != nil {
		return nil, MonthFinance{}, err
	}
	months := make([]MonthFinance, 12)
	for i := range months {
		months[i].Month = time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
		months[i].WriteOffs = wo[months[i].Month]
	}
	for _, r := range rows {
		m := &months[int(r.Month.Month())-1]
		m.Orders, m.Revenue, m.Cost = r.Orders, r.Revenue, r.Cost
	}
	var total MonthFinance
	for _, m := range months {
		total.Orders += m.Orders
		total.Revenue += m.Revenue
		total.Cost += m.Cost
		total.WriteOffs += m.WriteOffs
	}
	return months, total, nil
}

// Parts: yearly consumption per part (services + components merged).
func (a *AnalyticsService) Parts(ctx context.Context, sc domain.Scope, year int) ([]PartUse, error) {
	from, to := yearRange(year)
	rows, err := a.repo.PartConsumption(ctx, sc, from, to)
	if err != nil {
		return nil, err
	}
	idx := map[int64]int{}
	var out []PartUse
	for _, r := range rows {
		i, ok := idx[r.PartID]
		if !ok {
			i = len(out)
			idx[r.PartID] = i
			out = append(out, PartUse{PartID: r.PartID, PartName: r.PartName, Unit: r.Unit, Kind: r.Kind, CategoryCode: r.CategoryCode})
		}
		out[i].InServices += r.InServices
		out[i].AsComponents += r.AsComponents
		out[i].Qty += r.Qty
		out[i].Cost += r.Cost
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cost > out[j].Cost })
	return out, nil
}

type ClientsReport struct {
	Top     []ClientStat
	Flow    []ClientFlowMonth
	Summary ClientSummary
}

func (a *AnalyticsService) Clients(ctx context.Context, sc domain.Scope, year int) (ClientsReport, error) {
	from, to := yearRange(year)
	var rep ClientsReport
	var err error
	if rep.Top, err = a.repo.TopClients(ctx, sc, from, to, 50); err != nil {
		return rep, err
	}
	if rep.Flow, err = a.repo.ClientFlow(ctx, sc, from, to); err != nil {
		return rep, err
	}
	rep.Summary, err = a.repo.ClientSummary(ctx, sc, from, to)
	return rep, err
}

// Models: repairs and replacements per model in the year, plus the mean yearly shots of
// the model's devices (from their shot reports, as on the device card).
func (a *AnalyticsService) Models(ctx context.Context, sc domain.Scope, year int) ([]ModelStat, error) {
	from, to := yearRange(year)
	stats, err := a.repo.ModelStats(ctx, sc, from, to)
	if err != nil {
		return nil, err
	}
	visits, err := a.repo.AllVisits(ctx, sc)
	if err != nil {
		return nil, err
	}
	models, err := a.repo.DeviceModels(ctx, sc)
	if err != nil {
		return nil, err
	}
	today := Today(a.clock)
	sum, n := map[int64]int64{}, map[int64]int{}
	for device, vs := range visits {
		if st := domain.ShotStatsOf(vs, today); st.HasAnnualRate {
			sum[models[device]] += st.AnnualRate
			n[models[device]]++
		}
	}
	for i := range stats {
		if c := n[stats[i].ModelID]; c > 0 {
			stats[i].AnnualShots, stats[i].AnnualSamples = sum[stats[i].ModelID]/int64(c), c
		}
	}
	return stats, nil
}

// Lifetime summarises closed installations of a part (optionally for one model).
type Lifetime struct {
	PartID      int64
	PartName    string
	Model       string // "" — all models
	Closed      int
	AvgDays     int
	MedianDays  int64
	AvgShots    int64
	MedianShots int64
	ShotSamples int
	ActiveNow   int
}

// Lifetimes: per part, and per part × device model.
func (a *AnalyticsService) Lifetimes(ctx context.Context, sc domain.Scope) ([]Lifetime, []Lifetime, error) {
	insts, visits, err := a.facts(ctx, sc)
	if err != nil {
		return nil, nil, err
	}
	today := Today(a.clock)
	type acc struct {
		lt          Lifetime
		days, shots []int64
	}
	byPart, byModel := map[int64]*acc{}, map[[2]int64]*acc{}
	var partOrder []int64
	var modelOrder [][2]int64
	add := func(a *acc, in InstallationFact, r domain.Resource) {
		if in.RemovedOn == nil {
			a.lt.ActiveNow++
			return
		}
		a.lt.Closed++
		a.days = append(a.days, int64(r.Days))
		if r.Observations > 0 {
			a.shots = append(a.shots, r.Shots)
		}
	}
	for _, in := range insts {
		r := domain.ResourceOf(domain.Installation{InstalledOn: in.InstalledOn, RemovedOn: in.RemovedOn}, visits[in.DeviceID], today)
		p, ok := byPart[in.PartID]
		if !ok {
			p = &acc{lt: Lifetime{PartID: in.PartID, PartName: in.PartName}}
			byPart[in.PartID] = p
			partOrder = append(partOrder, in.PartID)
		}
		add(p, in, r)
		k := [2]int64{in.PartID, in.ModelID}
		m, ok := byModel[k]
		if !ok {
			m = &acc{lt: Lifetime{PartID: in.PartID, PartName: in.PartName, Model: in.Model}}
			byModel[k] = m
			modelOrder = append(modelOrder, k)
		}
		add(m, in, r)
	}
	finish := func(a *acc) Lifetime {
		lt := a.lt
		if n := len(a.days); n > 0 {
			lt.AvgDays = int(sum(a.days) / int64(n))
			lt.MedianDays, _ = domain.MedianInt(a.days)
		}
		if n := len(a.shots); n > 0 {
			lt.AvgShots = sum(a.shots) / int64(n)
			lt.MedianShots, _ = domain.MedianInt(a.shots)
			lt.ShotSamples = n
		}
		return lt
	}
	var parts, models []Lifetime
	for _, id := range partOrder {
		parts = append(parts, finish(byPart[id]))
	}
	for _, k := range modelOrder {
		if byModel[k].lt.Closed > 0 {
			models = append(models, finish(byModel[k]))
		}
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].Closed > parts[j].Closed })
	sort.SliceStable(models, func(i, j int) bool { return models[i].Closed > models[j].Closed })
	return parts, models, nil
}

func (a *AnalyticsService) facts(ctx context.Context, sc domain.Scope) ([]InstallationFact, map[int64][]domain.Visit, error) {
	insts, err := a.repo.AllInstallations(ctx, sc)
	if err != nil {
		return nil, nil, err
	}
	visits, err := a.repo.AllVisits(ctx, sc)
	return insts, visits, err
}

func sum(xs []int64) int64 {
	var s int64
	for _, x := range xs {
		s += x
	}
	return s
}

// ForecastRow is the yearly forecast and purchase recommendation for a stock item.
type ForecastRow struct {
	Item     domain.StockItem
	Forecast domain.Forecast
}

// Forecast: yearly need by rate and by wear, and what to purchase for the horizon.
func (a *AnalyticsService) Forecast(ctx context.Context, sc domain.Scope, horizonMonths int) ([]ForecastRow, error) {
	if horizonMonths != 3 && horizonMonths != 6 && horizonMonths != 12 {
		horizonMonths = 12
	}
	items, err := a.stock.ListStock(ctx, sc, StockFilter{})
	if err != nil {
		return nil, err
	}
	cons, err := a.repo.DailyConsumption(ctx, sc, a.tz)
	if err != nil {
		return nil, err
	}
	insts, visits, err := a.facts(ctx, sc)
	if err != nil {
		return nil, err
	}
	today := Today(a.clock)
	lifetimes := map[int64][]int64{}    // part → closed lifetimes in shots
	activeAnnual := map[int64][]int64{} // part → annual shots of devices where it is installed
	qtyPerInstall := map[int64]domain.Qty{}
	annualByDevice := map[int64]domain.ShotStats{}
	for _, in := range insts {
		if in.RemovedOn != nil {
			r := domain.ResourceOf(domain.Installation{InstalledOn: in.InstalledOn, RemovedOn: in.RemovedOn}, visits[in.DeviceID], today)
			if r.Observations > 0 {
				lifetimes[in.PartID] = append(lifetimes[in.PartID], r.Shots)
			}
			continue
		}
		st, ok := annualByDevice[in.DeviceID]
		if !ok {
			st = domain.ShotStatsOf(visits[in.DeviceID], today)
			annualByDevice[in.DeviceID] = st
		}
		if st.HasAnnualRate {
			activeAnnual[in.PartID] = append(activeAnnual[in.PartID], st.AnnualRate)
		}
		qtyPerInstall[in.PartID] = in.Qty
	}
	out := make([]ForecastRow, 0, len(items))
	for _, it := range items {
		var f domain.Forecast
		f.ByRate, f.HasRate = domain.ForecastByRate(cons[it.PartID], today)
		if it.Part.Kind == domain.KindComponent {
			f.ByWear, f.HasWear = domain.ForecastByWear(lifetimes[it.PartID], activeAnnual[it.PartID], qtyPerInstall[it.PartID])
		}
		f.Combine(horizonMonths, it.MinQty, it.OnHand)
		out = append(out, ForecastRow{Item: it, Forecast: f})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Forecast.ToPurchase > out[j].Forecast.ToPurchase })
	return out, nil
}
