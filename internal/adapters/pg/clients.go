package pg

import (
	"context"
	"time"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// Clients implements app.ClientRepo and app.DeviceRepo.
type Clients struct{ *DB }

func (r Clients) ListClients(ctx context.Context, s domain.Scope, q string, p app.Page) ([]app.ClientRow, int, error) {
	rs, err := r.q(ctx).ListClients(ctx, db.ListClientsParams{MasterID: s.MasterID, Q: q, Lim: int32(p.Size), Off: int32(p.Offset())})
	if err != nil {
		return nil, 0, mapErr(err)
	}
	out := make([]app.ClientRow, len(rs))
	total := 0
	for i, c := range rs {
		row := app.ClientRow{Client: domain.Client{ID: c.ID, FirstName: c.FirstName, LastName: c.LastName, Phone: c.Phone,
			Team: c.Team, Info: c.Info, CreatedAt: c.CreatedAt}, Devices: int(c.Devices), Orders: int(c.Orders)}
		if c.LastVisit.Year() > 1 {
			lv := c.LastVisit
			row.LastVisit = &lv
		}
		out[i], total = row, int(c.Total)
	}
	return out, total, nil
}

func client(id int64, fn, ln, phone, team, info string, created time.Time) domain.Client {
	return domain.Client{ID: id, FirstName: fn, LastName: ln, Phone: phone, Team: team, Info: info, CreatedAt: created}
}

func (r Clients) ClientByID(ctx context.Context, s domain.Scope, id int64) (domain.Client, error) {
	c, err := r.q(ctx).ClientByID(ctx, db.ClientByIDParams{MasterID: s.MasterID, ID: id})
	return client(c.ID, c.FirstName, c.LastName, c.Phone, c.Team, c.Info, c.CreatedAt), mapErr(err)
}

func (r Clients) ClientByPhone(ctx context.Context, s domain.Scope, phone string) (domain.Client, error) {
	c, err := r.q(ctx).ClientByPhone(ctx, db.ClientByPhoneParams{MasterID: s.MasterID, Phone: phone})
	return client(c.ID, c.FirstName, c.LastName, c.Phone, c.Team, c.Info, c.CreatedAt), mapErr(err)
}

func (r Clients) CreateClient(ctx context.Context, s domain.Scope, c domain.Client) (domain.Client, error) {
	row, err := r.q(ctx).CreateClient(ctx, db.CreateClientParams{MasterID: s.MasterID, FirstName: c.FirstName, LastName: c.LastName,
		Phone: c.Phone, Team: c.Team, Info: c.Info})
	c.ID, c.CreatedAt = row.ID, row.CreatedAt
	return c, mapErr(err)
}

func (r Clients) UpdateClient(ctx context.Context, s domain.Scope, c domain.Client) error {
	return rows(r.q(ctx).UpdateClient(ctx, db.UpdateClientParams{MasterID: s.MasterID, ID: c.ID, FirstName: c.FirstName,
		LastName: c.LastName, Phone: c.Phone, Team: c.Team, Info: c.Info}))
}

func (r Clients) DeleteClient(ctx context.Context, s domain.Scope, id int64) error {
	return rows(r.q(ctx).DeleteClient(ctx, db.DeleteClientParams{MasterID: s.MasterID, ID: id}))
}

func device(id, clientID int64, clientName string, modelID, mID int64, mName, model, serial, label, notes string, created time.Time) domain.Device {
	return domain.Device{ID: id, ClientID: clientID, ClientName: clientName, ModelID: modelID,
		Model:  domain.DeviceModel{ID: modelID, ManufacturerID: mID, ManufacturerName: mName, Name: model},
		Serial: serial, Label: label, Notes: notes, CreatedAt: created}
}

func (r Clients) DevicesByClient(ctx context.Context, s domain.Scope, clientID int64) ([]domain.Device, error) {
	rs, err := r.q(ctx).DevicesByClient(ctx, db.DevicesByClientParams{MasterID: s.MasterID, ClientID: clientID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Device, len(rs))
	for i, d := range rs {
		out[i] = device(d.ID, d.ClientID, d.ClientName, d.ModelID, d.ManufacturerID, d.ManufacturerName, d.ModelName, d.Serial, d.Label, d.Notes, d.CreatedAt)
	}
	return out, nil
}

func (r Clients) DeviceByID(ctx context.Context, s domain.Scope, id int64) (domain.Device, error) {
	d, err := r.q(ctx).DeviceByID(ctx, db.DeviceByIDParams{MasterID: s.MasterID, ID: id})
	if err != nil {
		return domain.Device{}, mapErr(err)
	}
	return device(d.ID, d.ClientID, d.ClientName, d.ModelID, d.ManufacturerID, d.ManufacturerName, d.ModelName, d.Serial, d.Label, d.Notes, d.CreatedAt), nil
}

func (r Clients) CreateDevice(ctx context.Context, s domain.Scope, d domain.Device) (domain.Device, error) {
	row, err := r.q(ctx).CreateDevice(ctx, db.CreateDeviceParams{MasterID: s.MasterID, ClientID: d.ClientID, ModelID: d.ModelID,
		Serial: d.Serial, Label: d.Label, Notes: d.Notes})
	if err != nil {
		return d, mapErr(err)
	}
	return r.DeviceByID(ctx, s, row.ID)
}

func (r Clients) UpdateDevice(ctx context.Context, s domain.Scope, d domain.Device) error {
	return rows(r.q(ctx).UpdateDevice(ctx, db.UpdateDeviceParams{MasterID: s.MasterID, ID: d.ID, ModelID: d.ModelID,
		Serial: d.Serial, Label: d.Label, Notes: d.Notes}))
}

func (r Clients) Visits(ctx context.Context, s domain.Scope, deviceID int64) ([]domain.Visit, error) {
	rs, err := r.q(ctx).DeviceVisits(ctx, db.DeviceVisitsParams{MasterID: s.MasterID, DeviceID: deviceID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Visit, len(rs))
	for i, v := range rs {
		out[i] = domain.Visit{ReceivedOn: v.ReceivedOn, Shots: v.ShotsSinceLastVisit}
	}
	return out, nil
}

func (r Clients) Installations(ctx context.Context, s domain.Scope, deviceID int64) ([]domain.Installation, error) {
	rs, err := r.q(ctx).DeviceInstallations(ctx, db.DeviceInstallationsParams{MasterID: s.MasterID, DeviceID: deviceID})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Installation, len(rs))
	for i, x := range rs {
		out[i] = domain.Installation{ID: x.ID, DeviceID: x.DeviceID, PartID: x.PartID, Qty: domain.Qty(x.Qty),
			InstalledOn: x.InstalledOn, InstalledOrder: x.InstalledOrderID, Approximate: x.Approximate,
			RemovedOn: x.RemovedOn, RemovedOrder: x.RemovedOrderID,
			Part: part(x.PartID, x.ManufacturerID, x.ManufacturerName, x.Name, x.Kind, x.CategoryCode, x.Unit, x.Comment)}
	}
	return out, nil
}

func (r Clients) CreateInstallation(ctx context.Context, s domain.Scope, i domain.Installation, lineID *int64) (int64, error) {
	id, err := r.q(ctx).CreateInstallation(ctx, db.CreateInstallationParams{MasterID: s.MasterID, DeviceID: i.DeviceID,
		PartID: i.PartID, Qty: int64(i.Qty), InstalledOn: i.InstalledOn, InstalledLineID: lineID, Approximate: i.Approximate})
	return id, mapErr(err)
}

func (r Clients) DeleteInstallation(ctx context.Context, s domain.Scope, deviceID, id int64) error {
	return rows(r.q(ctx).DeleteManualInstallation(ctx, db.DeleteManualInstallationParams{MasterID: s.MasterID, DeviceID: deviceID, ID: id}))
}
