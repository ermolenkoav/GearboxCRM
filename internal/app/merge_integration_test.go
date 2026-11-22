package app_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

func TestMergeParts(t *testing.T) {
	e := setup(t)
	a, b := e.a.Scope(), e.b.Scope()
	piston := e.part(t, "Piston", domain.KindComponent, domain.UnitPcs)
	dup := e.part(t, "Piston FT", domain.KindComponent, domain.UnitPcs)
	lubeA := e.part(t, "Lube A", domain.KindConsumable, domain.UnitG)
	lubeB := e.part(t, "Lube B", domain.KindConsumable, domain.UnitG)

	// spec: 3 «Piston» по 500 ₽ и 2 «Piston FT» по 600 ₽ у мастера A
	must(t, e.svc.Inventory.Receive(e.ctx, a, domain.Receipt{PartID: piston.ID, Qty: domain.QtyOf(3), UnitCost: 50000, ReceivedOn: date("2026-01-01")}))
	must(t, e.svc.Inventory.UpdateItem(e.ctx, a, piston.ID, 90000, domain.QtyOf(1)))
	must(t, e.svc.Inventory.Receive(e.ctx, a, domain.Receipt{PartID: dup.ID, Qty: domain.QtyOf(2), UnitCost: 60000, ReceivedOn: date("2026-02-01")}))
	must(t, e.svc.Inventory.UpdateItem(e.ctx, a, dup.ID, 99000, 0))
	// мастер B знает только дубликат — его карточка должна переехать с его ценой
	must(t, e.svc.Inventory.Receive(e.ctx, b, domain.Receipt{PartID: dup.ID, Qty: domain.QtyOf(4), UnitCost: 55000, ReceivedOn: date("2026-02-01")}))
	must(t, e.svc.Inventory.UpdateItem(e.ctx, b, dup.ID, 80000, 0))

	// заказ A: дубликат установлен на привод
	o := e.intake(t, e.a, e.model(t), "+79160000010", nil)
	must(t, e.svc.Orders.AddComponent(e.ctx, a, o, app.ComponentInput{PartID: dup.ID}))
	must(t, e.svc.Orders.SetStatus(e.ctx, a, o, app.StatusInput{To: domain.StatusReady}))
	must(t, e.svc.Orders.SetStatus(e.ctx, a, o, app.StatusInput{To: domain.StatusIssued, NotMeasured: true}))

	// spec: шаблон с 2 г «Lube A» и 1 г «Lube B»
	tplID, err := e.svc.Templates.Save(e.ctx, a, domain.ServiceTemplate{Name: "Обслуживание", SalePrice: 200000, Active: true,
		Items: []domain.TemplateItem{{PartID: lubeA.ID, Qty: domain.QtyOf(2)}, {PartID: lubeB.ID, Qty: domain.QtyOf(1)}}})
	must(t, err)

	// права и совместимость
	if err := e.svc.Catalog.MergeParts(e.ctx, e.b, dup.ID, piston.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("master must not merge: %v", err)
	}
	var fe domain.FieldErrors
	if err := e.svc.Catalog.MergeParts(e.ctx, e.a, lubeA.ID, piston.ID); !errors.As(err, &fe) {
		t.Fatalf("consumable → component must be rejected: %v", err)
	}
	if err := e.svc.Catalog.MergeParts(e.ctx, e.a, piston.ID, piston.ID); !errors.As(err, &fe) {
		t.Fatalf("self-merge must be rejected: %v", err)
	}

	must(t, e.svc.Catalog.MergeParts(e.ctx, e.a, dup.ID, piston.ID))
	must(t, e.svc.Catalog.MergeParts(e.ctx, e.a, lubeB.ID, lubeA.ID))

	if _, err := e.svc.Catalog.Part(e.ctx, dup.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("duplicate must be deleted: %v", err)
	}
	cardA, err := e.svc.Inventory.Card(e.ctx, a, piston.ID)
	must(t, err)
	// 3 + 2 − 1 установленный = 4; цена и минимум — цели
	if cardA.Item.OnHand != domain.QtyOf(4) || len(cardA.Lots) != 2 || cardA.Item.SalePrice != 90000 {
		t.Fatalf("A stock after merge: onHand=%d lots=%d price=%d", cardA.Item.OnHand, len(cardA.Lots), cardA.Item.SalePrice)
	}
	cardB, err := e.svc.Inventory.Card(e.ctx, b, piston.ID)
	must(t, err)
	if cardB.Item.OnHand != domain.QtyOf(4) || cardB.Item.SalePrice != 80000 {
		t.Fatalf("B stock after merge: onHand=%d price=%d", cardB.Item.OnHand, cardB.Item.SalePrice)
	}
	ord, err := e.svc.Orders.Get(e.ctx, a, o)
	must(t, err)
	if *ord.Lines[0].PartID != piston.ID || ord.Lines[0].Items[0].PartID != piston.ID {
		t.Fatalf("order line not re-pointed: %+v", ord.Lines[0])
	}
	dc, err := e.svc.Clients.DeviceCard(e.ctx, a, ord.DeviceID)
	must(t, err)
	if len(dc.Active) != 1 || dc.Active[0].PartID != piston.ID {
		t.Fatalf("installation not re-pointed: %+v", dc.Active)
	}
	tpl, err := e.svc.Templates.Get(e.ctx, a, tplID)
	must(t, err)
	if len(tpl.Items) != 1 || tpl.Items[0].PartID != lubeA.ID || tpl.Items[0].Qty != domain.QtyOf(3) {
		t.Fatalf("template items: %+v", tpl.Items)
	}
}

