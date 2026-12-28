package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

func (s *Server) orderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /orders", requireAuth(s.orderList))
	mux.HandleFunc("GET /orders/new", requireAuth(s.orderNew))
	mux.HandleFunc("POST /orders", requireAuth(s.orderCreate))
	mux.HandleFunc("GET /orders/{id}", requireAuth(s.orderShow))
	mux.HandleFunc("POST /orders/{id}", requireAuth(s.orderUpdate))
	mux.HandleFunc("POST /orders/{id}/status", requireAuth(s.orderStatus))
	mux.HandleFunc("POST /orders/{id}/services", requireAuth(s.orderAddService))
	mux.HandleFunc("POST /orders/{id}/components", requireAuth(s.orderAddComponent))
	mux.HandleFunc("GET /orders/{id}/replace-candidates", requireAuth(s.replaceCandidates))
	mux.HandleFunc("POST /orders/{id}/lines/{line}", requireAuth(s.orderUpdateLine))
	mux.HandleFunc("POST /orders/{id}/lines/{line}/delete", requireAuth(s.orderRemoveLine))
	mux.HandleFunc("POST /orders/{id}/lines/{line}/items", requireAuth(s.orderAddItem))
	mux.HandleFunc("POST /orders/{id}/lines/{line}/items/{item}", requireAuth(s.orderUpdateItem))
	mux.HandleFunc("POST /orders/{id}/lines/{line}/items/{item}/delete", requireAuth(s.orderRemoveItem))
}

type orderListData struct {
	Board    map[domain.OrderStatus][]app.OrderRow
	Open     []domain.OrderStatus
	List     app.Paged[app.OrderRow]
	Statuses []domain.OrderStatus
	All      bool
}

var allStatuses = []domain.OrderStatus{domain.StatusAccepted, domain.StatusInProgress, domain.StatusWaitingParts,
	domain.StatusReady, domain.StatusIssued, domain.StatusCancelled}

// orderList: the board of open orders by default; ?view=all — searchable list.
func (s *Server) orderList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	d := orderListData{Open: domain.OpenStatuses, Statuses: allStatuses, All: q.Get("view") == "all"}
	var err error
	if d.All {
		f := app.OrderFilter{Q: q.Get("q")}
		if st := q.Get("status"); st != "" {
			f.Statuses = []domain.OrderStatus{domain.OrderStatus(st)}
		}
		if t, e := time.Parse("2006-01-02", q.Get("from")); e == nil {
			f.From = &t
		}
		if t, e := time.Parse("2006-01-02", q.Get("to")); e == nil {
			f.To = &t
		}
		d.List, err = s.svc.Orders.List(r.Context(), scope(r), f, app.Page{Number: queryInt(r, "page", 1)})
	} else {
		d.Board, err = s.svc.Orders.Board(r.Context(), scope(r))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "orders", d)
	v.Title = s.T(r, "orders.title")
	if r.Header.Get("HX-Target") == "order-rows" {
		s.fragment(w, r, http.StatusOK, "orders/list", "rows", v)
		return
	}
	s.render(w, r, http.StatusOK, "orders/list", v)
}

type intakeData struct {
	Models   []domain.DeviceModel
	Client   *domain.Client
	ClientID int64
	Devices  []domain.Device
	Today    string
}

