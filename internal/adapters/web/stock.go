package web

import (
	"net/http"
	"strconv"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

func (s *Server) stockRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /stock", requireAuth(s.stockList))
	mux.HandleFunc("GET /stock/receive", requireAuth(s.receivePage))
	mux.HandleFunc("POST /stock/receive", requireAuth(s.receive))
	mux.HandleFunc("GET /stock/{part}", requireAuth(s.stockShow))
	mux.HandleFunc("POST /stock/{part}", requireAuth(s.stockUpdate))
	mux.HandleFunc("POST /stock/{part}/writeoff", requireAuth(s.writeOff))
	mux.HandleFunc("GET /services", requireAuth(s.templates))
	mux.HandleFunc("GET /services/new", requireAuth(s.templateNew))
	mux.HandleFunc("GET /services/{id}", requireAuth(s.templateEdit))
	mux.HandleFunc("POST /services", requireAuth(s.templateSave))
	mux.HandleFunc("POST /services/{id}", requireAuth(s.templateSave))
}

type stockData struct {
	Manufacturers []domain.Manufacturer
	Items         []domain.StockItem
	Total         domain.Money
	Categories    []domain.PartCategory
	CatMap        map[string]domain.PartCategory
}

func (s *Server) stockList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	manufacturer, _ := strconv.ParseInt(q.Get("manufacturer"), 10, 64)
	items, err := s.svc.Inventory.List(r.Context(), scope(r), app.StockFilter{Q: q.Get("q"), Kind: domain.PartKind(q.Get("kind")),
		Category: q.Get("category"), ManufacturerID: manufacturer, BelowMin: q.Get("below") == "1"})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := stockData{Items: items, CatMap: s.categories(r)}
	if d.Categories, err = s.svc.Catalog.Categories(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	if d.Manufacturers, err = s.svc.Catalog.Manufacturers(r.Context(), ""); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, it := range items {
		d.Total += it.Value
	}
	v := s.view(r, "stock", d)
	v.Title = s.T(r, "stock.title")
	if r.Header.Get("HX-Target") == "stock-rows" {
		s.fragment(w, r, http.StatusOK, "stock/list", "rows", v)
		return
	}
	s.render(w, r, http.StatusOK, "stock/list", v)
}

type receiveData struct {
	Parts  []domain.Part
	PartID int64
	Today  string
}

func (s *Server) renderReceive(w http.ResponseWriter, r *http.Request, code int, partID int64, fe domain.FieldErrors) {
	parts, err := s.svc.Catalog.Parts(r.Context(), app.PartFilter{Limit: 2000})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "stock", receiveData{Parts: parts, PartID: partID, Today: app.Today(s.clock).Format("2006-01-02")})
	v.Title = s.T(r, "stock.receive")
	v.Errors = fe
	if fe != nil {
		v.Form = r.PostForm
	}
	s.render(w, r, code, "stock/receive", v)
}

