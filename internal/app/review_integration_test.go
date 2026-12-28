package app_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gearboxcrm/internal/adapters/pg"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// stockMatchesOrder: what left the stock is exactly what the order's items hold.
func stockMatchesOrder(t *testing.T, e *env, orderID, partID int64, received domain.Qty) {
	t.Helper()
	o, err := e.svc.Orders.Get(e.ctx, e.a.Scope(), orderID)
	must(t, err)
	var used domain.Qty
	for _, l := range o.Lines {
		for _, it := range l.Items {
			used += it.Qty
		}
	}
	card, err := e.svc.Inventory.Card(e.ctx, e.a.Scope(), partID)
	must(t, err)
	if card.Item.OnHand+used != received {
		t.Fatalf("order %s: on hand %d + in order %d != received %d", o.Status, card.Item.OnHand, used, received)
	}
}

func TestConcurrentOrderChangesKeepStock(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	model := e.model(t)
	received := domain.QtyOf(1000)
	grease := e.part(t, "Grease", domain.KindConsumable, domain.UnitG)
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	for _, p := range []domain.Part{grease, piston} {
		must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: p.ID, Qty: received, UnitCost: 100}))
	}
	parallel := func(fns ...func() error) {
		var wg sync.WaitGroup
		for _, fn := range fns {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := fn(); err != nil && !errors.Is(err, domain.ErrFrozen) {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}

	id := e.intake(t, e.a, model, "+79160000001", nil)
	must(t, e.svc.Orders.AddService(e.ctx, sc, id, app.ServiceInput{Name: "service"}))
	o, err := e.svc.Orders.Get(e.ctx, sc, id)
	must(t, err)
	line := o.Lines[0].ID
	must(t, e.svc.Orders.AddItem(e.ctx, sc, id, line, grease.ID, domain.QtyOf(5)))
	o, err = e.svc.Orders.Get(e.ctx, sc, id)
	must(t, err)
	item := o.Lines[0].Items[0].ID
	setQty := func(n int64) func() error {
		return func() error { return e.svc.Orders.UpdateItemQty(e.ctx, sc, id, line, item, domain.QtyOf(n)) }
	}
	for range 20 {
		parallel(setQty(7), setQty(3))
		stockMatchesOrder(t, e, id, grease.ID, received)
	}

	for i := range 10 {
		id := e.intake(t, e.a, model, fmt.Sprintf("+7916000010%d", i), nil)
		parallel(
			func() error { return e.svc.Orders.AddComponent(e.ctx, sc, id, app.ComponentInput{PartID: piston.ID}) },
			func() error {
				return e.svc.Orders.SetStatus(e.ctx, sc, id, app.StatusInput{To: domain.StatusCancelled})
			})
		stockMatchesOrder(t, e, id, piston.ID, received)
	}
}

func (e *env) issue(id int64, on string) error {
	sc := e.a.Scope()
	if err := e.svc.Orders.SetStatus(e.ctx, sc, id, app.StatusInput{To: domain.StatusReady}); err != nil {
		return err
	}
	return e.svc.Orders.SetStatus(e.ctx, sc, id, app.StatusInput{To: domain.StatusIssued, NotMeasured: true, IssuedOn: date(on)})
}

func TestReopenAfterReplacement(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	first := e.intake(t, e.a, e.model(t), "+79160000001", nil)
	o, err := e.svc.Orders.Get(e.ctx, sc, first)
	must(t, err)
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, first, app.ComponentInput{PartID: piston.ID, ClientSupplied: true}))
	must(t, e.issue(first, "2026-03-02"))
	card, err := e.svc.Clients.DeviceCard(e.ctx, sc, o.DeviceID)
	must(t, err)

	second, err := e.svc.Orders.Create(e.ctx, sc, domain.Intake{ClientID: o.ClientID, DeviceID: o.DeviceID, ReceivedOn: date("2026-03-03")})
	must(t, err)
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, second,
		app.ComponentInput{PartID: piston.ID, ClientSupplied: true, Replaces: []int64{card.Active[0].ID}}))
	reopen := func(id int64) error {
		return e.svc.Orders.SetStatus(e.ctx, sc, id, app.StatusInput{To: domain.StatusReady})
	}
	if err := reopen(first); !errors.Is(err, domain.ErrReplaced) {
		t.Fatalf("replacement is planned in an open order: %v", err)
	}
	must(t, e.issue(second, "2026-03-04"))
	if err := reopen(first); !errors.Is(err, domain.ErrReplaced) {
		t.Fatalf("component is already replaced: %v", err)
	}
	card, err = e.svc.Clients.DeviceCard(e.ctx, sc, o.DeviceID)
	must(t, err)
	if len(card.Active) != 1 || len(card.History) != 1 {
		t.Fatalf("refused reopen must change nothing: active %d, history %d", len(card.Active), len(card.History))
	}
	must(t, reopen(second)) // the last order reopens as before
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, second, app.StatusInput{To: domain.StatusCancelled}))
	must(t, reopen(first)) // a cancelled order replaces nothing
}

