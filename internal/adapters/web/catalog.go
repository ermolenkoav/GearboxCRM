package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

func (s *Server) catalogRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /catalog", requireAuth(func(w http.ResponseWriter, r *http.Request) { redirect(w, r, "/catalog/parts") }))
	mux.HandleFunc("GET /catalog/parts", requireAuth(s.parts))
	mux.HandleFunc("GET /catalog/parts/new", requireAuth(s.partNew))
	mux.HandleFunc("POST /catalog/parts", requireAuth(s.partCreate))
	mux.HandleFunc("GET /catalog/{tab}/merge", requireAdmin(s.mergeForm))
	mux.HandleFunc("POST /catalog/parts/merge", requireAdmin(s.partsMerge))
	mux.HandleFunc("POST /catalog/models/merge", requireAdmin(s.modelsMerge))
	mux.HandleFunc("POST /catalog/manufacturers/merge", requireAdmin(s.manufacturersMerge))
	mux.HandleFunc("GET /catalog/parts/{id}/edit", requireAdmin(s.partEdit))
	mux.HandleFunc("POST /catalog/parts/{id}", requireAdmin(s.partUpdate))
	mux.HandleFunc("POST /catalog/parts/{id}/delete", requireAdmin(s.partDelete))
	mux.HandleFunc("GET /catalog/models", requireAuth(s.models))
	mux.HandleFunc("POST /catalog/models", requireAuth(s.modelCreate))
	mux.HandleFunc("POST /catalog/models/{id}", requireAdmin(s.modelUpdate))
	mux.HandleFunc("POST /catalog/models/{id}/delete", requireAdmin(s.modelDelete))
	mux.HandleFunc("GET /catalog/manufacturers", requireAuth(s.manufacturers))
	mux.HandleFunc("POST /catalog/manufacturers", requireAuth(s.manufacturerCreate))
	mux.HandleFunc("POST /catalog/manufacturers/{id}", requireAdmin(s.manufacturerUpdate))
	mux.HandleFunc("POST /catalog/manufacturers/{id}/delete", requireAdmin(s.manufacturerDelete))
	mux.HandleFunc("GET /catalog/categories", requireAuth(s.categoriesPage))
	mux.HandleFunc("POST /catalog/categories", requireAdmin(s.categorySave))
}

type catalogData struct {
	Tab           string
	Parts         []domain.Part
	Models        []domain.DeviceModel
	Manufacturers []domain.Manufacturer
	Categories    []domain.PartCategory
	CatMap        map[string]domain.PartCategory
	Part          domain.Part
	Units         []domain.Unit
	Merge         []mergeOption // admin: candidates for the "merge duplicates" form (loaded on demand)
	MergeHint     string        // i18n key of the tab-specific merge hint
}

type mergeOption struct {
	ID    int64
	Title string
}

func (s *Server) catalogView(w http.ResponseWriter, r *http.Request, tab string) (catalogData, bool) {
	ctx := r.Context()
	d := catalogData{Tab: tab, Units: domain.Units, MergeHint: mergeHints[tab]}
	var err error
	if d.Manufacturers, err = s.svc.Catalog.Manufacturers(ctx, ""); err != nil {
		s.fail(w, r, err)
		return d, false
	}
	if d.Categories, err = s.svc.Catalog.Categories(ctx); err != nil {
		s.fail(w, r, err)
		return d, false
	}
	d.CatMap = map[string]domain.PartCategory{}
	for _, c := range d.Categories {
		d.CatMap[c.Code] = c
	}
	return d, true
}

func (s *Server) renderCatalog(w http.ResponseWriter, r *http.Request, code int, page string, d catalogData, fe domain.FieldErrors) {
	v := s.view(r, "catalog", d)
	v.Title = s.T(r, "catalog.title")
	v.Errors = fe
	if r.Method == http.MethodPost {
		v.Query = refererQuery(r) // the list keeps the page's filters — so do the inputs
	}
	if fe != nil {
		v.Form = r.PostForm
	}
	if r.Header.Get("HX-Target") == "catalog-rows" {
		s.fragment(w, r, code, page, "rows", v)
		return
	}
	s.render(w, r, code, page, v)
}

func (s *Server) parts(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "parts")
	if !ok {
		return
	}
	var err error
	if d.Parts, err = s.svc.Catalog.Parts(r.Context(), partFilter(r.URL.Query())); err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderCatalog(w, r, http.StatusOK, "catalog/parts", d, nil)
}

func (s *Server) partNew(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "parts")
	if !ok {
		return
	}
	d.Part = domain.Part{Kind: domain.KindComponent, Unit: domain.UnitPcs}
	s.renderCatalog(w, r, http.StatusOK, "catalog/part_form", d, nil)
}

func partFromForm(f *form) domain.Part {
	p := domain.Part{Name: f.str("name"), Kind: domain.PartKind(f.str("kind")), Unit: domain.Unit(f.str("unit")), Comment: f.str("comment")}
	if id := f.id("manufacturer_id"); id != 0 {
		p.ManufacturerID = &id
	}
	if c := f.str("category"); c != "" {
		p.CategoryCode = &c
	}
	return p
}

