package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"gearboxcrm/internal/domain"
)

// ClientService: a master's clients and their devices.
type ClientService struct {
	clients ClientRepo
	devices DeviceRepo
	orders  OrderRepo
	tx      TxManager
	clock   Clock
}

func NewClientService(c ClientRepo, d DeviceRepo, o OrderRepo, tx TxManager, clock Clock) *ClientService {
	return &ClientService{clients: c, devices: d, orders: o, tx: tx, clock: clock}
}

func (s *ClientService) List(ctx context.Context, sc domain.Scope, q string, p Page) (Paged[ClientRow], error) {
	p = p.Norm()
	items, total, err := s.clients.ListClients(ctx, sc, strings.TrimSpace(q), p)
	return Paged[ClientRow]{Items: items, Total: total, Page: p}, err
}

func (s *ClientService) Get(ctx context.Context, sc domain.Scope, id int64) (domain.Client, error) {
	return s.clients.ClientByID(ctx, sc, id)
}

// DuplicateClientError points to the existing client with the same phone.
type DuplicateClientError struct{ Existing domain.Client }

func (e *DuplicateClientError) Error() string { return "client with this phone exists" }

func (s *ClientService) Create(ctx context.Context, sc domain.Scope, c domain.Client) (domain.Client, error) {
	c.Normalize()
	if err := c.Validate(); err != nil {
		return c, err
	}
	if ex, err := s.clients.ClientByPhone(ctx, sc, c.Phone); err == nil {
		return c, &DuplicateClientError{Existing: ex}
	} else if !errors.Is(err, domain.ErrNotFound) {
		return c, err
	}
	out, err := s.clients.CreateClient(ctx, sc, c)
	return out, dupAs(err, "phone")
}

func (s *ClientService) Update(ctx context.Context, sc domain.Scope, c domain.Client) error {
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	return dupAs(s.clients.UpdateClient(ctx, sc, c), "phone")
}

func (s *ClientService) Delete(ctx context.Context, sc domain.Scope, id int64) error {
	return s.clients.DeleteClient(ctx, sc, id)
}

// ClientCard is the client page: devices with resource, orders, totals.
type ClientCard struct {
	Client    domain.Client
	Devices   []DeviceCard
	Orders    []OrderRow
	Totals    domain.Totals
	LastVisit *time.Time
}

func (s *ClientService) Card(ctx context.Context, sc domain.Scope, id int64) (ClientCard, error) {
	c, err := s.clients.ClientByID(ctx, sc, id)
	if err != nil {
		return ClientCard{}, err
	}
	card := ClientCard{Client: c}
	devs, err := s.devices.DevicesByClient(ctx, sc, id)
	if err != nil {
		return card, err
	}
	for _, d := range devs {
		dc, err := s.deviceCard(ctx, sc, d)
		if err != nil {
			return card, err
		}
		card.Devices = append(card.Devices, dc)
	}
	card.Orders, _, err = s.orders.ListOrders(ctx, sc, OrderFilter{ClientID: id}, Page{Number: 1, Size: 200})
	if err != nil {
		return card, err
	}
	for _, o := range card.Orders {
		if o.Status == domain.StatusIssued {
			card.Totals.Revenue += o.Totals.Revenue
			card.Totals.Cost += o.Totals.Cost
		}
		if card.LastVisit == nil || o.ReceivedOn.After(*card.LastVisit) {
			v := o.ReceivedOn
			card.LastVisit = &v
		}
	}
	return card, nil
}

// ---- devices ----

func (s *ClientService) Devices(ctx context.Context, sc domain.Scope, clientID int64) ([]domain.Device, error) {
	return s.devices.DevicesByClient(ctx, sc, clientID)
}

func (s *ClientService) Device(ctx context.Context, sc domain.Scope, id int64) (domain.Device, error) {
	return s.devices.DeviceByID(ctx, sc, id)
}

func (s *ClientService) CreateDevice(ctx context.Context, sc domain.Scope, d domain.Device) (domain.Device, error) {
	d.Normalize()
	if err := d.Validate(); err != nil {
		return d, err
	}
	if _, err := s.clients.ClientByID(ctx, sc, d.ClientID); err != nil {
		return d, err
	}
	return s.devices.CreateDevice(ctx, sc, d)
}

