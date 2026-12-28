package pg

import (
	"context"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/domain"
)

// Catalog implements app.CatalogRepo (shared dictionaries).
type Catalog struct{ *DB }

func (r Catalog) ListManufacturers(ctx context.Context, q string) ([]domain.Manufacturer, error) {
	rs, err := r.q(ctx).ListManufacturers(ctx, q)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Manufacturer, len(rs))
	for i, m := range rs {
		out[i] = domain.Manufacturer{ID: m.ID, Name: m.Name}
	}
	return out, nil
}

func (r Catalog) CreateManufacturer(ctx context.Context, name string) (domain.Manufacturer, error) {
	m, err := r.q(ctx).CreateManufacturer(ctx, name)
	return domain.Manufacturer{ID: m.ID, Name: m.Name}, mapErr(err)
}

func (r Catalog) RenameManufacturer(ctx context.Context, id int64, name string) error {
	return rows(r.q(ctx).RenameManufacturer(ctx, db.RenameManufacturerParams{ID: id, Name: name}))
}

func (r Catalog) DeleteManufacturer(ctx context.Context, id int64) error {
	return rows(r.q(ctx).DeleteManufacturer(ctx, id))
}

func (r Catalog) ListModels(ctx context.Context, q string, limit int) ([]domain.DeviceModel, error) {
	rs, err := r.q(ctx).ListModels(ctx, db.ListModelsParams{Q: q, Lim: int32(limit)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.DeviceModel, len(rs))
	for i, m := range rs {
		out[i] = domain.DeviceModel{ID: m.ID, ManufacturerID: m.ManufacturerID, ManufacturerName: m.ManufacturerName, Name: m.Name}
	}
	return out, nil
}

func (r Catalog) ModelByID(ctx context.Context, id int64) (domain.DeviceModel, error) {
	m, err := r.q(ctx).ModelByID(ctx, id)
	return domain.DeviceModel{ID: m.ID, ManufacturerID: m.ManufacturerID, ManufacturerName: m.ManufacturerName, Name: m.Name}, mapErr(err)
}

func (r Catalog) CreateModel(ctx context.Context, manufacturerID int64, name string) (domain.DeviceModel, error) {
	id, err := r.q(ctx).CreateModel(ctx, db.CreateModelParams{ManufacturerID: manufacturerID, Name: name})
	if err != nil {
		return domain.DeviceModel{}, mapErr(err)
	}
	return r.ModelByID(ctx, id)
}

func (r Catalog) UpdateModel(ctx context.Context, id, manufacturerID int64, name string) error {
	return rows(r.q(ctx).UpdateModel(ctx, db.UpdateModelParams{ID: id, ManufacturerID: manufacturerID, Name: name}))
}

func (r Catalog) DeleteModel(ctx context.Context, id int64) error {
	return rows(r.q(ctx).DeleteModel(ctx, id))
}

func (r Catalog) ListCategories(ctx context.Context) ([]domain.PartCategory, error) {
	rs, err := r.q(ctx).ListCategories(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.PartCategory, len(rs))
	for i, c := range rs {
		out[i] = domain.PartCategory{Code: c.Code, NameRU: c.NameRu, NameEN: c.NameEn}
	}
	return out, nil
}

func (r Catalog) SaveCategory(ctx context.Context, c domain.PartCategory) error {
	return mapErr(r.q(ctx).SaveCategory(ctx, db.SaveCategoryParams{Code: c.Code, NameRu: c.NameRU, NameEn: c.NameEN}))
}

func (r Catalog) ListParts(ctx context.Context, f app.PartFilter) ([]domain.Part, error) {
	rs, err := r.q(ctx).ListParts(ctx, db.ListPartsParams{Q: f.Q, Kind: string(f.Kind), Category: f.Category, Lim: int32(f.Limit)})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Part, len(rs))
	for i, p := range rs {
		out[i] = part(p.ID, p.ManufacturerID, p.ManufacturerName, p.Name, p.Kind, p.CategoryCode, p.Unit, p.Comment)
	}
	return out, nil
}

func (r Catalog) PartByID(ctx context.Context, id int64) (domain.Part, error) {
	p, err := r.q(ctx).PartByID(ctx, id)
	if err != nil {
		return domain.Part{}, mapErr(err)
	}
	return part(p.ID, p.ManufacturerID, p.ManufacturerName, p.Name, p.Kind, p.CategoryCode, p.Unit, p.Comment), nil
}

func (r Catalog) CreatePart(ctx context.Context, p domain.Part) (domain.Part, error) {
	id, err := r.q(ctx).CreatePart(ctx, db.CreatePartParams{ManufacturerID: p.ManufacturerID, Name: p.Name, Kind: string(p.Kind),
		CategoryCode: p.CategoryCode, Unit: string(p.Unit), Comment: p.Comment})
	if err != nil {
		return p, mapErr(err)
	}
	return r.PartByID(ctx, id)
}

func (r Catalog) UpdatePart(ctx context.Context, p domain.Part) error {
	return rows(r.q(ctx).UpdatePart(ctx, db.UpdatePartParams{ID: p.ID, ManufacturerID: p.ManufacturerID, Name: p.Name,
		Kind: string(p.Kind), CategoryCode: p.CategoryCode, Unit: string(p.Unit), Comment: p.Comment}))
}

