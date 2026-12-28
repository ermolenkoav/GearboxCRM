package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gearboxcrm/internal/domain"
)

// OrderService: intake, works (services and components), statuses, issue.
type OrderService struct {
	orders    OrderRepo
	clients   *ClientService
	devices   DeviceRepo
	inventory *InventoryService
	templates TemplateRepo
	stock     StockRepo
	catalog   CatalogRepo
	tx        TxManager
	clock     Clock
}

func NewOrderService(o OrderRepo, c *ClientService, d DeviceRepo, inv *InventoryService, t TemplateRepo,
	st StockRepo, cat CatalogRepo, tx TxManager, clock Clock) *OrderService {
	return &OrderService{orders: o, clients: c, devices: d, inventory: inv, templates: t, stock: st, catalog: cat, tx: tx, clock: clock}
}

func (s *OrderService) Get(ctx context.Context, sc domain.Scope, id int64) (domain.Order, error) {
	return s.orders.OrderByID(ctx, sc, id)
}

func (s *OrderService) List(ctx context.Context, sc domain.Scope, f OrderFilter, p Page) (Paged[OrderRow], error) {
	p = p.Norm()
	f.Q = strings.TrimSpace(f.Q)
	items, total, err := s.orders.ListOrders(ctx, sc, f, p)
	return Paged[OrderRow]{Items: items, Total: total, Page: p}, err
}

// Board returns open orders grouped by status.
func (s *OrderService) Board(ctx context.Context, sc domain.Scope) (map[domain.OrderStatus][]OrderRow, error) {
	rows, _, err := s.orders.ListOrders(ctx, sc, OrderFilter{Statuses: domain.OpenStatuses}, Page{Number: 1, Size: 500})
	if err != nil {
		return nil, err
	}
	board := map[domain.OrderStatus][]OrderRow{}
	for _, r := range rows {
		board[r.Status] = append(board[r.Status], r)
	}
	return board, nil
}

func (s *OrderService) StatusLog(ctx context.Context, sc domain.Scope, id int64) ([]StatusChange, error) {
	return s.orders.StatusLog(ctx, sc, id)
}

// Create accepts a device: client and device may be created on the same form.
func (s *OrderService) Create(ctx context.Context, sc domain.Scope, in domain.Intake) (int64, error) {
	in.Normalize()
	if in.ReceivedOn.IsZero() {
		in.ReceivedOn = Today(s.clock)
	}
	if in.NewClient != nil {
		in.NewClient.Normalize()
	}
	if err := in.Validate(); err != nil {
		return 0, err
	}
	var id int64
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		clientID := in.ClientID
		if in.NewClient != nil {
			c, err := s.clients.Create(ctx, sc, *in.NewClient)
			if err != nil {
				var dup *DuplicateClientError
				if errors.As(err, &dup) {
					return domain.FieldErrors{"client_phone": "err.client_exists"}
				}
				return prefixFields(err, "client_")
			}
			clientID = c.ID
		}
		deviceID := in.DeviceID
		if in.NewDevice != nil {
			nd := *in.NewDevice
			nd.ClientID = clientID
			d, err := s.clients.CreateDevice(ctx, sc, nd)
			if err != nil {
				return prefixFields(err, "device_")
			}
			deviceID = d.ID
		} else {
			d, err := s.devices.DeviceByID(ctx, sc, deviceID)
			if err != nil {
				return err
			}
			if d.ClientID != clientID {
				return domain.FieldErrors{"device_id": "err.device_client"}
			}
		}
		year := in.ReceivedOn.Year()
		seq, err := s.orders.NextOrderSeq(ctx, sc, year)
		if err != nil {
			return err
		}
		o := domain.Order{Year: year, Seq: seq, ClientID: clientID, DeviceID: deviceID, Status: domain.StatusAccepted,
			ReceivedOn: in.ReceivedOn, Complaint: in.Complaint, SpeedBefore: in.SpeedBefore, BBMassG: in.BBMassG,
			ShotsSinceLastVisit: in.ShotsSinceLastVisit}
		if id, err = s.orders.CreateOrder(ctx, sc, o); err != nil {
			return err
		}
		return s.orders.SetOrderStatus(ctx, sc, id, "", domain.StatusAccepted, nil)
	})
	return id, err
}

