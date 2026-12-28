package web

import (
	"log/slog"
	"net/http"
	"strconv"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

func (s *Server) clientRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /clients", requireAuth(s.clientList))
	mux.HandleFunc("GET /clients/new", requireAuth(s.clientNew))
	mux.HandleFunc("POST /clients", requireAuth(s.clientCreate))
	mux.HandleFunc("GET /clients/{id}", requireAuth(s.clientShow))
	mux.HandleFunc("GET /clients/{id}/edit", requireAuth(s.clientEdit))
	mux.HandleFunc("POST /clients/{id}", requireAuth(s.clientUpdate))
	mux.HandleFunc("POST /clients/{id}/delete", requireAuth(s.clientDelete))
	mux.HandleFunc("GET /clients/{id}/devices/new", requireAuth(s.deviceNew))
	mux.HandleFunc("POST /clients/{id}/devices", requireAuth(s.deviceCreate))
	mux.HandleFunc("GET /devices/{id}", requireAuth(s.deviceShow))
	mux.HandleFunc("GET /devices/{id}/edit", requireAuth(s.deviceEdit))
	mux.HandleFunc("POST /devices/{id}", requireAuth(s.deviceUpdate))
	mux.HandleFunc("POST /devices/{id}/installations", requireAuth(s.installationAdd))
	mux.HandleFunc("POST /devices/{id}/installations/{iid}/delete", requireAuth(s.installationDelete))
	mux.HandleFunc("GET /lookup/clients", requireAuth(s.lookupClients))
	mux.HandleFunc("GET /lookup/devices", requireAuth(s.lookupDevices))
}

func (s *Server) clientList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	list, err := s.svc.Clients.List(r.Context(), scope(r), q, app.Page{Number: queryInt(r, "page", 1)})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "clients", list)
	v.Title = s.T(r, "clients.title")
	if r.Header.Get("HX-Trigger-Name") == "q" || r.Header.Get("HX-Target") == "client-rows" {
		s.fragment(w, r, http.StatusOK, "clients/list", "rows", v)
		return
	}
	s.render(w, r, http.StatusOK, "clients/list", v)
}

type clientForm struct {
	Client    domain.Client
	Duplicate *domain.Client
}

func (s *Server) renderClientForm(w http.ResponseWriter, r *http.Request, code int, cf clientForm, fe domain.FieldErrors) {
	v := s.view(r, "clients", cf)
	v.Errors = fe
	v.Title = s.T(r, "clients.new")
	if cf.Client.ID != 0 {
		v.Title = cf.Client.FullName()
	}
	s.render(w, r, code, "clients/form", v)
}

func (s *Server) clientNew(w http.ResponseWriter, r *http.Request) {
	s.renderClientForm(w, r, http.StatusOK, clientForm{}, nil)
}

func clientFromForm(f *form) domain.Client {
	return domain.Client{FirstName: f.str("first_name"), LastName: f.str("last_name"), Phone: f.str("phone"),
		Team: f.str("team"), Info: f.str("info")}
}

