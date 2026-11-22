package app

import (
	"context"
	"errors"
	"strings"

	"gearboxcrm/internal/domain"
)

// CatalogService: shared dictionaries. Anyone adds; only admins edit and delete.
type CatalogService struct{ repo CatalogRepo }

func NewCatalogService(r CatalogRepo) *CatalogService { return &CatalogService{repo: r} }

func (c *CatalogService) Manufacturers(ctx context.Context, q string) ([]domain.Manufacturer, error) {
	return c.repo.ListManufacturers(ctx, strings.TrimSpace(q))
}

func (c *CatalogService) CreateManufacturer(ctx context.Context, name string) (domain.Manufacturer, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Manufacturer{}, domain.FieldErrors{"name": "err.required"}
	}
	m, err := c.repo.CreateManufacturer(ctx, name)
	return m, dupAs(err, "name")
}

func (c *CatalogService) RenameManufacturer(ctx context.Context, actor domain.User, id int64, name string) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.FieldErrors{"name": "err.required"}
	}
	return dupAs(c.repo.RenameManufacturer(ctx, id, name), "name")
}

func (c *CatalogService) DeleteManufacturer(ctx context.Context, actor domain.User, id int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return c.repo.DeleteManufacturer(ctx, id)
}

func (c *CatalogService) Models(ctx context.Context, q string) ([]domain.DeviceModel, error) {
	return c.repo.ListModels(ctx, strings.TrimSpace(q), 200)
}

func (c *CatalogService) Model(ctx context.Context, id int64) (domain.DeviceModel, error) {
	return c.repo.ModelByID(ctx, id)
}

func (c *CatalogService) CreateModel(ctx context.Context, manufacturerID int64, name string) (domain.DeviceModel, error) {
	name = strings.TrimSpace(name)
	fe := domain.FieldErrors{}
	if name == "" {
		fe.Add("name", "err.required")
	}
	if manufacturerID == 0 {
		fe.Add("manufacturer_id", "err.required")
	}
	if err := fe.Err(); err != nil {
		return domain.DeviceModel{}, err
	}
	m, err := c.repo.CreateModel(ctx, manufacturerID, name)
	return m, dupAs(err, "name")
}

func (c *CatalogService) UpdateModel(ctx context.Context, actor domain.User, id, manufacturerID int64, name string) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" || manufacturerID == 0 {
		return domain.FieldErrors{"name": "err.required"}
	}
	return dupAs(c.repo.UpdateModel(ctx, id, manufacturerID, name), "name")
}

func (c *CatalogService) DeleteModel(ctx context.Context, actor domain.User, id int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return c.repo.DeleteModel(ctx, id)
}

func (c *CatalogService) Categories(ctx context.Context) ([]domain.PartCategory, error) {
	return c.repo.ListCategories(ctx)
}

func (c *CatalogService) SaveCategory(ctx context.Context, actor domain.User, cat domain.PartCategory) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	cat.Code, cat.NameRU, cat.NameEN = strings.TrimSpace(cat.Code), strings.TrimSpace(cat.NameRU), strings.TrimSpace(cat.NameEN)
	fe := domain.FieldErrors{}
	if cat.Code == "" {
		fe.Add("code", "err.required")
	}
	if cat.NameRU == "" {
		fe.Add("name_ru", "err.required")
	}
	if cat.NameEN == "" {
		fe.Add("name_en", "err.required")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	return c.repo.SaveCategory(ctx, cat)
}

func (c *CatalogService) Parts(ctx context.Context, f PartFilter) ([]domain.Part, error) {
	f.Q = strings.TrimSpace(f.Q)
	if f.Limit == 0 {
		f.Limit = 200
	}
	return c.repo.ListParts(ctx, f)
}

func (c *CatalogService) Part(ctx context.Context, id int64) (domain.Part, error) {
	return c.repo.PartByID(ctx, id)
}

func (c *CatalogService) CreatePart(ctx context.Context, p domain.Part) (domain.Part, error) {
	p.Normalize()
	if err := p.Validate(); err != nil {
		return p, err
	}
	out, err := c.repo.CreatePart(ctx, p)
	return out, dupAs(err, "name")
}

func (c *CatalogService) UpdatePart(ctx context.Context, actor domain.User, p domain.Part) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	p.Normalize()
	if err := p.Validate(); err != nil {
		return err
	}
	return dupAs(c.repo.UpdatePart(ctx, p), "name")
}

func (c *CatalogService) DeletePart(ctx context.Context, actor domain.User, id int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return c.repo.DeletePart(ctx, id)
}

// dupAs turns a unique violation into a field error.
func dupAs(err error, field string) error {
	if errors.Is(err, domain.ErrConflict) {
		return domain.FieldErrors{field: "err.duplicate"}
	}
	return err
}