func (s *Server) partFormError(w http.ResponseWriter, r *http.Request, p domain.Part, fe domain.FieldErrors) {
	d, ok := s.catalogView(w, r, "parts")
	if !ok {
		return
	}
	d.Part = p
	s.renderCatalog(w, r, http.StatusUnprocessableEntity, "catalog/part_form", d, fe)
}

func (s *Server) partCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	p := partFromForm(f)
	out, err := s.svc.Catalog.CreatePart(r.Context(), p)
	if fe, ok := isFieldErr(err); ok {
		s.partFormError(w, r, p, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	if f.str("then") == "stock" {
		redirect(w, r, "/stock/"+strconv.FormatInt(out.ID, 10))
		return
	}
	redirect(w, r, "/catalog/parts")
}

func (s *Server) partEdit(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "parts")
	if !ok {
		return
	}
	p, err := s.svc.Catalog.Part(r.Context(), pathID(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d.Part = p
	s.renderCatalog(w, r, http.StatusOK, "catalog/part_form", d, nil)
}

func (s *Server) partUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	p := partFromForm(f)
	p.ID = pathID(r, "id")
	actor, _ := userFrom(r)
	err := s.svc.Catalog.UpdatePart(r.Context(), actor, p)
	if fe, ok := isFieldErr(err); ok {
		s.partFormError(w, r, p, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, "/catalog/parts")
}

func (s *Server) partDelete(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFrom(r)
	if err := s.svc.Catalog.DeletePart(r.Context(), actor, pathID(r, "id")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.deleted")
	redirect(w, r, "/catalog/parts")
}

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "models")
	if !ok {
		return
	}
	var err error
	if d.Models, err = s.svc.Catalog.Models(r.Context(), r.URL.Query().Get("q")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderCatalog(w, r, http.StatusOK, "catalog/models", d, nil)
}

func (s *Server) catalogError(w http.ResponseWriter, r *http.Request, tab string, fe domain.FieldErrors) {
	switch tab {
	case "parts":
		d, ok := s.catalogView(w, r, tab)
		if !ok {
			return
		}
		var err error
		if d.Parts, err = s.svc.Catalog.Parts(r.Context(), partFilter(refererQuery(r))); err != nil {
			s.fail(w, r, err)
			return
		}
		if s.fillMerge(w, r, &d) {
			s.renderCatalog(w, r, http.StatusUnprocessableEntity, "catalog/parts", d, fe)
		}
	case "models":
		d, ok := s.catalogView(w, r, tab)
		if !ok {
			return
		}
		var err error
		if d.Models, err = s.svc.Catalog.Models(r.Context(), refererQuery(r).Get("q")); err != nil {
			s.fail(w, r, err)
			return
		}
		if s.fillMerge(w, r, &d) {
			s.renderCatalog(w, r, http.StatusUnprocessableEntity, "catalog/models", d, fe)
		}
	case "manufacturers":
		d, ok := s.catalogView(w, r, tab)
		if !ok || !s.fillMerge(w, r, &d) {
			return
		}
		s.renderCatalog(w, r, http.StatusUnprocessableEntity, "catalog/manufacturers", d, fe)
	default:
		d, ok := s.catalogView(w, r, tab)
		if !ok {
			return
		}
		s.renderCatalog(w, r, http.StatusUnprocessableEntity, "catalog/categories", d, fe)
	}
}

// done handles the common "field error → re-render, other error → fail, ok → redirect".
func (s *Server) done(w http.ResponseWriter, r *http.Request, err error, tab, to string) {
	if fe, ok := isFieldErr(err); ok {
		s.catalogError(w, r, tab, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setFlash(w, "flash.saved")
	redirect(w, r, to)
}

func (s *Server) modelCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	_, err := s.svc.Catalog.CreateModel(r.Context(), f.id("manufacturer_id"), f.str("name"))
	s.done(w, r, err, "models", backTo(r, "/catalog/models"))
}

func (s *Server) modelUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	s.done(w, r, s.svc.Catalog.UpdateModel(r.Context(), actor, pathID(r, "id"), f.id("manufacturer_id"), f.str("name")), "models", "/catalog/models")
}

func (s *Server) modelDelete(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFrom(r)
	s.done(w, r, s.svc.Catalog.DeleteModel(r.Context(), actor, pathID(r, "id")), "models", "/catalog/models")
}

func (s *Server) manufacturers(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "manufacturers")
	if !ok {
		return
	}
	s.renderCatalog(w, r, http.StatusOK, "catalog/manufacturers", d, nil)
}

func (s *Server) manufacturerCreate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	_, err := s.svc.Catalog.CreateManufacturer(r.Context(), f.str("name"))
	s.done(w, r, err, "manufacturers", backTo(r, "/catalog/manufacturers"))
}

func (s *Server) manufacturerUpdate(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	s.done(w, r, s.svc.Catalog.RenameManufacturer(r.Context(), actor, pathID(r, "id"), f.str("name")), "manufacturers", "/catalog/manufacturers")
}

