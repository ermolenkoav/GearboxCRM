package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/bootstrap"
	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/password"
	"gearboxcrm/internal/testdb"
)

type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }

func date(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

type env struct {
	ctx   context.Context
	svc   *bootstrap.Services
	clock *fixedClock
	a, b  domain.User
}

func setup(t *testing.T) *env {
	t.Helper()
	d := testdb.Open(t)
	clock := &fixedClock{t: date("2026-03-01").Add(12 * time.Hour)}
	svc := bootstrap.New(d, bootstrap.Options{Clock: clock, Timezone: "Europe/Moscow",
		Hasher: password.Argon2id{Memory: 1024, Time: 1, Threads: 1}})
	e := &env{ctx: context.Background(), svc: svc, clock: clock}
	var err error
	e.a, err = svc.Auth.CreateUserCLI(e.ctx, domain.NewUser{Login: "master-a", DisplayName: "A", Password: "password-a-1", Role: domain.RoleAdmin})
	must(t, err)
	e.b, err = svc.Auth.CreateUserCLI(e.ctx, domain.NewUser{Login: "master-b", DisplayName: "B", Password: "password-b-1", Role: domain.RoleMaster})
	must(t, err)
	return e
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (e *env) part(t *testing.T, name string, kind domain.PartKind, unit domain.Unit) domain.Part {
	t.Helper()
	p := domain.Part{Name: name, Kind: kind, Unit: unit}
	if kind == domain.KindComponent {
		c := "piston"
		p.CategoryCode = &c
	}
	out, err := e.svc.Catalog.CreatePart(e.ctx, p)
	must(t, err)
	return out
}

func (e *env) model(t *testing.T) domain.DeviceModel {
	t.Helper()
	ms, err := e.svc.Catalog.Manufacturers(e.ctx, "G&G")
	must(t, err)
	m, err := e.svc.Catalog.CreateModel(e.ctx, ms[0].ID, "TGM R5S ETU")
	must(t, err)
	return m
}

func (e *env) intake(t *testing.T, u domain.User, model domain.DeviceModel, phone string, shots *int64) int64 {
	t.Helper()
	id, err := e.svc.Orders.Create(e.ctx, u.Scope(), domain.Intake{
		NewClient: &domain.Client{FirstName: "Иван", LastName: "Петров", Phone: phone},
		NewDevice: &domain.Device{ModelID: model.ID}, ShotsSinceLastVisit: shots})
	must(t, err)
	return id
}

func TestTenancyIsolation(t *testing.T) {
	e := setup(t)
	m := e.model(t)
	orderA := e.intake(t, e.a, m, "+79160000001", nil)
	e.intake(t, e.b, m, "+79160000001", nil) // same phone in another area is fine

	listA, err := e.svc.Clients.List(e.ctx, e.a.Scope(), "", app.Page{})
	must(t, err)
	listB, err := e.svc.Clients.List(e.ctx, e.b.Scope(), "", app.Page{})
	must(t, err)
	if listA.Total != 1 || listB.Total != 1 || listA.Items[0].ID == listB.Items[0].ID {
		t.Fatalf("lists must not intersect: %+v %+v", listA.Items, listB.Items)
	}
	if _, err := e.svc.Orders.Get(e.ctx, e.b.Scope(), orderA); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("B reading A's order: %v", err)
	}
	if err := e.svc.Orders.AddService(e.ctx, e.b.Scope(), orderA, app.ServiceInput{Name: "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("B writing A's order: %v", err)
	}
	// schema level: B's device cannot reference A's client
	_, err = e.svc.Clients.CreateDevice(e.ctx, e.b.Scope(), domain.Device{ClientID: listA.Items[0].ID, ModelID: m.ID})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cross-master device: %v", err)
	}
}

func TestOrderFlowFIFOAndResource(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	m := e.model(t)
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	grease := e.part(t, "Super Lube", domain.KindConsumable, domain.UnitG)

	must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: piston.ID, Qty: domain.QtyOf(3), UnitCost: 50000, ReceivedOn: date("2026-01-01")}))
	must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: piston.ID, Qty: domain.QtyOf(10), UnitCost: 60000, ReceivedOn: date("2026-02-01")}))
	must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: grease.ID, Qty: domain.QtyOf(100), UnitCost: 800, ReceivedOn: date("2026-01-01")}))
	must(t, e.svc.Inventory.UpdateItem(e.ctx, sc, piston.ID, 90000, domain.QtyOf(2)))

	tplID, err := e.svc.Templates.Save(e.ctx, sc, domain.ServiceTemplate{Name: "Обслуживание", SalePrice: 200000, Active: true,
		Items: []domain.TemplateItem{{PartID: grease.ID, Qty: domain.QtyOf(2)}}})
	must(t, err)

	// visit 1 (2026-03-01): service + 1 piston
	o1 := e.intake(t, e.a, m, "+79160000002", ptr(5000))
	must(t, e.svc.Orders.AddService(e.ctx, sc, o1, app.ServiceInput{TemplateID: tplID}))
	ord, _ := e.svc.Orders.Get(e.ctx, sc, o1)
	svcLine := ord.Lines[0]
	must(t, e.svc.Orders.UpdateItemQty(e.ctx, sc, o1, svcLine.ID, svcLine.Items[0].ID, domain.QtyOf(3))) // template + edit
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, o1, app.ComponentInput{PartID: piston.ID, Qty: domain.QtyOf(5)}))

	ord, _ = e.svc.Orders.Get(e.ctx, sc, o1)
	if c := ord.Lines[1].Cost(); c != 270000 { // spec: 3×500 + 2×600
		t.Fatalf("FIFO cost = %d", c)
	}
	if c := ord.Lines[0].Cost(); c != 2400 { // 3 g × 8 ₽
		t.Fatalf("service cost = %d", c)
	}
	must(t, e.svc.Orders.UpdateLine(e.ctx, sc, o1, ord.Lines[1].ID, ord.Lines[1].Name, domain.QtyOf(1), 90000))
	ord, _ = e.svc.Orders.Get(e.ctx, sc, o1)
	if c := ord.Lines[1].Cost(); c != 50000 {
		t.Fatalf("after qty 5→1 cost = %d", c)
	}
	card, _ := e.svc.Inventory.Card(e.ctx, sc, piston.ID)
	if card.Item.OnHand != domain.QtyOf(12) {
		t.Fatalf("on hand = %d", card.Item.OnHand)
	}

	// issuing requires speed after
	err = e.svc.Orders.SetStatus(e.ctx, sc, o1, app.StatusInput{To: domain.StatusReady})
	must(t, err)
	var fe domain.FieldErrors
	if err := e.svc.Orders.SetStatus(e.ctx, sc, o1, app.StatusInput{To: domain.StatusIssued}); !errors.As(err, &fe) {
		t.Fatalf("expected speed_after error, got %v", err)
	}
	sp := domain.Speed(120)
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o1, app.StatusInput{To: domain.StatusIssued, SpeedAfter: &sp}))
	if err := e.svc.Orders.AddService(e.ctx, sc, o1, app.ServiceInput{Name: "x"}); !errors.Is(err, domain.ErrFrozen) {
		t.Fatalf("issued order must be frozen: %v", err)
	}

	ord, _ = e.svc.Orders.Get(e.ctx, sc, o1)
	if tt := ord.Totals(); tt.Revenue != 290000 || tt.Cost != 52400 {
		t.Fatalf("totals %+v", tt)
	}

	// visit 2 (2026-06-01, 8000 shots), visit 3 (2026-09-01, 6000 shots) replaces the piston
	devID := ord.DeviceID
	clientID := ord.ClientID
	e.clock.t = date("2026-06-01").Add(10 * time.Hour)
	o2, err := e.svc.Orders.Create(e.ctx, sc, domain.Intake{ClientID: clientID, DeviceID: devID, ShotsSinceLastVisit: ptr(8000)})
	must(t, err)
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o2, app.StatusInput{To: domain.StatusReady}))
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o2, app.StatusInput{To: domain.StatusIssued, NotMeasured: true}))

	e.clock.t = date("2026-09-01").Add(10 * time.Hour)
	o3, err := e.svc.Orders.Create(e.ctx, sc, domain.Intake{ClientID: clientID, DeviceID: devID, ShotsSinceLastVisit: ptr(6000)})
	must(t, err)
	cands, err := e.svc.Orders.ReplaceCandidates(e.ctx, sc, o3, piston.ID)
	must(t, err)
	if len(cands) != 1 {
		t.Fatalf("replace candidates: %+v", cands)
	}
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, o3, app.ComponentInput{PartID: piston.ID, Replaces: []int64{cands[0].ID}}))
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o3, app.StatusInput{To: domain.StatusReady}))
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o3, app.StatusInput{To: domain.StatusIssued, NotMeasured: true}))

	dc, err := e.svc.Clients.DeviceCard(e.ctx, sc, devID)
	must(t, err)
	if len(dc.Active) != 1 || len(dc.History) != 1 || dc.History[0].Changes != 1 {
		t.Fatalf("device card %+v", dc)
	}
	closed := dc.History[0].Items[0]
	if closed.Resource.Days != 184 || closed.Resource.Shots != 14000 { // spec scenario
		t.Fatalf("resource %+v", closed.Resource)
	}

	// reopen o3 → installation removed, the old one active again
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o3, app.StatusInput{To: domain.StatusReady}))
	dc, _ = e.svc.Clients.DeviceCard(e.ctx, sc, devID)
	if len(dc.Active) != 1 || dc.Active[0].ID != cands[0].ID {
		t.Fatalf("after reopen active = %+v", dc.Active)
	}

	// cancel returns stock
	before, _ := e.svc.Inventory.Card(e.ctx, sc, piston.ID)
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, o3, app.StatusInput{To: domain.StatusCancelled}))
	after, _ := e.svc.Inventory.Card(e.ctx, sc, piston.ID)
	if after.Item.OnHand != before.Item.OnHand+domain.QtyOf(1) {
		t.Fatalf("cancel must return stock: %d → %d", before.Item.OnHand, after.Item.OnHand)
	}

	// analytics: o1 revenue in March 2026
	rep, err := e.svc.Analytics.Finance(e.ctx, sc, 2026)
	must(t, err)
	if rep.Months[2].Revenue != 290000 || rep.Total.Orders != 2 {
		t.Fatalf("finance %+v", rep.Total)
	}
	// order search: by number, by client, by phone, by model; unrelated text finds nothing
	for q, want := range map[string]int{"2026-0001": 1, "петров": 3, "+79160000002": 3, "R5S": 3, "Сидоров": 0} {
		res, err := e.svc.Orders.List(e.ctx, sc, app.OrderFilter{Q: q}, app.Page{})
		must(t, err)
		if res.Total != want || len(res.Items) != want {
			t.Fatalf("search %q: total %d items %d, want %d", q, res.Total, len(res.Items), want)
		}
	}
	// client summary: o3 is cancelled → 2 visits (03-01, 06-01), interval 92 days, 1 device
	cr, err := e.svc.Analytics.Clients(e.ctx, sc, 2026)
	must(t, err)
	if sm := cr.Summary; sm.Clients != 1 || sm.Visits != 2 || sm.AvgIntervalDays != 92 || sm.AvgDevices != 1 {
		t.Fatalf("client summary %+v", sm)
	}
	// model's yearly shots as of 2026-09-01: 8000 shots observed over 184 days → ≈15 870/year
	ms, err := e.svc.Analytics.Models(e.ctx, sc, 2026)
	must(t, err)
	if len(ms) != 1 || ms[0].AnnualShots != 15870 || ms[0].AnnualSamples != 1 {
		t.Fatalf("model stats %+v", ms)
	}
	// device card visits carry speeds, shots and works
	dc2, err := e.svc.Clients.DeviceCard(e.ctx, sc, devID)
	must(t, err)
	var first app.OrderRow
	for _, o := range dc2.Orders {
		if o.ID == o1 {
			first = o
		}
	}
	if first.SpeedAfter == nil || *first.SpeedAfter != 120 || first.Shots == nil || *first.Shots != 5000 || first.Works == "" {
		t.Fatalf("visit row %+v", first)
	}
	fc, err := e.svc.Analytics.Forecast(e.ctx, sc, 6)
	must(t, err)
	if len(fc) != 2 {
		t.Fatalf("forecast rows %d", len(fc))
	}
}

