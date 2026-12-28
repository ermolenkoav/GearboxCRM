package pg

import (
	"context"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// Stock implements app.StockRepo and app.TemplateRepo.
type Stock struct{ *DB }

func (r Stock) ListStock(ctx context.Context, s domain.Scope, f app.StockFilter) ([]domain.StockItem, error) {
	rs, err := r.q(ctx).ListStock(ctx, db.ListStockParams{MasterID: s.MasterID, Q: f.Q, Kind: string(f.Kind),
		Category: f.Category, ManufacturerID: f.ManufacturerID, BelowMin: f.BelowMin})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.StockItem, len(rs))
	for i, x := range rs {
		out[i] = domain.StockItem{PartID: x.PartID, SalePrice: domain.Money(x.SalePrice), MinQty: domain.Qty(x.MinQty),
			OnHand: domain.Qty(x.OnHand), Value: domain.Money(x.Value),
			Part: part(x.PartID, x.ManufacturerID, x.ManufacturerName, x.Name, x.Kind, x.CategoryCode, x.Unit, x.Comment)}
	}
	return out, nil
}

func (r Stock) StockItem(ctx context.Context, s domain.Scope, partID int64) (domain.StockItem, error) {
	x, err := r.q(ctx).StockItem(ctx, db.StockItemParams{MasterID: s.MasterID, PartID: partID})
	if err != nil {
		return domain.StockItem{}, mapErr(err)
	}
	return domain.StockItem{PartID: x.PartID, SalePrice: domain.Money(x.SalePrice), MinQty: domain.Qty(x.MinQty),
		OnHand: domain.Qty(x.OnHand), Value: domain.Money(x.Value),
		Part: part(x.PartID, x.ManufacturerID, x.ManufacturerName, x.Name, x.Kind, x.CategoryCode, x.Unit, x.Comment)}, nil
}

func (r Stock) EnsureStockItem(ctx context.Context, s domain.Scope, partID int64) error {
	return mapErr(r.q(ctx).EnsureStockItem(ctx, db.EnsureStockItemParams{MasterID: s.MasterID, PartID: partID}))
}

func (r Stock) UpdateStockItem(ctx context.Context, s domain.Scope, partID int64, price domain.Money, minQty domain.Qty) error {
	return rows(r.q(ctx).UpdateStockItem(ctx, db.UpdateStockItemParams{MasterID: s.MasterID, PartID: partID,
		SalePrice: int64(price), MinQty: int64(minQty)}))
}

func (r Stock) SetSalePrice(ctx context.Context, s domain.Scope, partID int64, price domain.Money) error {
	return rows(r.q(ctx).SetSalePrice(ctx, db.SetSalePriceParams{MasterID: s.MasterID, PartID: partID, SalePrice: int64(price)}))
}

func lot(id, partID int64, rec domain.Lot) domain.Lot { rec.ID, rec.PartID = id, partID; return rec }

func (r Stock) Lots(ctx context.Context, s domain.Scope, partID int64, onlyLeft bool) ([]domain.Lot, error) {
	rs, err := r.q(ctx).Lots(ctx, db.LotsParams{MasterID: s.MasterID, PartID: partID, OnlyLeft: onlyLeft})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Lot, len(rs))
	for i, x := range rs {
		out[i] = lot(x.ID, x.PartID, domain.Lot{ReceivedOn: x.ReceivedOn, QtyReceived: domain.Qty(x.QtyReceived),
			QtyLeft: domain.Qty(x.QtyLeft), UnitCost: domain.Money(x.UnitCost), Supplier: x.Supplier, Note: x.Note})
	}
	return out, nil
}