func (r Catalog) PartInUse(ctx context.Context, id int64) (bool, error) {
	used, err := r.q(ctx).PartInUse(ctx, id)
	return used, mapErr(err)
}

func (r Catalog) DeletePart(ctx context.Context, id int64) error {
	return rows(r.q(ctx).DeletePart(ctx, id))
}

// ---- merge duplicates ----

func (r Catalog) ModelsByManufacturer(ctx context.Context, manufacturerID int64) ([]domain.DeviceModel, error) {
	rs, err := r.q(ctx).ModelsByManufacturer(ctx, manufacturerID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.DeviceModel, len(rs))
	for i, m := range rs {
		out[i] = domain.DeviceModel{ID: m.ID, ManufacturerID: m.ManufacturerID, ManufacturerName: m.ManufacturerName, Name: m.Name}
	}
	return out, nil
}

func (r Catalog) PartsByManufacturer(ctx context.Context, manufacturerID int64) ([]domain.Part, error) {
	rs, err := r.q(ctx).PartsByManufacturer(ctx, &manufacturerID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Part, len(rs))
	for i, p := range rs {
		out[i] = part(p.ID, p.ManufacturerID, p.ManufacturerName, p.Name, p.Kind, p.CategoryCode, p.Unit, p.Comment)
	}
	return out, nil
}

func (r Catalog) MoveDevicesToModel(ctx context.Context, fromID, toID int64) error {
	return mapErr(r.q(ctx).MoveDevicesToModel(ctx, db.MoveDevicesToModelParams{FromID: fromID, ToID: toID}))
}

// MovePartRefs re-points every reference of all masters from one part to another:
// stock cards and lots, template items (quantities summed), order lines and items,
// installations. The caller deletes the source part afterwards (same transaction).
func (r Catalog) MovePartRefs(ctx context.Context, fromID, toID int64) error {
	q := r.q(ctx)
	steps := []func() error{
		func() error { return q.LockStockItemsOfPart(ctx, fromID) },
		func() error { return q.MergeStockItems(ctx, db.MergeStockItemsParams{FromID: fromID, ToID: toID}) },
		func() error { return q.MoveLotsToPart(ctx, db.MoveLotsToPartParams{FromID: fromID, ToID: toID}) },
		func() error { return q.DeleteStockItemsOfPart(ctx, fromID) },
		func() error {
			return q.MergeTemplateItems(ctx, db.MergeTemplateItemsParams{FromID: fromID, ToID: toID})
		},
		func() error { return q.DeleteTemplateItemsOfPart(ctx, fromID) },
		func() error {
			return q.MoveOrderLinesToPart(ctx, db.MoveOrderLinesToPartParams{FromID: fromID, ToID: toID})
		},
		func() error {
			return q.MoveOrderItemsToPart(ctx, db.MoveOrderItemsToPartParams{FromID: fromID, ToID: toID})
		},
		func() error {
			return q.MoveInstallationsToPart(ctx, db.MoveInstallationsToPartParams{FromID: fromID, ToID: toID})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func (r Catalog) ManufacturerByID(ctx context.Context, id int64) (domain.Manufacturer, error) {
	m, err := r.q(ctx).ManufacturerByID(ctx, id)
	return domain.Manufacturer{ID: m.ID, Name: m.Name}, mapErr(err)
}

// Lock takes row locks (FOR UPDATE, id order — no deadlocks between merges) on catalog
// records for the rest of the transaction.
func (r Catalog) LockManufacturers(ctx context.Context, ids ...int64) error {
	return mapErr(r.q(ctx).LockManufacturers(ctx, ids))
}

func (r Catalog) LockModels(ctx context.Context, ids ...int64) error {
	return mapErr(r.q(ctx).LockModels(ctx, ids))
}

func (r Catalog) LockParts(ctx context.Context, ids ...int64) error {
	return mapErr(r.q(ctx).LockParts(ctx, ids))
}

// ModelNamed finds a manufacturer's model by name using the unique index's rule (lower()).
func (r Catalog) ModelNamed(ctx context.Context, manufacturerID int64, name string) (domain.DeviceModel, error) {
	m, err := r.q(ctx).ModelByManufacturerAndName(ctx, db.ModelByManufacturerAndNameParams{ManufacturerID: manufacturerID, Name: name})
	if err != nil {
		return domain.DeviceModel{}, mapErr(err)
	}
	return domain.DeviceModel{ID: m.ID, ManufacturerID: m.ManufacturerID, ManufacturerName: m.ManufacturerName, Name: m.Name}, nil
}

// PartNamed finds a manufacturer's part by name using the unique index's rule (lower()).
func (r Catalog) PartNamed(ctx context.Context, manufacturerID int64, name string) (domain.Part, error) {
	p, err := r.q(ctx).PartByManufacturerAndName(ctx, db.PartByManufacturerAndNameParams{ManufacturerID: manufacturerID, Name: name})
	if err != nil {
		return domain.Part{}, mapErr(err)
	}
	return part(p.ID, p.ManufacturerID, p.ManufacturerName, p.Name, p.Kind, p.CategoryCode, p.Unit, p.Comment), nil
}