func TestClientSuppliedPart(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	spring := e.part(t, "M120 spring", domain.KindComponent, domain.UnitPcs)
	o := e.intake(t, e.a, e.model(t), "+79160000003", nil)
	price := domain.Money(30000)
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, o, app.ComponentInput{PartID: spring.ID, ClientSupplied: true, Price: &price}))
	ord, _ := e.svc.Orders.Get(e.ctx, sc, o)
	if ord.Lines[0].Cost() != 0 || ord.Totals().Revenue != 30000 {
		t.Fatalf("%+v", ord.Totals())
	}
}

func TestInsufficientAndConcurrentWriteOff(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	gear := e.part(t, "Gear set", domain.KindComponent, domain.UnitPcs)
	must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: gear.ID, Qty: domain.QtyOf(1), UnitCost: 100000}))
	o := e.intake(t, e.a, e.model(t), "+79160000004", nil)

	var ins *domain.InsufficientStockError
	if err := e.svc.Orders.AddComponent(e.ctx, sc, o, app.ComponentInput{PartID: gear.ID, Qty: domain.QtyOf(2)}); !errors.As(err, &ins) || ins.Available != domain.QtyOf(1) {
		t.Fatalf("expected insufficient stock, got %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = e.svc.Orders.AddComponent(e.ctx, sc, o, app.ComponentInput{PartID: gear.ID})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.As(err, &ins) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	card, _ := e.svc.Inventory.Card(e.ctx, sc, gear.ID)
	if ok != 1 || card.Item.OnHand != 0 {
		t.Fatalf("ok=%d onHand=%d", ok, card.Item.OnHand)
	}
}

func TestAuthSessions(t *testing.T) {
	e := setup(t)
	r1, err := e.svc.Auth.Login(e.ctx, "MASTER-A", "password-a-1", "laptop", "1.1.1.1")
	must(t, err)
	r2, err := e.svc.Auth.Login(e.ctx, "master-a", "password-a-1", "phone", "1.1.1.2")
	must(t, err)
	_, s1, err := e.svc.Auth.Authenticate(e.ctx, r1.Token)
	must(t, err)
	_, s2, err := e.svc.Auth.Authenticate(e.ctx, r2.Token)
	must(t, err)
	must(t, e.svc.Auth.RevokeSession(e.ctx, e.a, s2.ID))
	if _, _, err := e.svc.Auth.Authenticate(e.ctx, r2.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("revoked session must not authenticate")
	}
	if _, _, err := e.svc.Auth.Authenticate(e.ctx, r1.Token); err != nil {
		t.Fatal(err)
	}
	// blocking terminates sessions
	rb, err := e.svc.Auth.Login(e.ctx, "master-b", "password-b-1", "", "")
	must(t, err)
	must(t, e.svc.Auth.SetActive(e.ctx, e.a, e.b.ID, false))
	if _, _, err := e.svc.Auth.Authenticate(e.ctx, rb.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("blocked user's session must be gone")
	}
	if _, err := e.svc.Auth.Login(e.ctx, "master-b", "password-b-1", "", ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal("blocked user must not log in")
	}
	// master cannot list users
	if _, err := e.svc.Auth.ListUsers(e.ctx, e.b); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("master must not list users")
	}
	// throttling
	for range 5 {
		_, _ = e.svc.Auth.Login(e.ctx, "master-a", "wrong", "", "9.9.9.9")
	}
	if _, err := e.svc.Auth.Login(e.ctx, "master-a", "password-a-1", "", "9.9.9.9"); !errors.Is(err, domain.ErrThrottled) {
		t.Fatalf("expected throttle, got %v", err)
	}
	_ = s1
}

func ptr(n int64) *int64 { return &n }