func (s *Server) clientCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	c := clientFromForm(f)
	out, err := s.svc.Clients.Create(r.Context(), scope(r), c)
	if dup, ok := isDuplicateClient(err); ok {
		s.renderClientForm(w, r, http.StatusUnprocessableEntity, clientForm{Client: c, Duplicate: &dup.Existing},
			domain.FieldErrors{"phone": "err.client_exists"})
		return
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderClientForm(w, r, http.StatusUnprocessableEntity, clientForm{Client: c}, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/clients/"+strconv.FormatInt(out.ID, 10))
}

func (s *Server) clientShow(w http.ResponseWriter, r *http.Request) {
	card, err := s.svc.Clients.Card(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "clients", card)
	v.Title = card.Client.FullName()
	s.render(w, r, http.StatusOK, "clients/show", v)
}

func (s *Server) clientEdit(w http.ResponseWriter, r *http.Request) {
	c, err := s.svc.Clients.Get(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderClientForm(w, r, http.StatusOK, clientForm{Client: c}, nil)
}

func (s *Server) clientUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	c := clientFromForm(f)
	c.ID = pathID(r, "id")
	err := s.svc.Clients.Update(r.Context(), scope(r), c)
	if fe, ok := isFieldErr(err); ok {
		s.renderClientForm(w, r, http.StatusUnprocessableEntity, clientForm{Client: c}, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/clients/"+strconv.FormatInt(c.ID, 10))
}

func (s *Server) clientDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.Clients.Delete(r.Context(), scope(r), pathID(r, "id")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.deleted")
	redirect(w, r, "/clients")
}

// ---- devices ----

type deviceForm struct {
	Device domain.Device
	Client domain.Client
	Models []domain.DeviceModel
}

func (s *Server) renderDeviceForm(w http.ResponseWriter, r *http.Request, code int, d domain.Device, fe domain.FieldErrors) {
	c, err := s.svc.Clients.Get(r.Context(), scope(r), d.ClientID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	models, err := s.svc.Catalog.AllModels(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "clients", deviceForm{Device: d, Client: c, Models: models})
	v.Errors = fe
	v.Title = s.T(r, "devices.new")
	if d.ID != 0 {
		v.Title = d.Title()
	}
	s.render(w, r, code, "devices/form", v)
}

func (s *Server) deviceNew(w http.ResponseWriter, r *http.Request) {
	s.renderDeviceForm(w, r, http.StatusOK, domain.Device{ClientID: pathID(r, "id")}, nil)
}

func deviceFromForm(f *form) domain.Device {
	return domain.Device{ModelID: f.id("model_id"), Serial: f.str("serial"), Label: f.str("label"), Notes: f.str("notes")}
}

func (s *Server) deviceCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	d := deviceFromForm(f)
	d.ClientID = pathID(r, "id")
	out, err := s.svc.Clients.CreateDevice(r.Context(), scope(r), d)
	if fe, ok := isFieldErr(err); ok {
		s.renderDeviceForm(w, r, http.StatusUnprocessableEntity, d, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/devices/"+strconv.FormatInt(out.ID, 10))
}

type deviceCardData struct {
	app.DeviceCard
	Parts      []domain.Part
	Categories map[string]domain.PartCategory
}

func (s *Server) deviceShow(w http.ResponseWriter, r *http.Request) {
	s.renderDeviceCard(w, r, http.StatusOK, nil)
}

func (s *Server) renderDeviceCard(w http.ResponseWriter, r *http.Request, code int, fe domain.FieldErrors) {
	card, err := s.svc.Clients.DeviceCard(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	parts, err := s.svc.Catalog.Parts(r.Context(), app.PartFilter{Kind: domain.KindComponent, Limit: 1000})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "clients", deviceCardData{DeviceCard: card, Parts: parts, Categories: s.categories(r)})
	v.Title = card.Device.Title()
	if fe != nil {
		v.Errors, v.Form = fe, r.PostForm
	}
	s.render(w, r, code, "devices/show", v)
}

func (s *Server) deviceEdit(w http.ResponseWriter, r *http.Request) {
	d, err := s.svc.Clients.Device(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderDeviceForm(w, r, http.StatusOK, d, nil)
}

func (s *Server) deviceUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	cur, err := s.svc.Clients.Device(r.Context(), scope(r), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := deviceFromForm(f)
	d.ID, d.ClientID = cur.ID, cur.ClientID
	err = s.svc.Clients.UpdateDevice(r.Context(), scope(r), d)
	if fe, ok := isFieldErr(err); ok {
		s.renderDeviceForm(w, r, http.StatusUnprocessableEntity, d, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/devices/"+strconv.FormatInt(d.ID, 10))
}

func (s *Server) installationAdd(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	id := pathID(r, "id")
	qty := f.qty("qty", false)
	if qty == 0 {
		qty = domain.QtyOf(1)
	}
	on := f.date("installed_on")
	err := f.err()
	if err == nil {
		err = s.svc.Clients.AddManualInstallation(r.Context(), scope(r), id, f.id("part_id"), qty, on)
	}
	if fe, ok := isFieldErr(err); ok {
		s.renderDeviceCard(w, r, http.StatusUnprocessableEntity, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/devices/"+strconv.FormatInt(id, 10))
}

func (s *Server) installationDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := s.svc.Clients.DeleteManualInstallation(r.Context(), scope(r), id, pathID(r, "iid")); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/devices/"+strconv.FormatInt(id, 10))
}

// lookupClients: search results for the intake form (radio list).
func (s *Server) lookupClients(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("client_q")
	var list app.Paged[app.ClientRow]
	if len(q) >= 2 {
		var err error
		if list, err = s.svc.Clients.List(r.Context(), scope(r), q, app.Page{Size: 10}); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.fragment(w, r, http.StatusOK, "orders/new", "client-results", s.view(r, "", list))
}

// lookupDevices: the selected client's devices for the intake form.
func (s *Server) lookupDevices(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("client_id"), 10, 64)
	devs, err := s.svc.Clients.Devices(r.Context(), scope(r), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	models, err := s.svc.Catalog.AllModels(r.Context()) // the "new device" option needs them
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.fragment(w, r, http.StatusOK, "orders/new", "device-choice", s.view(r, "", intakeData{Devices: devs, ClientID: id, Models: models}))
}

// categories returns part categories by code; without them pages show codes instead of names.
func (s *Server) categories(r *http.Request) map[string]domain.PartCategory {
	cats, err := s.svc.Catalog.Categories(r.Context())
	if err != nil {
		slog.Error("categories", "request_id", requestID(r), "err", err)
	}
	m := make(map[string]domain.PartCategory, len(cats))
	for _, c := range cats {
		m[c.Code] = c
	}
	return m
}