func TestMergeManufacturersAndModels(t *testing.T) {
	e := setup(t)
	gg, err := e.svc.Catalog.Manufacturers(e.ctx, "G&G")
	must(t, err)
	dupM, err := e.svc.Catalog.CreateManufacturer(e.ctx, "G and G")
	must(t, err)

	// у дубликата: модель с тем же названием, что у цели (сольётся), и уникальная (переедет)
	target, err := e.svc.Catalog.CreateModel(e.ctx, gg[0].ID, "TGM R5S ETU")
	must(t, err)
	sameName, err := e.svc.Catalog.CreateModel(e.ctx, dupM.ID, "tgm r5s etu")
	must(t, err)
	unique, err := e.svc.Catalog.CreateModel(e.ctx, dupM.ID, "CM16 Raider")
	must(t, err)
	p := domain.Part{Name: "Piston", Kind: domain.KindComponent, Unit: domain.UnitPcs, ManufacturerID: &gg[0].ID}
	cat := "piston"
	p.CategoryCode = &cat
	targetPart, err := e.svc.Catalog.CreatePart(e.ctx, p)
	must(t, err)
	p.ManufacturerID = &dupM.ID
	dupPart, err := e.svc.Catalog.CreatePart(e.ctx, p)
	must(t, err)

	// привод мастера B на модели-дубликате
	_, err = e.svc.Orders.Create(e.ctx, e.b.Scope(), domain.Intake{
		NewClient: &domain.Client{FirstName: "Олег", Phone: "+79160000011"}, NewDevice: &domain.Device{ModelID: sameName.ID}})
	must(t, err)

	must(t, e.svc.Catalog.MergeManufacturers(e.ctx, e.a, dupM.ID, gg[0].ID))

	if ms, _ := e.svc.Catalog.Manufacturers(e.ctx, "G and G"); len(ms) != 0 {
		t.Fatal("duplicate manufacturer must be deleted")
	}
	if _, err := e.svc.Catalog.Model(e.ctx, sameName.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("same-name model must be merged away")
	}
	moved, err := e.svc.Catalog.Model(e.ctx, unique.ID)
	must(t, err)
	if moved.ManufacturerID != gg[0].ID {
		t.Fatalf("unique model must move: %+v", moved)
	}
	if _, err := e.svc.Catalog.Part(e.ctx, dupPart.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("same-name part must be merged away")
	}
	list, err := e.svc.Clients.List(e.ctx, e.b.Scope(), "", app.Page{})
	must(t, err)
	devs, err := e.svc.Clients.Devices(e.ctx, e.b.Scope(), list.Items[0].ID)
	must(t, err)
	if devs[0].ModelID != target.ID {
		t.Fatalf("B's device must point to the target model: %+v", devs[0])
	}

	// модели напрямую
	other, err := e.svc.Catalog.CreateModel(e.ctx, gg[0].ID, "TGM R5 ETU")
	must(t, err)
	must(t, e.svc.Catalog.MergeModels(e.ctx, e.a, other.ID, target.ID))
	if _, err := e.svc.Catalog.Model(e.ctx, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("merged model must be deleted")
	}
	_ = targetPart
}