func (r Stock) LockLots(ctx context.Context, s domain.Scope, partID int64) ([]domain.Lot, error) {
	rs, err := r.q(ctx).LockLots(ctx, db.LockLotsParams{MasterID: s.MasterID, PartID: partID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Lot, len(rs))
	for i, x := range rs {
		out[i] = lot(x.ID, x.PartID, domain.Lot{ReceivedOn: x.ReceivedOn, QtyReceived: domain.Qty(x.QtyReceived),
			QtyLeft: domain.Qty(x.QtyLeft), UnitCost: domain.Money(x.UnitCost), Supplier: x.Supplier, Note: x.Note})
	}
	return out, nil
}

func (r Stock) CreateLot(ctx context.Context, s domain.Scope, rc domain.Receipt) (int64, error) {
	id, err := r.q(ctx).CreateLot(ctx, db.CreateLotParams{MasterID: s.MasterID, PartID: rc.PartID, ReceivedOn: rc.ReceivedOn,
		QtyReceived: int64(rc.Qty), UnitCost: int64(rc.UnitCost), Supplier: rc.Supplier, Note: rc.Note})
	return id, mapErr(err)
}

func (r Stock) ChangeLotQty(ctx context.Context, s domain.Scope, lotID int64, delta domain.Qty) error {
	return rows(r.q(ctx).ChangeLotQty(ctx, db.ChangeLotQtyParams{MasterID: s.MasterID, ID: lotID, Delta: int64(delta)}))
}

func (r Stock) AddMove(ctx context.Context, s domain.Scope, m domain.Move, orderItemID *int64) error {
	return mapErr(r.q(ctx).AddMove(ctx, db.AddMoveParams{MasterID: s.MasterID, LotID: m.LotID, Kind: string(m.Kind),
		Qty: int64(m.Qty), UnitCost: int64(m.UnitCost), OrderItemID: orderItemID, Reason: m.Reason}))
}

func (r Stock) Moves(ctx context.Context, s domain.Scope, partID int64, limit int) ([]domain.Move, error) {
	rs, err := r.q(ctx).Moves(ctx, db.MovesParams{MasterID: s.MasterID, PartID: partID, Lim: int32(limit)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Move, len(rs))
	for i, x := range rs {
		out[i] = domain.Move{ID: x.ID, LotID: x.LotID, Kind: domain.MoveKind(x.Kind), Qty: domain.Qty(x.Qty),
			UnitCost: domain.Money(x.UnitCost), Reason: x.Reason, At: x.At}
	}
	return out, nil
}

func (r Stock) NetConsumed(ctx context.Context, s domain.Scope, orderItemID int64) ([]domain.Allocation, error) {
	rs, err := r.q(ctx).NetConsumed(ctx, db.NetConsumedParams{MasterID: s.MasterID, OrderItemID: &orderItemID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Allocation, len(rs))
	for i, x := range rs {
		out[i] = domain.Allocation{LotID: x.LotID, Qty: domain.Qty(x.Qty), UnitCost: domain.Money(x.UnitCost)}
	}
	return out, nil
}

// ---- templates ----

func (r Stock) ListTemplates(ctx context.Context, s domain.Scope, activeOnly bool) ([]domain.ServiceTemplate, error) {
	rs, err := r.q(ctx).ListTemplates(ctx, db.ListTemplatesParams{MasterID: s.MasterID, ActiveOnly: activeOnly})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.ServiceTemplate, len(rs))
	ids := make([]int64, len(rs))
	for i, t := range rs {
		out[i] = domain.ServiceTemplate{ID: t.ID, Name: t.Name, SalePrice: domain.Money(t.SalePrice), Active: t.Active}
		ids[i] = t.ID
	}
	return out, r.fillItems(ctx, s, out, ids)
}

func (r Stock) fillItems(ctx context.Context, s domain.Scope, ts []domain.ServiceTemplate, ids []int64) error {
	items, err := r.q(ctx).TemplateItems(ctx, db.TemplateItemsParams{MasterID: s.MasterID, Ids: ids})
	if err != nil {
		return mapErr(err)
	}
	idx := map[int64]int{}
	for i, t := range ts {
		idx[t.ID] = i
	}
	for _, it := range items {
		i := idx[it.TemplateID]
		ts[i].Items = append(ts[i].Items, domain.TemplateItem{PartID: it.PartID, PartName: it.PartName,
			Unit: domain.Unit(it.Unit), Qty: domain.Qty(it.Qty)})
	}
	return nil
}

func (r Stock) TemplateByID(ctx context.Context, s domain.Scope, id int64) (domain.ServiceTemplate, error) {
	t, err := r.q(ctx).TemplateByID(ctx, db.TemplateByIDParams{MasterID: s.MasterID, ID: id})
	if err != nil {
		return domain.ServiceTemplate{}, mapErr(err)
	}
	out := []domain.ServiceTemplate{{ID: t.ID, Name: t.Name, SalePrice: domain.Money(t.SalePrice), Active: t.Active}}
	err = r.fillItems(ctx, s, out, []int64{t.ID})
	return out[0], err
}

// SaveTemplate creates (ID == 0) or replaces a template with its items.
func (r Stock) SaveTemplate(ctx context.Context, s domain.Scope, t domain.ServiceTemplate) (int64, error) {
	err := r.Do(ctx, func(ctx context.Context) error {
		q := r.q(ctx)
		if t.ID == 0 {
			id, err := q.CreateTemplate(ctx, db.CreateTemplateParams{MasterID: s.MasterID, Name: t.Name,
				SalePrice: int64(t.SalePrice), Active: t.Active})
			if err != nil {
				return mapErr(err)
			}
			t.ID = id
		} else {
			if err := rows(q.UpdateTemplate(ctx, db.UpdateTemplateParams{MasterID: s.MasterID, ID: t.ID, Name: t.Name,
				SalePrice: int64(t.SalePrice), Active: t.Active})); err != nil {
				return err
			}
			if err := q.DeleteTemplateItems(ctx, db.DeleteTemplateItemsParams{MasterID: s.MasterID, TemplateID: t.ID}); err != nil {
				return mapErr(err)
			}
		}
		for _, it := range t.Items {
			if err := q.AddTemplateItem(ctx, db.AddTemplateItemParams{MasterID: s.MasterID, TemplateID: t.ID,
				PartID: it.PartID, Qty: int64(it.Qty)}); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
	return t.ID, err
}