func prefixFields(err error, prefix string) error {
	var fe domain.FieldErrors
	if errors.As(err, &fe) {
		out := domain.FieldErrors{}
		for k, v := range fe {
			out[prefix+k] = v
		}
		return out
	}
	return err
}

// OrderInfo is the editable header of an order.
type OrderInfo struct {
	Complaint, Notes    string
	ReceivedOn          time.Time
	SpeedBefore         *domain.Speed
	SpeedAfter          *domain.Speed
	BBMassG             float64
	ShotsSinceLastVisit *int64
}

func (s *OrderService) UpdateInfo(ctx context.Context, sc domain.Scope, id int64, info OrderInfo) error {
	fe := domain.FieldErrors{}
	if !domain.ValidBBMass(info.BBMassG) {
		fe.Add("bb_mass_g", "err.bb_mass")
	}
	for f, sp := range map[string]*domain.Speed{"speed_before": info.SpeedBefore, "speed_after": info.SpeedAfter} {
		if sp != nil && !sp.Valid() {
			fe.Add(f, "err.speed")
		}
	}
	if info.ShotsSinceLastVisit != nil && *info.ShotsSinceLastVisit < 0 {
		fe.Add("shots", "err.positive")
	}
	if info.ReceivedOn.IsZero() {
		fe.Add("received_on", "err.required")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.locked(ctx, sc, id)
		if err != nil {
			return err
		}
		if o.IssuedOn != nil && info.ReceivedOn.After(*o.IssuedOn) {
			return domain.FieldErrors{"received_on": "err.received_after_issued"}
		}
		o.Complaint, o.Notes = strings.TrimSpace(info.Complaint), strings.TrimSpace(info.Notes)
		o.SpeedBefore, o.SpeedAfter, o.BBMassG, o.ShotsSinceLastVisit = info.SpeedBefore, info.SpeedAfter, info.BBMassG, info.ShotsSinceLastVisit
		o.ReceivedOn = info.ReceivedOn
		return s.orders.UpdateOrderInfo(ctx, sc, o)
	})
}

// locked loads an order for a change (inside a transaction): the row lock is taken before
// reading, so concurrent changes of one order run one after another on fresh data.
func (s *OrderService) locked(ctx context.Context, sc domain.Scope, id int64) (domain.Order, error) {
	if err := s.orders.LockOrder(ctx, sc, id); err != nil {
		return domain.Order{}, err
	}
	return s.orders.OrderByID(ctx, sc, id)
}

// editable loads and locks an order and checks that its lines may change.
func (s *OrderService) editable(ctx context.Context, sc domain.Scope, id int64) (domain.Order, error) {
	o, err := s.locked(ctx, sc, id)
	if err != nil {
		return o, err
	}
	if !o.Status.Editable() {
		return o, domain.ErrFrozen
	}
	return o, nil
}

// ServiceInput adds a service: from a template (TemplateID) or custom (Name, Price).
type ServiceInput struct {
	TemplateID int64
	Name       string
	Price      *domain.Money
	Qty        domain.Qty
}

// AddService copies the template's name, price and consumables into the order and
// writes the consumables off by FIFO.
func (s *OrderService) AddService(ctx context.Context, sc domain.Scope, orderID int64, in ServiceInput) error {
	if in.Qty <= 0 {
		in.Qty = domain.QtyOf(1)
	}
	line := domain.Line{Kind: domain.LineService, Qty: in.Qty, Name: strings.TrimSpace(in.Name)}
	var items []domain.TemplateItem
	if in.TemplateID != 0 {
		t, err := s.templates.TemplateByID(ctx, sc, in.TemplateID)
		if err != nil {
			return err
		}
		line.TemplateID, line.SalePrice, items = &t.ID, t.SalePrice, t.Items
		if line.Name == "" {
			line.Name = t.Name
		}
	}
	if in.Price != nil {
		line.SalePrice = *in.Price
	}
	fe := domain.FieldErrors{}
	if line.Name == "" {
		fe.Add("name", "err.required")
	}
	if line.SalePrice < 0 {
		fe.Add("price", "err.positive")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := s.editable(ctx, sc, orderID); err != nil {
			return err
		}
		lineID, err := s.orders.AddLine(ctx, sc, orderID, line)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := s.addItem(ctx, sc, lineID, it.PartID, it.Qty.MulQty(in.Qty)); err != nil {
				return err
			}
		}
		return nil
	})
}