func TestMergeManufacturersGuards(t *testing.T) {
	e := setup(t)
	gg, err := e.svc.Catalog.Manufacturers(e.ctx, "G&G")
	must(t, err)
	dupM, err := e.svc.Catalog.CreateManufacturer(e.ctx, "G and G")
	must(t, err)
	movable, err := e.svc.Catalog.CreateModel(e.ctx, dupM.ID, "CM16 Raider")
	must(t, err)

	// review #3: a missing target must not delete the source
	if err := e.svc.Catalog.MergeManufacturers(e.ctx, e.a, dupM.ID, 999999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing target: %v", err)
	}
	if ms, _ := e.svc.Catalog.Manufacturers(e.ctx, "G and G"); len(ms) != 1 {
		t.Fatal("source must survive a failed merge")
	}

	// review #2: same-name parts of different units → conflict naming the part, nothing changes
	grams := domain.Part{Name: "Grease", Kind: domain.KindConsumable, Unit: domain.UnitG, ManufacturerID: &dupM.ID}
	_, err = e.svc.Catalog.CreatePart(e.ctx, grams)
	must(t, err)
	ml := domain.Part{Name: "grease", Kind: domain.KindConsumable, Unit: domain.UnitML, ManufacturerID: &gg[0].ID}
	_, err = e.svc.Catalog.CreatePart(e.ctx, ml)
	must(t, err)

	var conflict *domain.MergeConflictError
	if err := e.svc.Catalog.MergeManufacturers(e.ctx, e.a, dupM.ID, gg[0].ID); !errors.As(err, &conflict) || conflict.PartName != "Grease" {
		t.Fatalf("expected conflict on Grease, got %v", err)
	}
	m, err := e.svc.Catalog.Model(e.ctx, movable.ID)
	must(t, err)
	if m.ManufacturerID != dupM.ID {
		t.Fatal("a conflicting merge must roll back entirely")
	}
}

// review: a receipt racing a merge must not make the merge fail with a generic conflict.
func TestMergePartsConcurrentReceipt(t *testing.T) {
	e := setup(t)
	for i := range 15 {
		main := e.part(t, fmt.Sprintf("Spring M%d", i), domain.KindComponent, domain.UnitPcs)
		dup := e.part(t, fmt.Sprintf("Spring M%d dup", i), domain.KindComponent, domain.UnitPcs)
		must(t, e.svc.Inventory.Receive(e.ctx, e.b.Scope(), domain.Receipt{PartID: dup.ID, Qty: domain.QtyOf(1), UnitCost: 100}))

		var wg sync.WaitGroup
		var mergeErr, recvErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			mergeErr = e.svc.Catalog.MergeParts(e.ctx, e.a, dup.ID, main.ID)
		}()
		go func() {
			defer wg.Done()
			recvErr = e.svc.Inventory.Receive(e.ctx, e.b.Scope(), domain.Receipt{PartID: dup.ID, Qty: domain.QtyOf(2), UnitCost: 100})
		}()
		wg.Wait()
		if mergeErr != nil {
			t.Fatalf("iteration %d: merge failed: %v", i, mergeErr)
		}
		card, err := e.svc.Inventory.Card(e.ctx, e.b.Scope(), main.ID)
		must(t, err)
		want := domain.QtyOf(1)
		if recvErr == nil {
			want = domain.QtyOf(3) // the receipt landed before the merge and moved with it
		}
		if card.Item.OnHand != want {
			t.Fatalf("iteration %d: on hand %d, want %d (receipt err: %v)", i, card.Item.OnHand, want, recvErr)
		}
	}
}