func (s *Server) manufacturerDelete(w http.ResponseWriter, r *http.Request) {
	actor, _ := userFrom(r)
	s.done(w, r, s.svc.Catalog.DeleteManufacturer(r.Context(), actor, pathID(r, "id")), "manufacturers", "/catalog/manufacturers")
}

func (s *Server) categoriesPage(w http.ResponseWriter, r *http.Request) {
	d, ok := s.catalogView(w, r, "categories")
	if !ok {
		return
	}
	s.renderCatalog(w, r, http.StatusOK, "catalog/categories", d, nil)
}

func (s *Server) categorySave(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	err := s.svc.Catalog.SaveCategory(r.Context(), actor, domain.PartCategory{Code: f.str("code"), NameRU: f.str("name_ru"), NameEN: f.str("name_en")})
	s.done(w, r, err, "categories", "/catalog/categories")
}

// ---- merging duplicates (admin) ----

// fillMerge loads the full list of the tab's records for the merge form (admins only).
func (s *Server) fillMerge(w http.ResponseWriter, r *http.Request, d *catalogData) bool {
	if u, _ := userFrom(r); !u.IsAdmin() {
		return true
	}
	ctx := r.Context()
	switch d.Tab {
	case "parts":
		parts, err := s.svc.Catalog.AllParts(ctx)
		if err != nil {
			s.fail(w, r, err)
			return false
		}
		for _, p := range parts {
			d.Merge = append(d.Merge, mergeOption{ID: p.ID, Title: p.Title() + " · " + s.T(r, "kind."+string(p.Kind)) + ", " + s.T(r, "unit."+string(p.Unit))})
		}
	case "models":
		models, err := s.svc.Catalog.AllModels(ctx)
		if err != nil {
			s.fail(w, r, err)
			return false
		}
		for _, m := range models {
			d.Merge = append(d.Merge, mergeOption{ID: m.ID, Title: m.Title()})
		}
	case "manufacturers":
		for _, m := range d.Manufacturers {
			d.Merge = append(d.Merge, mergeOption{ID: m.ID, Title: m.Name})
		}
	}
	return true
}

func (s *Server) merge(w http.ResponseWriter, r *http.Request, tab string,
	do func(actor domain.User, from, into int64) error) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	from, into := f.id("from"), f.id("into")
	err := domain.FieldErrors{}
	if from == 0 {
		err.Add("from", "err.required")
	}
	if into == 0 {
		err.Add("into", "err.required")
	}
	if err.Err() != nil {
		s.catalogError(w, r, tab, err)
		return
	}
	if e := do(actor, from, into); e != nil {
		var conflict *domain.MergeConflictError
		if errors.As(e, &conflict) { // message with the part name, already translated
			s.catalogError(w, r, tab, domain.FieldErrors{"into": literal(s.T(r, "err.merge_part_conflict", conflict.PartName))})
			return
		}
		if fe, ok := isFieldErr(e); ok {
			s.catalogError(w, r, tab, fe)
			return
		}
		s.fail(w, r, e)
		return
	}
	s.setFlash(w, "flash.merged")
	redirect(w, r, "/catalog/"+tab)
}

func (s *Server) partsMerge(w http.ResponseWriter, r *http.Request) {
	s.merge(w, r, "parts", func(a domain.User, from, into int64) error {
		return s.svc.Catalog.MergeParts(r.Context(), a, from, into)
	})
}

func (s *Server) modelsMerge(w http.ResponseWriter, r *http.Request) {
	s.merge(w, r, "models", func(a domain.User, from, into int64) error {
		return s.svc.Catalog.MergeModels(r.Context(), a, from, into)
	})
}

func (s *Server) manufacturersMerge(w http.ResponseWriter, r *http.Request) {
	s.merge(w, r, "manufacturers", func(a domain.User, from, into int64) error {
		return s.svc.Catalog.MergeManufacturers(r.Context(), a, from, into)
	})
}

func partFilter(q url.Values) app.PartFilter {
	return app.PartFilter{Q: q.Get("q"), Kind: domain.PartKind(q.Get("kind")), Category: q.Get("category")}
}

// refererQuery is the query of the page a form was posted from (its list filters).
func refererQuery(r *http.Request) url.Values {
	if u, err := url.Parse(r.Header.Get("Referer")); err == nil {
		return u.Query()
	}
	return url.Values{}
}

var mergeHints = map[string]string{
	"parts":         "catalog.merge_hint_parts",
	"manufacturers": "catalog.merge_hint_manufacturers",
}

// mergeForm renders the merge form body when the admin opens it (no limit, loaded once).
func (s *Server) mergeForm(w http.ResponseWriter, r *http.Request) {
	tab := r.PathValue("tab")
	if _, ok := mergeHints[tab]; !ok && tab != "models" {
		http.NotFound(w, r)
		return
	}
	d, ok := s.catalogView(w, r, tab)
	if !ok || !s.fillMerge(w, r, &d) {
		return
	}
	s.fragment(w, r, http.StatusOK, "catalog/"+tab, "merge-body", s.view(r, "catalog", d))
}
