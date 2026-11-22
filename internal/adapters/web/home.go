package web

import (
	"net/http"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

type homeData struct {
	Board    map[domain.OrderStatus][]app.OrderRow
	Open     []domain.OrderStatus
	LowStock []domain.StockItem
	Month    app.MonthFinance
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx, sc := r.Context(), scope(r)
	board, err := s.svc.Orders.Board(ctx, sc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	low, err := s.svc.Inventory.List(ctx, sc, app.StockFilter{BelowMin: true})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now := s.clock.Now()
	fin, err := s.svc.Analytics.Finance(ctx, sc, now.Year())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "home", homeData{Board: board, Open: domain.OpenStatuses, LowStock: low, Month: fin.Months[now.Month()-1]})
	v.Title = s.T(r, "home.title")
	s.render(w, r, http.StatusOK, "home", v)
}