func TestReplaceOnlySameCategory(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	gears := ""
	cats, err := e.svc.Catalog.Categories(e.ctx)
	must(t, err)
	for _, c := range cats {
		if c.Code != "piston" {
			gears = c.Code
			break
		}
	}
	other, err := e.svc.Catalog.CreatePart(e.ctx, domain.Part{Name: "Other", Kind: domain.KindComponent, Unit: domain.UnitPcs, CategoryCode: &gears})
	must(t, err)
	id := e.intake(t, e.a, e.model(t), "+79160000001", nil)
	o, err := e.svc.Orders.Get(e.ctx, sc, id)
	must(t, err)
	must(t, e.svc.Clients.AddManualInstallation(e.ctx, sc, o.DeviceID, piston.ID, domain.QtyOf(1), date("2026-01-01")))
	card, err := e.svc.Clients.DeviceCard(e.ctx, sc, o.DeviceID)
	must(t, err)
	var fe domain.FieldErrors
	err = e.svc.Orders.AddComponent(e.ctx, sc, id, app.ComponentInput{PartID: other.ID, ClientSupplied: true, Replaces: []int64{card.Active[0].ID}})
	if !errors.As(err, &fe) || fe["replaces"] == "" {
		t.Fatalf("a part of another category must not replace the piston: %v", err)
	}
}

func TestReceiveWithSalePrice(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	p := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	rc := domain.Receipt{PartID: p.ID, Qty: domain.QtyOf(1), UnitCost: 100}
	must(t, e.svc.Inventory.Receive(e.ctx, sc, rc))
	must(t, e.svc.Inventory.UpdateItem(e.ctx, sc, p.ID, 500, domain.QtyOf(3)))
	check := func(price domain.Money) {
		t.Helper()
		card, err := e.svc.Inventory.Card(e.ctx, sc, p.ID)
		must(t, err)
		if card.Item.SalePrice != price || card.Item.MinQty != domain.QtyOf(3) {
			t.Fatalf("price %d (want %d), min %d", card.Item.SalePrice, price, card.Item.MinQty)
		}
	}
	must(t, e.svc.Inventory.Receive(e.ctx, sc, rc))
	check(500)
	price := domain.Money(700)
	rc.SalePrice = &price
	must(t, e.svc.Inventory.Receive(e.ctx, sc, rc))
	check(700)
}