func (s *Server) renderIntake(w http.ResponseWriter, r *http.Request, code int, clientID int64, fe domain.FieldErrors) {
	models, err := s.svc.Catalog.AllModels(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := intakeData{Models: models, ClientID: clientID, Today: app.Today(s.clock).Format("2006-01-02")}
	if clientID != 0 {
		c, err := s.svc.Clients.Get(r.Context(), scope(r), clientID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.Client = &c
		if d.Devices, err = s.svc.Clients.Devices(r.Context(), scope(r), clientID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	v := s.view(r, "orders", d)
	v.Title = s.T(r, "orders.new")
	v.Errors = fe
	if fe != nil {
		v.Form = r.PostForm
	}
	s.render(w, r, code, "orders/new", v)
}

func (s *Server) orderNew(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("client_id"), 10, 64)
	s.renderIntake(w, r, http.StatusOK, id, nil)
}

func (s *Server) orderCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	in := domain.Intake{ClientID: f.id("client_id"), DeviceID: f.id("device_id"), ReceivedOn: f.date("received_on"),
		Complaint: f.str("complaint"), SpeedBefore: f.speed("speed_before"), BBMassG: f.float("bb_mass_g", 0.20),
		ShotsSinceLastVisit: f.int64Ptr("shots")}
	if in.ClientID == 0 {
		in.NewClient = &domain.Client{FirstName: f.str("client_first_name"), LastName: f.str("client_last_name"),
			Phone: f.str("client_phone"), Team: f.str("client_team")}
	}
	if in.DeviceID == 0 {
		in.NewDevice = &domain.Device{ModelID: f.id("device_model_id"), Serial: f.str("device_serial"), Label: f.str("device_label")}
		if in.NewDevice.ModelID == 0 {
			f.fe.Add("device_model_id", "err.required")
		}
	}
	err := f.err()
	if err == nil {
		var id int64
		id, err = s.svc.Orders.Create(r.Context(), scope(r), in)
		if err == nil {
			s.setFlash(w, "flash.order_created")
			redirect(w, r, "/orders/"+strconv.FormatInt(id, 10))
			return
		}
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderIntake(w, r, http.StatusUnprocessableEntity, in.ClientID, fe)
		return
	}
	s.fail(w, r, err)
}

type orderData struct {
	Order       domain.Order
	Totals      domain.Totals
	Log         []app.StatusChange
	Templates   []domain.ServiceTemplate
	Components  []domain.StockItem
	Consumable  []domain.StockItem
	AllParts    []domain.Part
	Message     string // page-level (status changes), shown at the top
	WorkMessage string // shown in the work block (HTMX updates of lines)
}

func (s *Server) orderData(r *http.Request, id int64) (orderData, error) {
	ctx, sc := r.Context(), scope(r)
	o, err := s.svc.Orders.Get(ctx, sc, id)
	if err != nil {
		return orderData{}, err
	}
	d := orderData{Order: o, Totals: o.Totals()}
	if d.Log, err = s.svc.Orders.StatusLog(ctx, sc, id); err != nil {
		return d, err
	}
	if o.Status.Editable() {
		if err := s.editingData(ctx, sc, &d); err != nil {
			return d, err
		}
	}
	return d, nil
}

// editingData: templates, stock and the parts catalogue for the forms of an editable order.
func (s *Server) editingData(ctx context.Context, sc domain.Scope, d *orderData) error {
	var err error
	if d.Templates, err = s.svc.Templates.Active(ctx, sc); err != nil {
		return err
	}
	items, err := s.svc.Inventory.List(ctx, sc, app.StockFilter{})
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Part.Kind == domain.KindComponent {
			d.Components = append(d.Components, it)
		} else {
			d.Consumable = append(d.Consumable, it)
		}
	}
	d.AllParts, err = s.svc.Catalog.Parts(ctx, app.PartFilter{Kind: domain.KindComponent, Limit: 2000})
	return err
}

func (s *Server) orderShow(w http.ResponseWriter, r *http.Request) {
	s.renderOrder(w, r, http.StatusOK, nil, "")
}

func (s *Server) renderOrder(w http.ResponseWriter, r *http.Request, code int, fe domain.FieldErrors, msg string) {
	d, err := s.orderData(r, pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d.Message = msg
	v := s.view(r, "orders", d)
	v.Title = s.T(r, "orders.number", d.Order.Number())
	v.Errors = fe
	if fe != nil {
		v.Form = r.PostForm
	}
	s.render(w, r, code, "orders/show", v)
}

// work re-renders the "work" block (lines + totals + add forms) after an HTMX change.
func (s *Server) work(w http.ResponseWriter, r *http.Request, err error) {
	code, msg := http.StatusOK, ""
	var fe domain.FieldErrors
	if err != nil {
		if m, ok := s.userMessage(r, err); ok {
			code, msg = http.StatusUnprocessableEntity, m
		} else if f, ok := isFieldErr(err); ok {
			code, fe = http.StatusUnprocessableEntity, f
			msg = s.T(r, "flash.check_form")
		} else {
			s.fail(w, r, err)
			return
		}
	}
	if r.Header.Get("HX-Request") != "true" {
		if err == nil {
			redirect(w, r, "/orders/"+r.PathValue("id"))
			return
		}
		s.renderOrder(w, r, code, fe, msg)
		return
	}
	d, derr := s.orderData(r, pathID(r, "id"))
	if derr != nil {
		s.fail(w, r, derr)
		return
	}
	d.WorkMessage = msg
	v := s.view(r, "orders", d)
	v.Errors = fe
	if err != nil {
		v.Form = r.PostForm // keep what was typed in the add forms
	}
	s.fragment(w, r, code, "orders/show", "work", v)
}

func (s *Server) orderUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	info := app.OrderInfo{Complaint: f.str("complaint"), Notes: f.str("notes"), ReceivedOn: f.date("received_on"),
		SpeedBefore: f.speed("speed_before"), SpeedAfter: f.speed("speed_after"), BBMassG: f.float("bb_mass_g", 0.20),
		ShotsSinceLastVisit: f.int64Ptr("shots")}
	err := f.err()
	if err == nil {
		err = s.svc.Orders.UpdateInfo(r.Context(), scope(r), pathID(r, "id"), info)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderOrder(w, r, http.StatusUnprocessableEntity, fe, "")
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/orders/"+r.PathValue("id"))
}

func (s *Server) orderStatus(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	in := app.StatusInput{To: domain.OrderStatus(f.str("to")), SpeedAfter: f.speed("speed_after"), NotMeasured: f.bool("not_measured"),
		IssuedOn: f.date("issued_on")}
	err := f.err()
	if err == nil {
		err = s.svc.Orders.SetStatus(r.Context(), scope(r), pathID(r, "id"), in)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderOrder(w, r, http.StatusUnprocessableEntity, fe, s.T(r, "flash.check_form"))
		return
	}
	if msg, ok := s.userMessage(r, err); ok {
		s.renderOrder(w, r, http.StatusConflict, nil, msg)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.status_changed")
	redirect(w, r, "/orders/"+r.PathValue("id"))
}

func (s *Server) orderAddService(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	in := app.ServiceInput{TemplateID: f.id("template_id"), Name: f.str("name"), Price: f.money("price", false), Qty: f.qty("qty", false)}
	err := f.err()
	if err == nil {
		err = s.svc.Orders.AddService(r.Context(), scope(r), pathID(r, "id"), in)
	}
	s.work(w, r, err)
}

func (s *Server) orderAddComponent(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	in := app.ComponentInput{PartID: f.id("part_id"), Qty: f.qty("qty", false), Price: f.money("price", false),
		ClientSupplied: f.bool("client_supplied"), Replaces: f.ids("replaces")}
	if in.ClientSupplied && f.id("client_part_id") != 0 {
		in.PartID = f.id("client_part_id")
	}
	err := f.err()
	if err == nil {
		err = s.svc.Orders.AddComponent(r.Context(), scope(r), pathID(r, "id"), in)
	}
	s.work(w, r, err)
}

func (s *Server) replaceCandidates(w http.ResponseWriter, r *http.Request) {
	partID, _ := strconv.ParseInt(r.URL.Query().Get("part_id"), 10, 64)
	if partID == 0 {
		partID, _ = strconv.ParseInt(r.URL.Query().Get("client_part_id"), 10, 64)
	}
	var cands []domain.Installation
	if partID != 0 {
		var err error
		if cands, err = s.svc.Orders.ReplaceCandidates(r.Context(), scope(r), pathID(r, "id"), partID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.fragment(w, r, http.StatusOK, "orders/show", "replace-candidates", s.view(r, "", cands))
}

func (s *Server) orderUpdateLine(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	qty := f.qty("qty", true)
	price := f.money("price", true)
	err := f.err()
	if err == nil {
		err = s.svc.Orders.UpdateLine(r.Context(), scope(r), pathID(r, "id"), pathID(r, "line"), f.str("name"), qty, *price)
	}
	s.work(w, r, err)
}

func (s *Server) orderRemoveLine(w http.ResponseWriter, r *http.Request) {
	s.work(w, r, s.svc.Orders.RemoveLine(r.Context(), scope(r), pathID(r, "id"), pathID(r, "line")))
}

func (s *Server) orderAddItem(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	qty := f.qty("qty", true)
	err := f.err()
	if err == nil {
		err = s.svc.Orders.AddItem(r.Context(), scope(r), pathID(r, "id"), pathID(r, "line"), f.id("part_id"), qty)
	}
	s.work(w, r, err)
}

func (s *Server) orderUpdateItem(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	qty := f.qty("qty", true)
	err := f.err()
	if err == nil {
		err = s.svc.Orders.UpdateItemQty(r.Context(), scope(r), pathID(r, "id"), pathID(r, "line"), pathID(r, "item"), qty)
	}
	s.work(w, r, err)
}

func (s *Server) orderRemoveItem(w http.ResponseWriter, r *http.Request) {
	s.work(w, r, s.svc.Orders.RemoveItem(r.Context(), scope(r), pathID(r, "id"), pathID(r, "line"), pathID(r, "item")))
}
