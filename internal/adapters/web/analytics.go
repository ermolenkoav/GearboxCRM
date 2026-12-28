package web

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/i18n"
)

func (s *Server) analyticsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /analytics", requireAuth(s.finance))
	mux.HandleFunc("GET /analytics/parts", requireAuth(s.partsReport))
	mux.HandleFunc("GET /analytics/clients", requireAuth(s.clientsReport))
	mux.HandleFunc("GET /analytics/devices", requireAuth(s.devicesReport))
	mux.HandleFunc("GET /analytics/lifetimes", requireAuth(s.lifetimesReport))
	mux.HandleFunc("GET /analytics/forecast", requireAuth(s.forecastReport))
}

type reportData struct {
	Tab     string
	Year    int
	Years   []int
	Horizon int
	Max     domain.Money
	CatMap  map[string]domain.PartCategory
	Report  any
	Extra   any
}

func (s *Server) report(r *http.Request, tab string) reportData {
	now := s.clock.Now().Year()
	year := queryInt(r, "year", now)
	if year < 2000 || year > now+1 {
		year = now
	}
	d := reportData{Tab: tab, Year: year, CatMap: s.categories(r)}
	for y := now; y >= now-5; y-- {
		d.Years = append(d.Years, y)
	}
	return d
}

func (s *Server) showReport(w http.ResponseWriter, r *http.Request, page string, d reportData) {
	v := s.view(r, "analytics", d)
	v.Title = s.T(r, "analytics.title")
	s.render(w, r, http.StatusOK, page, v)
}

// csvCell stops spreadsheets from running a name like "=HYPERLINK(…)" as a formula: the
// parts catalog is shared, so names come from other masters. Numbers are safe — negative
// ones are formatted with U+2212, not with a hyphen.
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// csvOut writes a UTF-8 CSV with BOM (Excel-friendly).
func (s *Server) csvOut(w http.ResponseWriter, name string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, name))
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	for _, row := range rows {
		for i := range row {
			row[i] = csvCell(row[i])
		}
	}
	_ = cw.WriteAll(rows)
}

func wantCSV(r *http.Request) bool { return r.URL.Query().Get("format") == "csv" }

func (s *Server) finance(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "finance")
	rep, err := s.svc.Analytics.Finance(r.Context(), scope(r), d.Year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, m := range rep.Months {
		d.Max = max(d.Max, m.Revenue)
	}
	if wantCSV(r) {
		loc := localeFrom(r)
		rows := [][]string{{s.T(r, "an.month"), s.T(r, "an.orders"), s.T(r, "an.revenue"), s.T(r, "an.cost"), s.T(r, "an.writeoffs"), s.T(r, "an.profit")}}
		for _, m := range rep.Months {
			rows = append(rows, []string{s.T(r, fmt.Sprintf("month.%d", m.Month.Month())), strconv.Itoa(m.Orders), i18n.Number(loc, int64(m.Revenue), 2, 2),
				i18n.Number(loc, int64(m.Cost), 2, 2), i18n.Number(loc, int64(m.WriteOffs), 2, 2), i18n.Number(loc, int64(m.Profit()), 2, 2)})
		}
		s.csvOut(w, fmt.Sprintf("finance-%d", d.Year), rows)
		return
	}
	d.Report = rep
	s.showReport(w, r, "analytics/finance", d)
}

func (s *Server) partsReport(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "parts")
	rep, err := s.svc.Analytics.Parts(r.Context(), scope(r), d.Year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wantCSV(r) {
		loc := localeFrom(r)
		rows := [][]string{{s.T(r, "an.part"), s.T(r, "an.unit"), s.T(r, "an.in_services"), s.T(r, "an.as_components"), s.T(r, "an.qty"), s.T(r, "an.cost")}}
		for _, p := range rep {
			rows = append(rows, []string{p.PartName, s.T(r, "unit."+string(p.Unit)), qtyText(loc, p.InServices), qtyText(loc, p.AsComponents),
				qtyText(loc, p.Qty), i18n.Number(loc, int64(p.Cost), 2, 2)})
		}
		s.csvOut(w, fmt.Sprintf("parts-%d", d.Year), rows)
		return
	}
	for _, p := range rep {
		d.Max = max(d.Max, p.Cost)
	}
	d.Report = rep
	s.showReport(w, r, "analytics/parts", d)
}

