package pg

import (
	"context"
	"time"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// Orders implements app.OrderRepo.
type Orders struct{ *DB }

func (r Orders) NextOrderSeq(ctx context.Context, s domain.Scope, year int) (int, error) {
	n, err := r.q(ctx).NextOrderSeq(ctx, db.NextOrderSeqParams{MasterID: s.MasterID, Year: int32(year)})
	return int(n), mapErr(err)
}

func (r Orders) CreateOrder(ctx context.Context, s domain.Scope, o domain.Order) (int64, error) {
	id, err := r.q(ctx).CreateOrder(ctx, db.CreateOrderParams{MasterID: s.MasterID, Year: int32(o.Year), Seq: int32(o.Seq),
		ClientID: o.ClientID, DeviceID: o.DeviceID, Status: string(o.Status), ReceivedOn: o.ReceivedOn, Complaint: o.Complaint,
		SpeedBeforeMps: floatPtr(o.SpeedBefore), BbMassG: o.BBMassG, ShotsSinceLastVisit: o.ShotsSinceLastVisit})
	return id, mapErr(err)
}

func (r Orders) LockOrder(ctx context.Context, s domain.Scope, id int64) error {
	_, err := r.q(ctx).LockOrder(ctx, db.LockOrderParams{MasterID: s.MasterID, ID: id})
	return mapErr(err)
}

// OrderByID loads the order with client, device, lines and items.
func (r Orders) OrderByID(ctx context.Context, s domain.Scope, id int64) (domain.Order, error) {
	q := r.q(ctx)
	x, err := q.OrderByID(ctx, db.OrderByIDParams{MasterID: s.MasterID, ID: id})
	if err != nil {
		return domain.Order{}, mapErr(err)
	}
	o := domain.Order{ID: x.ID, Year: int(x.Year), Seq: int(x.Seq), ClientID: x.ClientID, DeviceID: x.DeviceID,
		Status: domain.OrderStatus(x.Status), ReceivedOn: x.ReceivedOn, IssuedOn: x.IssuedOn, Complaint: x.Complaint,
		Notes: x.Notes, SpeedBefore: speedPtr(x.SpeedBeforeMps), SpeedAfter: speedPtr(x.SpeedAfterMps), BBMassG: x.BbMassG,
		ShotsSinceLastVisit: x.ShotsSinceLastVisit, CreatedAt: x.CreatedAt}
	cl := Clients(r)
	if o.Client, err = cl.ClientByID(ctx, s, o.ClientID); err != nil {
		return o, err
	}
	if o.Device, err = cl.DeviceByID(ctx, s, o.DeviceID); err != nil {
		return o, err
	}
	lines, err := q.OrderLines(ctx, db.OrderLinesParams{MasterID: s.MasterID, OrderID: id})
	if err != nil {
		return o, mapErr(err)
	}
	items, err := q.OrderLineItems(ctx, db.OrderLineItemsParams{MasterID: s.MasterID, OrderID: id})
	if err != nil {
		return o, mapErr(err)
	}
	idx := map[int64]int{}
	for i, l := range lines {
		idx[l.ID] = i
		o.Lines = append(o.Lines, domain.Line{ID: l.ID, Kind: domain.LineKind(l.Kind), TemplateID: l.TemplateID, PartID: l.PartID,
			ClientSupplied: l.ClientSupplied, Name: l.Name, Qty: domain.Qty(l.Qty), SalePrice: domain.Money(l.SalePrice),
			Replaces: l.Replaces})
	}
	for _, it := range items {
		i := idx[it.LineID]
		o.Lines[i].Items = append(o.Lines[i].Items, domain.LineItem{ID: it.ID, PartID: it.PartID, PartName: it.PartName,
			Unit: domain.Unit(it.Unit), Qty: domain.Qty(it.Qty), Cost: domain.Money(it.Cost)})
	}
	return o, nil
}

func (r Orders) ListOrders(ctx context.Context, s domain.Scope, f app.OrderFilter, p app.Page) ([]app.OrderRow, int, error) {
	statuses := make([]string, len(f.Statuses))
	for i, st := range f.Statuses {
		statuses[i] = string(st)
	}
	rs, err := r.q(ctx).ListOrders(ctx, db.ListOrdersParams{MasterID: s.MasterID, Statuses: statuses, ClientID: f.ClientID,
		DeviceID: f.DeviceID, DateFrom: f.From, DateTo: f.To, Q: f.Q, Lim: int32(p.Size), Off: int32(p.Offset())})
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]app.OrderRow, len(rs))
	total := 0
	for i, x := range rs {
		out[i] = app.OrderRow{ID: x.ID, Number: domain.FormatOrderNumber(int(x.Year), int(x.Seq)), Status: domain.OrderStatus(x.Status),
			ReceivedOn: x.ReceivedOn, IssuedOn: x.IssuedOn, ClientID: x.ClientID, ClientName: x.ClientName, DeviceID: x.DeviceID,
			DeviceTitle: x.DeviceTitle, Complaint: x.Complaint, SpeedBefore: speedPtr(x.SpeedBeforeMps), SpeedAfter: speedPtr(x.SpeedAfterMps),
			BBMassG: x.BbMassG, Shots: x.ShotsSinceLastVisit, Works: x.Works,
			Totals: domain.Totals{Revenue: domain.Money(x.Revenue), Cost: domain.Money(x.Cost)}}
		total = int(x.Total)
	}
	return out, total, nil
}

