package web

import (
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// barGeom is one month in the revenue/profit SVG chart (viewBox 0 0 600 200).
type barGeom struct {
	X, RevY, RevH, ProfY, ProfH, LabelX int
	Month                               int
}

const chartBase, chartHeight = 170, 150

// financeChart computes bar geometry server-side (no JS charting library).
func financeChart(months []app.MonthFinance) []barGeom {
	var max domain.Money
	for _, m := range months {
		max = maxMoney(max, m.Revenue)
	}
	out := make([]barGeom, len(months))
	for i, m := range months {
		g := barGeom{X: 20 + i*48, Month: i + 1}
		g.LabelX = g.X + 16
		if max > 0 {
			g.RevH = int(int64(m.Revenue) * chartHeight / int64(max))
			if p := m.Profit(); p > 0 {
				g.ProfH = int(int64(p) * chartHeight / int64(max))
			}
		}
		g.RevY, g.ProfY = chartBase-g.RevH, chartBase-g.ProfH
		out[i] = g
	}
	return out
}

func maxMoney(a, b domain.Money) domain.Money {
	if a > b {
		return a
	}
	return b
}