func (s *Server) clientsReport(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "clients")
	rep, err := s.svc.Analytics.Clients(r.Context(), scope(r), d.Year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wantCSV(r) {
		loc := localeFrom(r)
		rows := [][]string{{s.T(r, "an.client"), s.T(r, "clients.team"), s.T(r, "an.visits"), s.T(r, "an.devices"), s.T(r, "an.revenue"), s.T(r, "an.profit")}}
		for _, c := range rep.Top {
			rows = append(rows, []string{c.Name, c.Team, strconv.Itoa(c.Visits), strconv.Itoa(c.Devices),
				i18n.Number(loc, int64(c.Totals.Revenue), 2, 2), i18n.Number(loc, int64(c.Totals.Profit()), 2, 2)})
		}
		s.csvOut(w, fmt.Sprintf("clients-%d", d.Year), rows)
		return
	}
	d.Report = rep
	s.showReport(w, r, "analytics/clients", d)
}

func (s *Server) devicesReport(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "devices")
	rep, err := s.svc.Analytics.Models(r.Context(), scope(r), d.Year)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wantCSV(r) {
		rows := [][]string{{s.T(r, "an.model"), s.T(r, "an.devices"), s.T(r, "an.repairs"), s.T(r, "an.replacements"), s.T(r, "an.avg_shots_visit"), s.T(r, "an.annual_shots")}}
		for _, m := range rep {
			rows = append(rows, []string{m.Model, strconv.Itoa(m.Devices), strconv.Itoa(m.Repairs), strconv.Itoa(m.Replacements),
				strconv.FormatInt(m.AvgShots, 10), strconv.FormatInt(m.AnnualShots, 10)})
		}
		s.csvOut(w, fmt.Sprintf("devices-%d", d.Year), rows)
		return
	}
	d.Report = rep
	s.showReport(w, r, "analytics/devices", d)
}

func (s *Server) lifetimesReport(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "lifetimes")
	parts, models, err := s.svc.Analytics.Lifetimes(r.Context(), scope(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wantCSV(r) {
		rows := [][]string{{s.T(r, "an.part"), s.T(r, "an.model"), s.T(r, "an.changes"), s.T(r, "an.avg_days"), s.T(r, "an.median_days"),
			s.T(r, "an.avg_shots"), s.T(r, "an.median_shots"), s.T(r, "an.observations")}}
		for _, l := range append(parts, models...) {
			rows = append(rows, []string{l.PartName, l.Model, strconv.Itoa(l.Closed), strconv.Itoa(l.AvgDays), strconv.FormatInt(l.MedianDays, 10),
				strconv.FormatInt(l.AvgShots, 10), strconv.FormatInt(l.MedianShots, 10), strconv.Itoa(l.ShotSamples)})
		}
		s.csvOut(w, "lifetimes", rows)
		return
	}
	d.Report, d.Extra = parts, models
	s.showReport(w, r, "analytics/lifetimes", d)
}

func (s *Server) forecastReport(w http.ResponseWriter, r *http.Request) {
	d := s.report(r, "forecast")
	d.Horizon = queryInt(r, "horizon", 6)
	rep, err := s.svc.Analytics.Forecast(r.Context(), scope(r), d.Horizon)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wantCSV(r) {
		loc := localeFrom(r)
		rows := [][]string{{s.T(r, "an.part"), s.T(r, "an.unit"), s.T(r, "an.on_hand"), s.T(r, "an.min"), s.T(r, "an.by_rate"),
			s.T(r, "an.by_wear"), s.T(r, "an.annual"), s.T(r, "an.to_purchase")}}
		for _, f := range rep {
			rows = append(rows, []string{f.Item.Part.Title(), s.T(r, "unit."+string(f.Item.Part.Unit)), qtyText(loc, f.Item.OnHand),
				qtyText(loc, f.Item.MinQty), qtyText(loc, f.Forecast.ByRate), qtyText(loc, f.Forecast.ByWear),
				qtyText(loc, f.Forecast.Annual), qtyText(loc, f.Forecast.ToPurchase)})
		}
		s.csvOut(w, "forecast", rows)
		return
	}
	d.Report = rep
	s.showReport(w, r, "analytics/forecast", d)
}