func TestLoginLimitsPerIP(t *testing.T) {
	e := setup(t)
	login := func(name, ip string) error {
		_, err := e.svc.Auth.Login(e.ctx, name, "password-a-1", "", ip)
		return err
	}
	if err := login(strings.Repeat("x", 65), "9.9.9.9"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatal(err)
	}
	for i := range 30 {
		if err := login(fmt.Sprintf("nobody-%d", i), "9.9.9.9"); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := login("master-a", "9.9.9.9"); !errors.Is(err, domain.ErrThrottled) {
		t.Fatalf("30 failures over different logins must block the IP: %v", err)
	}
	must(t, login("master-a", "8.8.8.8"))
	e.clock.t = e.clock.t.Add(16 * time.Minute)
	must(t, login("master-a", "9.9.9.9"))
}

func TestOrderDates(t *testing.T) {
	e := setup(t)
	sc := e.a.Scope()
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	id := e.intake(t, e.a, e.model(t), "+79160000001", nil)
	o, err := e.svc.Orders.Get(e.ctx, sc, id)
	must(t, err)
	must(t, e.svc.Clients.AddManualInstallation(e.ctx, sc, o.DeviceID, piston.ID, domain.QtyOf(1), date("2026-03-10")))
	card, err := e.svc.Clients.DeviceCard(e.ctx, sc, o.DeviceID)
	must(t, err)
	old := card.Active[0].ID
	replace := app.ComponentInput{PartID: piston.ID, ClientSupplied: true, Replaces: []int64{old}}
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, id, replace))
	second, err := e.svc.Orders.Create(e.ctx, sc, domain.Intake{ClientID: o.ClientID, DeviceID: o.DeviceID, ReceivedOn: date("2026-03-01")})
	must(t, err)
	must(t, e.svc.Orders.AddComponent(e.ctx, sc, second, replace))

	wantField := func(err error, field, key string) {
		t.Helper()
		var fe domain.FieldErrors
		if !errors.As(err, &fe) || fe[field] != key {
			t.Fatalf("want %s=%s, got %v", field, key, err)
		}
	}
	wantField(e.issue(id, "2026-03-05"), "issued_on", "err.issued_before_installed")
	must(t, e.svc.Orders.SetStatus(e.ctx, sc, id, app.StatusInput{To: domain.StatusIssued, NotMeasured: true, IssuedOn: date("2026-03-12")}))
	wantField(e.issue(second, "2026-03-13"), "issued_on", "err.replaced_elsewhere") // both orders planned to replace it

	info := app.OrderInfo{ReceivedOn: date("2026-03-13"), BBMassG: 0.2}
	wantField(e.svc.Orders.UpdateInfo(e.ctx, sc, id, info), "received_on", "err.received_after_issued")
	info.ReceivedOn = date("2026-03-12")
	must(t, e.svc.Orders.UpdateInfo(e.ctx, sc, id, info))
}

func TestPartUnitFrozenWhenUsed(t *testing.T) {
	e := setup(t)
	p := e.part(t, "Grease", domain.KindConsumable, domain.UnitG)
	p.Unit = domain.UnitML
	must(t, e.svc.Catalog.UpdatePart(e.ctx, e.a, p)) // nobody uses it yet
	must(t, e.svc.Inventory.Receive(e.ctx, e.b.Scope(), domain.Receipt{PartID: p.ID, Qty: 1, UnitCost: 1}))
	p.Unit = domain.UnitG
	var fe domain.FieldErrors
	if err := e.svc.Catalog.UpdatePart(e.ctx, e.a, p); !errors.As(err, &fe) || fe["unit"] == "" {
		t.Fatalf("unit of a used part changed: %v", err)
	}
	p.Unit, p.Comment = domain.UnitML, "note"
	must(t, e.svc.Catalog.UpdatePart(e.ctx, e.a, p))
}

func TestLoginWithLongUserAgentAndHugePage(t *testing.T) {
	e := setup(t)
	_, err := e.svc.Auth.Login(e.ctx, "master-a", "password-a-1", "a"+strings.Repeat("я", 150), "")
	must(t, err)
	_, err = e.svc.Orders.List(e.ctx, e.a.Scope(), app.OrderFilter{}, app.Page{Number: 1 << 40, Size: 200})
	must(t, err)
}

func TestWriteOffsMonthInReportTimezone(t *testing.T) {
	e := setup(t)
	d := openDB(t)
	sc := e.a.Scope()
	p := e.part(t, "Gear", domain.KindComponent, domain.UnitPcs)
	must(t, e.svc.Inventory.Receive(e.ctx, sc, domain.Receipt{PartID: p.ID, Qty: domain.QtyOf(5), UnitCost: 100}))
	for _, at := range []string{"2025-12-31T20:59:59Z", "2025-12-31T21:00:00Z", "2026-12-31T20:59:59Z", "2026-12-31T21:00:00Z"} {
		must(t, e.svc.Inventory.WriteOff(e.ctx, sc, p.ID, domain.QtyOf(1), "defect"))
		_, err := d.Pool.Exec(e.ctx, `UPDATE stock_moves SET at = $1 WHERE id = (SELECT max(id) FROM stock_moves)`, at)
		must(t, err)
	}
	months, err := e.svc.Analytics.Months(e.ctx, sc, 2026) // Moscow is UTC+3
	must(t, err)
	if months[0].WriteOffs != 100 || months[11].WriteOffs != 100 {
		t.Fatalf("january %d, december %d; want 100 and 100", months[0].WriteOffs, months[11].WriteOffs)
	}
}

func openDB(t *testing.T) *pg.DB {
	t.Helper()
	d, err := pg.Open(context.Background(), os.Getenv("GB_TEST_DATABASE_URL"), 1)
	must(t, err)
	t.Cleanup(d.Close)
	return d
}