func (s *ClientService) UpdateDevice(ctx context.Context, sc domain.Scope, d domain.Device) error {
	d.Normalize()
	if d.ModelID == 0 {
		return domain.FieldErrors{"model_id": "err.required"}
	}
	return s.devices.UpdateDevice(ctx, sc, d)
}

// InstalledPart is an installation with its computed resource.
type InstalledPart struct {
	domain.Installation
	Resource domain.Resource
}

// PartHistory groups a device's installations of one part.
type PartHistory struct {
	Part        domain.Part
	Items       []InstalledPart
	Changes     int // closed installations
	AvgDays     int
	AvgShots    int64
	HasAvgShots bool
}

type DeviceCard struct {
	Device  domain.Device
	Active  []InstalledPart
	History []PartHistory
	Visits  []domain.Visit
	Shots   domain.ShotStats
	Orders  []OrderRow
}

func (s *ClientService) DeviceCard(ctx context.Context, sc domain.Scope, id int64) (DeviceCard, error) {
	d, err := s.devices.DeviceByID(ctx, sc, id)
	if err != nil {
		return DeviceCard{}, err
	}
	card, err := s.deviceCard(ctx, sc, d)
	if err != nil {
		return card, err
	}
	card.Orders, _, err = s.orders.ListOrders(ctx, sc, OrderFilter{DeviceID: id}, Page{Number: 1, Size: 200})
	return card, err
}

func (s *ClientService) deviceCard(ctx context.Context, sc domain.Scope, d domain.Device) (DeviceCard, error) {
	card := DeviceCard{Device: d}
	visits, err := s.devices.Visits(ctx, sc, d.ID)
	if err != nil {
		return card, err
	}
	insts, err := s.devices.Installations(ctx, sc, d.ID)
	if err != nil {
		return card, err
	}
	today := Today(s.clock)
	card.Visits = visits
	card.Shots = domain.ShotStatsOf(visits, today)
	byPart := map[int64]int{}
	for _, in := range insts {
		ip := InstalledPart{Installation: in, Resource: domain.ResourceOf(in, visits, today)}
		if in.Active() {
			card.Active = append(card.Active, ip)
		}
		i, ok := byPart[in.PartID]
		if !ok {
			i = len(card.History)
			byPart[in.PartID] = i
			card.History = append(card.History, PartHistory{Part: in.Part})
		}
		card.History[i].Items = append(card.History[i].Items, ip)
	}
	for i := range card.History {
		h := &card.History[i]
		var days, shots int64
		var withShots int64
		for _, it := range h.Items {
			if it.Active() {
				continue
			}
			h.Changes++
			days += int64(it.Resource.Days)
			if it.Resource.Observations > 0 {
				shots += it.Resource.Shots
				withShots++
			}
		}
		if h.Changes > 0 {
			h.AvgDays = int(days / int64(h.Changes))
		}
		if withShots > 0 {
			h.AvgShots, h.HasAvgShots = shots/withShots, true
		}
	}
	return card, nil
}

// ManualInstallation registers a component that was on the device before tracking.
func (s *ClientService) AddManualInstallation(ctx context.Context, sc domain.Scope, deviceID, partID int64, qty domain.Qty, on time.Time) error {
	if _, err := s.devices.DeviceByID(ctx, sc, deviceID); err != nil {
		return err
	}
	fe := domain.FieldErrors{}
	if partID == 0 {
		fe.Add("part_id", "err.required")
	}
	if qty <= 0 {
		fe.Add("qty", "err.positive")
	}
	if on.IsZero() {
		fe.Add("installed_on", "err.required")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	_, err := s.devices.CreateInstallation(ctx, sc, domain.Installation{DeviceID: deviceID, PartID: partID, Qty: qty,
		InstalledOn: on, Approximate: true}, nil)
	return err
}

func (s *ClientService) DeleteManualInstallation(ctx context.Context, sc domain.Scope, deviceID, id int64) error {
	return s.devices.DeleteInstallation(ctx, sc, deviceID, id)
}
