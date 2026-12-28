package pg

import (
	"context"
	"time"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// Analytics implements app.AnalyticsRepo.
type Analytics struct{ *DB }

func (r Analytics) MonthlyFinance(ctx context.Context, s domain.Scope, from, to time.Time) ([]app.MonthFinance, error) {
	rs, err := r.q(ctx).MonthlyFinance(ctx, db.MonthlyFinanceParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.MonthFinance, len(rs))
	for i, x := range rs {
		out[i] = app.MonthFinance{Month: x.Month, Orders: int(x.Orders), Revenue: domain.Money(x.Revenue), Cost: domain.Money(x.Cost)}
	}
	return out, nil
}

func (r Analytics) MonthlyWriteOffs(ctx context.Context, s domain.Scope, tz string, from, to time.Time) (map[time.Time]domain.Money, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	midnight := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc) }
	rs, err := r.q(ctx).MonthlyWriteOffs(ctx, db.MonthlyWriteOffsParams{MasterID: s.MasterID, Tz: tz, AtFrom: midnight(from), AtTo: midnight(to)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := map[time.Time]domain.Money{}
	for _, x := range rs {
		out[x.Month] = domain.Money(x.Cost)
	}
	return out, nil
}

func (r Analytics) PartConsumption(ctx context.Context, s domain.Scope, from, to time.Time) ([]app.PartUse, error) {
	rs, err := r.q(ctx).PartConsumption(ctx, db.PartConsumptionParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.PartUse, len(rs))
	for i, x := range rs {
		u := app.PartUse{PartID: x.PartID, PartName: x.PartName, Unit: domain.Unit(x.Unit), Kind: domain.PartKind(x.Kind),
			CategoryCode: x.CategoryCode, Qty: domain.Qty(x.Qty), Cost: domain.Money(x.Cost)}
		if x.LineKind == string(domain.LineService) {
			u.InServices = u.Qty
		} else {
			u.AsComponents = u.Qty
		}
		out[i] = u
	}
	return out, nil
}

func (r Analytics) TopClients(ctx context.Context, s domain.Scope, from, to time.Time, limit int) ([]app.ClientStat, error) {
	rs, err := r.q(ctx).TopClients(ctx, db.TopClientsParams{MasterID: s.MasterID, DateFrom: from, DateTo: to, Lim: int32(limit)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.ClientStat, len(rs))
	for i, x := range rs {
		out[i] = app.ClientStat{ClientID: x.ID, Name: x.Name, Team: x.Team, Visits: int(x.Visits), Devices: int(x.Devices),
			Totals: domain.Totals{Revenue: domain.Money(x.Revenue), Cost: domain.Money(x.Cost)}}
	}
	return out, nil
}

func (r Analytics) ClientFlow(ctx context.Context, s domain.Scope, from, to time.Time) ([]app.ClientFlowMonth, error) {
	rs, err := r.q(ctx).ClientFlow(ctx, db.ClientFlowParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.ClientFlowMonth, len(rs))
	for i, x := range rs {
		out[i] = app.ClientFlowMonth{Month: x.Month, Clients: int(x.Clients), NewClients: int(x.NewClients), Visits: int(x.Visits)}
	}
	return out, nil
}

func (r Analytics) ModelStats(ctx context.Context, s domain.Scope, from, to time.Time) ([]app.ModelStat, error) {
	q := r.q(ctx)
	rs, err := q.ModelStats(ctx, db.ModelStatsParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return nil, mapErr(err)
	}
	cats, err := q.ModelCategoryReplacements(ctx, db.ModelCategoryReplacementsParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return nil, mapErr(err)
	}
	byModel := map[int64][]app.CategoryCount{}
	for _, c := range cats {
		if len(byModel[c.ModelID]) < 3 {
			byModel[c.ModelID] = append(byModel[c.ModelID], app.CategoryCount{Code: c.CategoryCode, Count: int(c.Replacements)})
		}
	}
	out := make([]app.ModelStat, len(rs))
	for i, x := range rs {
		out[i] = app.ModelStat{ModelID: x.ID, Model: x.Model, Devices: int(x.Devices), Repairs: int(x.Repairs), AvgShots: x.AvgShots,
			ShotReports: int(x.ShotReports), Replacements: int(x.Replacements), TopCategories: byModel[x.ID]}
	}
	return out, nil
}

func (r Analytics) AllInstallations(ctx context.Context, s domain.Scope) ([]app.InstallationFact, error) {
	rs, err := r.q(ctx).AllInstallations(ctx, s.MasterID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.InstallationFact, len(rs))
	for i, x := range rs {
		out[i] = app.InstallationFact{ID: x.ID, DeviceID: x.DeviceID, PartID: x.PartID, PartName: x.PartName, Unit: domain.Unit(x.Unit),
			Qty: domain.Qty(x.Qty), InstalledOn: x.InstalledOn, RemovedOn: x.RemovedOn, ModelID: x.ModelID, Model: x.Model}
	}
	return out, nil
}

func (r Analytics) AllVisits(ctx context.Context, s domain.Scope) (map[int64][]domain.Visit, error) {
	rs, err := r.q(ctx).AllVisits(ctx, s.MasterID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := map[int64][]domain.Visit{}
	for _, x := range rs {
		out[x.DeviceID] = append(out[x.DeviceID], domain.Visit{ReceivedOn: x.ReceivedOn, Shots: x.ShotsSinceLastVisit})
	}
	return out, nil
}

func (r Analytics) DailyConsumption(ctx context.Context, s domain.Scope, tz string) (map[int64][]domain.Consumption, error) {
	rs, err := r.q(ctx).DailyConsumption(ctx, db.DailyConsumptionParams{MasterID: s.MasterID, Tz: tz})
	if err != nil {
		return nil, mapErr(err)
	}
	out := map[int64][]domain.Consumption{}
	for _, x := range rs {
		out[x.PartID] = append(out[x.PartID], domain.Consumption{On: x.Day, Qty: domain.Qty(x.Qty)})
	}
	return out, nil
}

func (r Analytics) ClientSummary(ctx context.Context, s domain.Scope, from, to time.Time) (app.ClientSummary, error) {
	x, err := r.q(ctx).ClientSummary(ctx, db.ClientSummaryParams{MasterID: s.MasterID, DateFrom: from, DateTo: to})
	if err != nil {
		return app.ClientSummary{}, mapErr(err)
	}
	return app.ClientSummary{Clients: int(x.Clients), Visits: int(x.Visits), AvgIntervalDays: x.AvgIntervalDays, AvgDevices: x.AvgDevices}, nil
}

func (r Analytics) DeviceModels(ctx context.Context, s domain.Scope) (map[int64]int64, error) {
	rs, err := r.q(ctx).DeviceModels(ctx, s.MasterID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make(map[int64]int64, len(rs))
	for _, x := range rs {
		out[x.ID] = x.ModelID
	}
	return out, nil
}