func (r Orders) UpdateOrderInfo(ctx context.Context, s domain.Scope, o domain.Order) error {
	return rows(r.q(ctx).UpdateOrderInfo(ctx, db.UpdateOrderInfoParams{MasterID: s.MasterID, ID: o.ID, Complaint: o.Complaint,
		Notes: o.Notes, SpeedBeforeMps: floatPtr(o.SpeedBefore), SpeedAfterMps: floatPtr(o.SpeedAfter), BbMassG: o.BBMassG,
		ShotsSinceLastVisit: o.ShotsSinceLastVisit, ReceivedOn: o.ReceivedOn}))
}

// SetOrderStatus moves the order (optimistically checking the current status) and logs it.
// from == "" logs creation.
func (r Orders) SetOrderStatus(ctx context.Context, s domain.Scope, id int64, from, to domain.OrderStatus, issuedOn *time.Time) error {
	q := r.q(ctx)
	var fromPtr *string
	if from != "" {
		if err := rows(q.SetOrderStatus(ctx, db.SetOrderStatusParams{MasterID: s.MasterID, ID: id, FromStatus: string(from),
			ToStatus: string(to), IssuedOn: issuedOn})); err != nil {
			return err
		}
		f := string(from)
		fromPtr = &f
	}
	return mapErr(q.LogStatus(ctx, db.LogStatusParams{MasterID: s.MasterID, OrderID: id, FromStatus: fromPtr, ToStatus: string(to)}))
}

func (r Orders) AddLine(ctx context.Context, s domain.Scope, orderID int64, l domain.Line) (int64, error) {
	id, err := r.q(ctx).AddLine(ctx, db.AddLineParams{MasterID: s.MasterID, OrderID: orderID, Kind: string(l.Kind),
		TemplateID: l.TemplateID, PartID: l.PartID, ClientSupplied: l.ClientSupplied, Name: l.Name, Qty: int64(l.Qty),
		SalePrice: int64(l.SalePrice)})
	return id, mapErr(err)
}

func (r Orders) UpdateLine(ctx context.Context, s domain.Scope, lineID int64, name string, qty domain.Qty, price domain.Money) error {
	return rows(r.q(ctx).UpdateLine(ctx, db.UpdateLineParams{MasterID: s.MasterID, ID: lineID, Name: name, Qty: int64(qty), SalePrice: int64(price)}))
}

func (r Orders) DeleteLine(ctx context.Context, s domain.Scope, lineID int64) error {
	return rows(r.q(ctx).DeleteLine(ctx, db.DeleteLineParams{MasterID: s.MasterID, ID: lineID}))
}

func (r Orders) AddLineItem(ctx context.Context, s domain.Scope, lineID int64, it domain.LineItem) (int64, error) {
	id, err := r.q(ctx).AddLineItem(ctx, db.AddLineItemParams{MasterID: s.MasterID, LineID: lineID, PartID: it.PartID,
		Qty: int64(it.Qty), Cost: int64(it.Cost)})
	return id, mapErr(err)
}

func (r Orders) UpdateLineItem(ctx context.Context, s domain.Scope, itemID int64, qty domain.Qty, cost domain.Money) error {
	return rows(r.q(ctx).UpdateLineItem(ctx, db.UpdateLineItemParams{MasterID: s.MasterID, ID: itemID, Qty: int64(qty), Cost: int64(cost)}))
}

func (r Orders) DeleteLineItem(ctx context.Context, s domain.Scope, itemID int64) error {
	return rows(r.q(ctx).DeleteLineItem(ctx, db.DeleteLineItemParams{MasterID: s.MasterID, ID: itemID}))
}

func (r Orders) SetReplaces(ctx context.Context, s domain.Scope, lineID int64, ids []int64) error {
	q := r.q(ctx)
	if err := q.DeleteReplaces(ctx, db.DeleteReplacesParams{MasterID: s.MasterID, LineID: lineID}); err != nil {
		return mapErr(err)
	}
	for _, id := range ids {
		if err := q.AddReplace(ctx, db.AddReplaceParams{MasterID: s.MasterID, LineID: lineID, InstallationID: id}); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func (r Orders) CloseInstallations(ctx context.Context, s domain.Scope, orderID int64, ids []int64, on time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return mapErr(r.q(ctx).CloseInstallations(ctx, db.CloseInstallationsParams{MasterID: s.MasterID, Ids: ids, RemovedOn: on, OrderID: orderID}))
}

func (r Orders) ReopenInstallations(ctx context.Context, s domain.Scope, orderID int64) error {
	return mapErr(r.q(ctx).ReopenInstallations(ctx, db.ReopenInstallationsParams{MasterID: s.MasterID, RemovedOrderID: &orderID}))
}

func (r Orders) InstallationsReplaced(ctx context.Context, s domain.Scope, orderID int64) (bool, error) {
	ok, err := r.q(ctx).InstallationsReplaced(ctx, db.InstallationsReplacedParams{MasterID: s.MasterID, OrderID: orderID})
	return ok, mapErr(err)
}

func (r Orders) DeleteOrderInstallations(ctx context.Context, s domain.Scope, orderID int64) error {
	return mapErr(r.q(ctx).DeleteOrderInstallations(ctx, db.DeleteOrderInstallationsParams{MasterID: s.MasterID, OrderID: orderID}))
}

func (r Orders) StatusLog(ctx context.Context, s domain.Scope, orderID int64) ([]app.StatusChange, error) {
	rs, err := r.q(ctx).StatusLog(ctx, db.StatusLogParams{MasterID: s.MasterID, OrderID: orderID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]app.StatusChange, len(rs))
	for i, x := range rs {
		out[i] = app.StatusChange{To: domain.OrderStatus(x.ToStatus), At: x.At}
		if x.FromStatus != nil {
			f := domain.OrderStatus(*x.FromStatus)
			out[i].From = &f
		}
	}
	return out, nil
}
