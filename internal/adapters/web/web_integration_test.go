package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"gearboxcrm/internal/adapters/pg"
	"gearboxcrm/internal/adapters/web"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/bootstrap"
	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/metrics"
	"gearboxcrm/internal/platform/password"
	"gearboxcrm/internal/testdb"
)

// client talks to a running application over HTTP, like a browser with HTMX.
type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func (c client) do(method, path string, form url.Values) (int, string) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		c.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func start(t *testing.T) (client, *bootstrap.Services, domain.Scope) {
	t.Helper()
	return startWith(t, testdb.Open(t))
}

func startWith(t *testing.T, db *pg.DB) (client, *bootstrap.Services, domain.Scope) {
	t.Helper()
	clock := app.SystemClock{Loc: time.UTC}
	svc := bootstrap.New(db, bootstrap.Options{Clock: clock, Timezone: "Europe/Moscow",
		Hasher: password.Argon2id{Memory: 1024, Time: 1, Threads: 1}})
	u, err := svc.Auth.CreateUserCLI(context.Background(), domain.NewUser{Login: "boss", DisplayName: "Boss",
		Password: "password-a-1", Role: domain.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	s, err := web.New(svc, web.Options{Dev: true, Version: "test", Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	c := client{t: t, base: srv.URL, http: &http.Client{Jar: jar}}
	if code, _ := c.do(http.MethodPost, "/login", url.Values{"login": {"boss"}, "password": {"password-a-1"}}); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	return c, svc, u.Scope()
}

func TestIntakeAndOrderForms(t *testing.T) {
	c, svc, sc := start(t)
	ctx := context.Background()
	ms, err := svc.Catalog.Manufacturers(ctx, "G&G")
	if err != nil {
		t.Fatal(err)
	}
	model, err := svc.Catalog.CreateModel(ctx, ms[0].ID, "TGM-TEST")
	if err != nil {
		t.Fatal(err)
	}
	cl, err := svc.Clients.Create(ctx, sc, domain.Client{FirstName: "Иван", Phone: "+79160000001"})
	if err != nil {
		t.Fatal(err)
	}

	// a client found by search may bring a new device: its model must be selectable
	if code, body := c.do(http.MethodGet, fmt.Sprintf("/lookup/devices?client_id=%d", cl.ID), nil); code != http.StatusOK || !strings.Contains(body, "TGM-TEST") {
		t.Fatalf("lookup devices: %d\n%s", code, body)
	}

	code, page := c.do(http.MethodPost, "/orders", url.Values{"client_id": {fmt.Sprint(cl.ID)},
		"device_model_id": {fmt.Sprint(model.ID)}, "received_on": {"2026-01-10"}})
	if code != http.StatusOK {
		t.Fatalf("create order: %d", code)
	}
	// a rejected intake keeps the speed unit and the chosen device
	o, err := svc.Orders.List(ctx, sc, app.OrderFilter{}, app.Page{})
	if err != nil {
		t.Fatal(err)
	}
	device := fmt.Sprint(o.Items[0].DeviceID)
	code, body := c.do(http.MethodPost, "/orders", url.Values{"client_id": {fmt.Sprint(cl.ID)}, "device_id": {device},
		"received_on": {"2026-01-11"}, "speed_before": {"290"}, "speed_before_unit": {"fps"}, "bb_mass_g": {"NaN"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `<option value="fps" selected>`) ||
		!strings.Contains(body, `name="device_id" value="`+device+`" checked>`) {
		t.Fatalf("rejected intake: %d\n%s", code, body)
	}

	// inside the add-component form (hx-swap="outerHTML") the pickers must keep their target
	pickers := regexp.MustCompile(`<select[^>]*replace-candidates[^>]*>`).FindAllString(page, -1)
	if len(pickers) != 2 {
		t.Fatalf("replace pickers: %d", len(pickers))
	}
	for _, p := range pickers {
		if !strings.Contains(p, `hx-swap="innerHTML"`) {
			t.Errorf("inherits outerHTML from the form: %s", p)
		}
	}
}

func TestDatabaseDown(t *testing.T) {
	db := testdb.Open(t)
	c, _, _ := startWith(t, db)
	db.Close()
	code, body := c.do(http.MethodGet, "/orders", nil)
	if code != http.StatusInternalServerError || strings.Contains(body, `name="password"`) {
		t.Fatalf("a database failure must not look like a logout: %d", code)
	}
	if code, _ := c.do(http.MethodGet, "/static/app.css", nil); code != http.StatusOK {
		t.Fatalf("static files do not need the database: %d", code)
	}
}

func TestPartFiltersSurviveReload(t *testing.T) {
	c, _, _ := start(t)
	_, body := c.do(http.MethodGet, "/catalog/parts?kind=consumable&category=piston", nil)
	for _, want := range []string{`<option value="consumable" selected>`, `<option value="piston" selected>`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestReceiveForm(t *testing.T) {
	c, svc, sc := start(t)
	ctx := context.Background()
	cat := "piston"
	p, err := svc.Catalog.CreatePart(ctx, domain.Part{Name: "Piston", Kind: domain.KindComponent, Unit: domain.UnitPcs, CategoryCode: &cat})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Inventory.UpdateItem(ctx, sc, p.ID, 100, domain.QtyOf(3)); err != nil {
		t.Fatal(err)
	}
	code, _ := c.do(http.MethodPost, "/stock/receive", url.Values{"part_id": {fmt.Sprint(p.ID)}, "qty": {"2"}, "unit_cost": {"50"},
		"received_on": {"2026-01-10"}, "sale_price": {"90"}})
	card, err := svc.Inventory.Card(ctx, sc, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if it := card.Item; code != http.StatusOK || it.OnHand != domain.QtyOf(2) || it.SalePrice != 9000 || it.MinQty != domain.QtyOf(3) {
		t.Fatalf("%d %+v", code, it)
	}
}

func requestSeries(t *testing.T) int {
	t.Helper()
	families, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() == "gearboxcrm_http_requests_total" {
			return len(f.GetMetric())
		}
	}
	return 0
}

func TestAnonymousLimits(t *testing.T) {
	c, _, _ := start(t)
	c.http = &http.Client{}
	code, _ := c.do(http.MethodPost, "/login", url.Values{"login": {strings.Repeat("x", 1<<20)}, "password": {"x"}})
	if code != http.StatusUnauthorized {
		t.Fatalf("oversized login: %d", code)
	}
	before := requestSeries(t)
	for i := range 20 {
		c.do(fmt.Sprintf("RANDOM%d", i), "/login", nil)
	}
	if n := requestSeries(t) - before; n > 1 {
		t.Fatalf("unknown methods created %d metric series", n)
	}
}