// addItem writes off a part for a line and records the item with its FIFO cost.
func (s *OrderService) addItem(ctx context.Context, sc domain.Scope, lineID, partID int64, qty domain.Qty) error {
	allocs, err := s.inventory.consume(ctx, sc, partID, qty)
	if err != nil {
		return err
	}
	itemID, err := s.orders.AddLineItem(ctx, sc, lineID, domain.LineItem{PartID: partID, Qty: qty, Cost: domain.TotalCost(allocs)})
	if err != nil {
		return err
	}
	return s.inventory.book(ctx, sc, allocs, domain.MoveConsume, "", &itemID)
}

// ComponentInput adds a component line.
type ComponentInput struct {
	PartID         int64
	Qty            domain.Qty
	Price          *domain.Money // default — stock sale price
	ClientSupplied bool          // brought by the client: no stock write-off, cost 0
	Replaces       []int64       // installations closed on issue
}

func (s *OrderService) AddComponent(ctx context.Context, sc domain.Scope, orderID int64, in ComponentInput) error {
	if in.Qty <= 0 {
		in.Qty = domain.QtyOf(1)
	}
	p, err := s.catalog.PartByID(ctx, in.PartID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.FieldErrors{"part_id": "err.required"}
	} else if err != nil {
		return err
	}
	if p.Kind != domain.KindComponent {
		return domain.FieldErrors{"part_id": "err.not_component"}
	}
	price := domain.Money(0)
	if in.Price != nil {
		price = *in.Price
	} else if it, err := s.stock.StockItem(ctx, sc, p.ID); err == nil {
		price = it.SalePrice
	} else if !errors.Is(err, domain.ErrNotFound) { // no stock card — price 0
		return err
	}
	if price < 0 {
		return domain.FieldErrors{"price": "err.positive"}
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		if err := s.checkReplaces(ctx, sc, o.DeviceID, p, in.Replaces); err != nil {
			return err
		}
		line := domain.Line{Kind: domain.LineComponent, PartID: &p.ID, ClientSupplied: in.ClientSupplied,
			Name: p.Title(), Qty: in.Qty, SalePrice: price}
		lineID, err := s.orders.AddLine(ctx, sc, orderID, line)
		if err != nil {
			return err
		}
		if !in.ClientSupplied {
			if err := s.addItem(ctx, sc, lineID, p.ID, in.Qty); err != nil {
				return err
			}
		}
		return s.orders.SetReplaces(ctx, sc, lineID, in.Replaces)
	})
}

func (s *OrderService) checkReplaces(ctx context.Context, sc domain.Scope, deviceID int64, p domain.Part, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	insts, err := s.devices.Installations(ctx, sc, deviceID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.ContainsFunc(insts, func(i domain.Installation) bool { return i.ID == id && replaceable(i, p) }) {
			return domain.FieldErrors{"replaces": "err.replaces"}
		}
	}
	return nil
}

// replaceable: part p may replace an active installation of the same category.
func replaceable(i domain.Installation, p domain.Part) bool {
	return i.Active() && i.Part.CategoryCode != nil && p.CategoryCode != nil && *i.Part.CategoryCode == *p.CategoryCode
}

// ReplaceCandidates are active installations on the order's device in the part's category.
func (s *OrderService) ReplaceCandidates(ctx context.Context, sc domain.Scope, orderID, partID int64) ([]domain.Installation, error) {
	o, err := s.orders.OrderByID(ctx, sc, orderID)
	if err != nil {
		return nil, err
	}
	p, err := s.catalog.PartByID(ctx, partID)
	if err != nil {
		return nil, err
	}
	insts, err := s.devices.Installations(ctx, sc, o.DeviceID)
	if err != nil {
		return nil, err
	}
	var out []domain.Installation
	for _, in := range insts {
		if replaceable(in, p) {
			out = append(out, in)
		}
	}
	return out, nil
}