func (s *Server) receivePage(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("part_id"), 10, 64)
	s.renderReceive(w, r, http.StatusOK, id, nil)
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	rc := domain.Receipt{PartID: f.id("part_id"), Qty: f.qty("qty", true), ReceivedOn: f.date("received_on"),
		Supplier: f.str("supplier"), Note: f.str("note")}
	if c := f.money("unit_cost", true); c != nil {
		rc.UnitCost = *c
	}
	sale := f.money("sale_price", false)
	err := f.err()
	if err == nil {
		err = s.svc.Inventory.Receive(r.Context(), scope(r), rc)
	}
	if err == nil && sale != nil {
		cur, _ := s.svc.Inventory.Card(r.Context(), scope(r), rc.PartID)
		err = s.svc.Inventory.UpdateItem(r.Context(), scope(r), rc.PartID, *sale, cur.Item.MinQty)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderReceive(w, r, http.StatusUnprocessableEntity, rc.PartID, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.received")
	if f.str("back") != "" {
		redirect(w, r, f.str("back"))
		return
	}
	redirect(w, r, "/stock/"+strconv.FormatInt(rc.PartID, 10))
}

type stockCardData struct {
	app.StockCard
	CatMap map[string]domain.PartCategory
}

func (s *Server) stockShow(w http.ResponseWriter, r *http.Request) {
	s.renderStockCard(w, r, http.StatusOK, nil)
}

func (s *Server) renderStockCard(w http.ResponseWriter, r *http.Request, code int, fe domain.FieldErrors) {
	partID := pathID(r, "part")
	card, err := s.svc.Inventory.Card(r.Context(), scope(r), partID)
	if err != nil {
		// part exists in the catalog but not in this master's stock yet: show an empty card
		p, perr := s.svc.Catalog.Part(r.Context(), partID)
		if perr != nil {
			s.fail(w, r, err)
			return
		}
		card = app.StockCard{Item: domain.StockItem{PartID: p.ID, Part: p}}
	}
	v := s.view(r, "stock", stockCardData{StockCard: card, CatMap: s.categories(r)})
	v.Title = card.Item.Part.Title()
	v.Errors = fe
	if fe != nil {
		v.Form = r.PostForm
	}
	s.render(w, r, code, "stock/show", v)
}

func (s *Server) stockUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	partID := pathID(r, "part")
	price := f.money("sale_price", true)
	minQty := f.qty("min_qty", false)
	err := f.err()
	if err == nil {
		err = s.svc.Inventory.UpdateItem(r.Context(), scope(r), partID, *price, minQty)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderStockCard(w, r, http.StatusUnprocessableEntity, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/stock/"+strconv.FormatInt(partID, 10))
}

func (s *Server) writeOff(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	partID := pathID(r, "part")
	qty := f.qty("wo_qty", true)
	err := f.err()
	if err == nil {
		err = s.svc.Inventory.WriteOff(r.Context(), scope(r), partID, qty, f.str("reason"))
	}
	if fe, ok := isFieldErr(err); ok {
		if q, has := fe["qty"]; has {
			fe["wo_qty"] = q
		}
		s.renderStockCard(w, r, http.StatusUnprocessableEntity, fe)
		return
	}
	if msg, ok := s.userMessage(r, err); ok {
		_ = msg
		s.renderStockCard(w, r, http.StatusUnprocessableEntity, domain.FieldErrors{"wo_qty": "err.insufficient"})
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.written_off")
	redirect(w, r, "/stock/"+strconv.FormatInt(partID, 10))
}

// ---- service templates ----

func (s *Server) templates(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.Templates.List(r.Context(), scope(r), false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "services", list)
	v.Title = s.T(r, "services.title")
	s.render(w, r, http.StatusOK, "services/list", v)
}

type templateForm struct {
	Template app.TemplateView
	Parts    []domain.Part
}

func (s *Server) renderTemplateForm(w http.ResponseWriter, r *http.Request, code int, t app.TemplateView, fe domain.FieldErrors) {
	parts, err := s.svc.Catalog.Parts(r.Context(), app.PartFilter{Limit: 2000})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "services", templateForm{Template: t, Parts: parts})
	v.Title = s.T(r, "services.new")
	if t.ID != 0 {
		v.Title = t.Name
	}
	v.Errors = fe
	s.render(w, r, code, "services/form", v)
}

func (s *Server) templateNew(w http.ResponseWriter, r *http.Request) {
	s.renderTemplateForm(w, r, http.StatusOK, app.TemplateView{ServiceTemplate: domain.ServiceTemplate{Active: true}}, nil)
}

func (s *Server) templateEdit(w http.ResponseWriter, r *http.Request) {
	t, err := s.svc.Templates.Get(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderTemplateForm(w, r, http.StatusOK, t, nil)
}

// templateSave handles create and update; items come as parallel arrays item_part[] / item_qty[].
func (s *Server) templateSave(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	t := domain.ServiceTemplate{ID: pathID(r, "id"), Name: f.str("name"), Active: f.bool("active")}
	if p := f.money("sale_price", true); p != nil {
		t.SalePrice = *p
	}
	parts, qtys := r.PostForm["item_part"], r.PostForm["item_qty"]
	for i := range parts {
		id, _ := strconv.ParseInt(parts[i], 10, 64)
		if id == 0 || i >= len(qtys) || qtys[i] == "" {
			continue
		}
		q, err := domain.ParseQty(qtys[i])
		if err != nil {
			f.fe.Add("items", "err.number")
			continue
		}
		t.Items = append(t.Items, domain.TemplateItem{PartID: id, Qty: q})
	}
	err := f.err()
	if err == nil {
		_, err = s.svc.Templates.Save(r.Context(), scope(r), t)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderTemplateForm(w, r, http.StatusUnprocessableEntity, app.TemplateView{ServiceTemplate: t}, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/services")
}