// UpdateLine changes name, quantity and price of a line. For a component line the
// stock write-off follows the new quantity.
func (s *OrderService) UpdateLine(ctx context.Context, sc domain.Scope, orderID, lineID int64, name string, qty domain.Qty, price domain.Money) error {
	name = strings.TrimSpace(name)
	fe := domain.FieldErrors{}
	if qty <= 0 {
		fe.Add("qty", "err.positive")
	}
	if price < 0 {
		fe.Add("price", "err.positive")
	}
	if name == "" {
		fe.Add("name", "err.required")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		l, ok := findLine(o, lineID)
		if !ok {
			return domain.ErrNotFound
		}
		if l.Kind == domain.LineComponent && !l.ClientSupplied && qty != l.Qty {
			for _, it := range l.Items {
				if err := s.reallocate(ctx, sc, it, qty); err != nil {
					return err
				}
			}
		}
		return s.orders.UpdateLine(ctx, sc, lineID, name, qty, price)
	})
}

// UpdateItemQty edits a consumable's quantity in a service line ("template + edit").
func (s *OrderService) UpdateItemQty(ctx context.Context, sc domain.Scope, orderID, lineID, itemID int64, qty domain.Qty) error {
	if qty <= 0 {
		return domain.FieldErrors{"qty": "err.positive"}
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		it, ok := findItem(o, lineID, itemID)
		if !ok {
			return domain.ErrNotFound
		}
		return s.reallocate(ctx, sc, it, qty)
	})
}

func (s *OrderService) reallocate(ctx context.Context, sc domain.Scope, it domain.LineItem, qty domain.Qty) error {
	if err := s.inventory.returnItem(ctx, sc, it.ID); err != nil {
		return err
	}
	allocs, err := s.inventory.consume(ctx, sc, it.PartID, qty)
	if err != nil {
		return err
	}
	if err := s.inventory.book(ctx, sc, allocs, domain.MoveConsume, "", &it.ID); err != nil {
		return err
	}
	return s.orders.UpdateLineItem(ctx, sc, it.ID, qty, domain.TotalCost(allocs))
}

// AddItem adds a consumable to a service line.
func (s *OrderService) AddItem(ctx context.Context, sc domain.Scope, orderID, lineID, partID int64, qty domain.Qty) error {
	if qty <= 0 {
		return domain.FieldErrors{"qty": "err.positive"}
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		l, ok := findLine(o, lineID)
		if !ok || l.Kind != domain.LineService {
			return domain.ErrNotFound
		}
		return s.addItem(ctx, sc, lineID, partID, qty)
	})
}

func (s *OrderService) RemoveItem(ctx context.Context, sc domain.Scope, orderID, lineID, itemID int64) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		if _, ok := findItem(o, lineID, itemID); !ok {
			return domain.ErrNotFound
		}
		if err := s.inventory.returnItem(ctx, sc, itemID); err != nil {
			return err
		}
		return s.orders.DeleteLineItem(ctx, sc, itemID)
	})
}

// RemoveLine returns the line's stock and deletes it.
func (s *OrderService) RemoveLine(ctx context.Context, sc domain.Scope, orderID, lineID int64) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.editable(ctx, sc, orderID)
		if err != nil {
			return err
		}
		l, ok := findLine(o, lineID)
		if !ok {
			return domain.ErrNotFound
		}
		for _, it := range l.Items {
			if err := s.inventory.returnItem(ctx, sc, it.ID); err != nil {
				return err
			}
		}
		return s.orders.DeleteLine(ctx, sc, lineID)
	})
}

// StatusInput: issuing requires the speed after works or an explicit "not measured".
type StatusInput struct {
	To          domain.OrderStatus
	SpeedAfter  *domain.Speed
	NotMeasured bool
	IssuedOn    time.Time // default today
}

func (s *OrderService) SetStatus(ctx context.Context, sc domain.Scope, orderID int64, in StatusInput) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		o, err := s.locked(ctx, sc, orderID)
		if err != nil {
			return err
		}
		if !o.Status.CanMoveTo(in.To) {
			return domain.ErrInvalidStatus
		}
		switch {
		case in.To == domain.StatusIssued:
			return s.issue(ctx, sc, o, in)
		case o.Status == domain.StatusIssued:
			err = s.undoInstallations(ctx, sc, o.ID)
		case in.To == domain.StatusCancelled:
			err = s.returnAll(ctx, sc, o)
		}
		if err != nil {
			return err
		}
		return s.orders.SetOrderStatus(ctx, sc, o.ID, o.Status, in.To, nil)
	})
}

// undoInstallations (reopening): the order's components leave the device, the replaced ones return.
func (s *OrderService) undoInstallations(ctx context.Context, sc domain.Scope, orderID int64) error {
	replaced, err := s.orders.InstallationsReplaced(ctx, sc, orderID)
	if err != nil {
		return err
	}
	if replaced { // deleting them would lose the other order's replacement
		return domain.ErrReplaced
	}
	if err := s.orders.DeleteOrderInstallations(ctx, sc, orderID); err != nil {
		return err
	}
	return s.orders.ReopenInstallations(ctx, sc, orderID)
}

// returnAll (cancelling) returns everything written off for the order to its lots.
func (s *OrderService) returnAll(ctx context.Context, sc domain.Scope, o domain.Order) error {
	for _, l := range o.Lines {
		for _, it := range l.Items {
			if err := s.inventory.returnItem(ctx, sc, it.ID); err != nil {
				return err
			}
			if err := s.orders.DeleteLineItem(ctx, sc, it.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *OrderService) issue(ctx context.Context, sc domain.Scope, o domain.Order, in StatusInput) error {
	if in.SpeedAfter != nil {
		if !in.SpeedAfter.Valid() {
			return domain.FieldErrors{"speed_after": "err.speed"}
		}
		o.SpeedAfter = in.SpeedAfter
		if err := s.orders.UpdateOrderInfo(ctx, sc, o); err != nil {
			return err
		}
	} else if o.SpeedAfter == nil && !in.NotMeasured {
		return domain.FieldErrors{"speed_after": "err.speed_after_required"}
	}
	on := in.IssuedOn
	if on.IsZero() {
		on = Today(s.clock)
	}
	if on.Before(o.ReceivedOn) {
		return domain.FieldErrors{"issued_on": "err.issued_before_received"}
	}
	if err := s.checkReplacedOn(ctx, sc, o, on); err != nil {
		return err
	}
	for _, l := range o.Lines {
		if l.Kind != domain.LineComponent {
			continue
		}
		if err := s.orders.CloseInstallations(ctx, sc, o.ID, l.Replaces, on); err != nil {
			return err
		}
		lineID := l.ID
		if _, err := s.devices.CreateInstallation(ctx, sc, domain.Installation{DeviceID: o.DeviceID, PartID: *l.PartID,
			Qty: l.Qty, InstalledOn: on}, &lineID); err != nil {
			return err
		}
	}
	return s.orders.SetOrderStatus(ctx, sc, o.ID, o.Status, domain.StatusIssued, &on)
}

// checkReplacedOn: every part the order replaces must still be on the device and must not
// have been installed after the issue date.
func (s *OrderService) checkReplacedOn(ctx context.Context, sc domain.Scope, o domain.Order, on time.Time) error {
	insts, err := s.devices.Installations(ctx, sc, o.DeviceID)
	if err != nil {
		return err
	}
	for _, l := range o.Lines {
		for _, id := range l.Replaces {
			i := slices.IndexFunc(insts, func(i domain.Installation) bool { return i.ID == id })
			if i < 0 || !insts[i].Active() {
				return domain.FieldErrors{"issued_on": "err.replaced_elsewhere"}
			}
			if insts[i].InstalledOn.After(on) {
				return domain.FieldErrors{"issued_on": "err.issued_before_installed"}
			}
		}
	}
	return nil
}

func findLine(o domain.Order, id int64) (domain.Line, bool) {
	for _, l := range o.Lines {
		if l.ID == id {
			return l, true
		}
	}
	return domain.Line{}, false
}

func findItem(o domain.Order, lineID, itemID int64) (domain.LineItem, bool) {
	l, ok := findLine(o, lineID)
	if !ok {
		return domain.LineItem{}, false
	}
	for _, it := range l.Items {
		if it.ID == itemID {
			return it, true
		}
	}
	return domain.LineItem{}, false
}
