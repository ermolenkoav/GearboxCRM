package app

import (
	"context"
	"errors"
	"strings"

	"gearboxcrm/internal/domain"
)

// CatalogService: shared dictionaries. Anyone adds; only admins edit and delete.
type CatalogService struct {
	repo CatalogRepo
	tx   TxManager
}

func NewCatalogService(r CatalogRepo, tx TxManager) *CatalogService {
	return &CatalogService{repo: r, tx: tx}
}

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

// AllParts returns every part (merge form).
func (c *CatalogService) AllParts(ctx context.Context) ([]domain.Part, error) {
	return c.repo.ListParts(ctx, PartFilter{Limit: 1000000})
}

// AllModels returns every model (merge form, pickers that must not miss any).
func (c *CatalogService) AllModels(ctx context.Context) ([]domain.DeviceModel, error) {
	return c.repo.ListModels(ctx, "", 100000)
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
	return dupAs(c.tx.Do(ctx, func(ctx context.Context) error {
		if err := c.repo.LockParts(ctx, p.ID); err != nil { // new references wait
			return err
		}
		cur, err := c.repo.PartByID(ctx, p.ID)
		if err != nil {
			return err
		}
		if cur.Unit != p.Unit || cur.Kind != p.Kind {
			used, err := c.repo.PartInUse(ctx, p.ID)
			if err != nil {
				return err
			}
			if used { // would silently turn every master's grams into pieces
				return domain.FieldErrors{"unit": "err.part_in_use"}
			}
		}
		return c.repo.UpdatePart(ctx, p)
	}), "name")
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

// ---- merging duplicates (admin) ----
//
// Every merge runs in one transaction and first locks the rows it merges (FOR UPDATE,
// id order). Concurrent writes that reference them (a receipt, an order line, a new
// part of the target manufacturer) take KEY SHARE on the same rows and wait, so the
// merge sees a stable set of references. A unique/FK conflict that still happens is
// reported as "the catalog changed, retry" instead of a generic error.

// MergeManufacturers moves models and parts of a duplicate manufacturer to the target;
// a model or part whose name already exists at the target is merged into it.
func (c *CatalogService) MergeManufacturers(ctx context.Context, actor domain.User, fromID, toID int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	if fromID == toID {
		return domain.FieldErrors{"into": "err.merge_same"}
	}
	return retryable(c.tx.Do(ctx, func(ctx context.Context) error {
		if err := c.repo.LockManufacturers(ctx, fromID, toID); err != nil {
			return err
		}
		if _, err := c.repo.ManufacturerByID(ctx, toID); err != nil {
			return err
		}
		if _, err := c.repo.ManufacturerByID(ctx, fromID); err != nil {
			return err
		}
		parts, err := c.repo.PartsByManufacturer(ctx, fromID)
		if err != nil {
			return err
		}
		twins, err := c.partTwins(ctx, parts, toID)
		if err != nil {
			return err
		}
		if err := c.moveModels(ctx, fromID, toID); err != nil {
			return err
		}
		if err := c.moveParts(ctx, parts, twins, toID); err != nil {
			return err
		}
		return c.repo.DeleteManufacturer(ctx, fromID)
	}))
}

// partTwins finds, for each part, a same-name part of manufacturer toID and checks every pair
// can be merged before anything changes; the conflict names the offending part.
func (c *CatalogService) partTwins(ctx context.Context, parts []domain.Part, toID int64) (map[int64]domain.Part, error) {
	twins := map[int64]domain.Part{}
	for _, p := range parts {
		twin, err := c.repo.PartNamed(ctx, toID, p.Name)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		if p.CanMergeInto(twin) != nil {
			return nil, &domain.MergeConflictError{PartName: p.Name}
		}
		twins[p.ID] = twin
	}
	return twins, nil
}

// moveModels re-parents the models of fromID; a model whose name exists at toID merges into it.
func (c *CatalogService) moveModels(ctx context.Context, fromID, toID int64) error {
	models, err := c.repo.ModelsByManufacturer(ctx, fromID)
	if err != nil {
		return err
	}
	for _, m := range models {
		twin, err := c.repo.ModelNamed(ctx, toID, m.Name)
		switch {
		case err == nil:
			err = c.mergeModels(ctx, m.ID, twin.ID)
		case errors.Is(err, domain.ErrNotFound):
			err = c.repo.UpdateModel(ctx, m.ID, toID, m.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// moveParts merges parts that have a twin and re-parents the rest to toID.
func (c *CatalogService) moveParts(ctx context.Context, parts []domain.Part, twins map[int64]domain.Part, toID int64) error {
	for _, p := range parts {
		if twin, ok := twins[p.ID]; ok {
			if err := c.mergeParts(ctx, p, twin); err != nil {
				return err
			}
			continue
		}
		p.ManufacturerID = &toID
		if err := c.repo.UpdatePart(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// MergeModels moves all devices (of every master) to the target model and deletes the duplicate.
func (c *CatalogService) MergeModels(ctx context.Context, actor domain.User, fromID, toID int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	if fromID == toID {
		return domain.FieldErrors{"into": "err.merge_same"}
	}
	return retryable(c.tx.Do(ctx, func(ctx context.Context) error {
		if _, err := c.repo.ModelByID(ctx, toID); err != nil {
			return err
		}
		if _, err := c.repo.ModelByID(ctx, fromID); err != nil {
			return err
		}
		return c.mergeModels(ctx, fromID, toID)
	}))
}

func (c *CatalogService) mergeModels(ctx context.Context, fromID, toID int64) error {
	if err := c.repo.LockModels(ctx, fromID, toID); err != nil {
		return err
	}
	if err := c.repo.MoveDevicesToModel(ctx, fromID, toID); err != nil {
		return err
	}
	return c.repo.DeleteModel(ctx, fromID)
}

// MergeParts re-points stock, templates, orders and installations of every master to
// the target part and deletes the duplicate. Kind and unit must match.
func (c *CatalogService) MergeParts(ctx context.Context, actor domain.User, fromID, toID int64) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	if fromID == toID {
		return domain.FieldErrors{"into": "err.merge_same"}
	}
	return retryable(c.tx.Do(ctx, func(ctx context.Context) error {
		from, err := c.repo.PartByID(ctx, fromID)
		if err != nil {
			return err
		}
		to, err := c.repo.PartByID(ctx, toID)
		if err != nil {
			return err
		}
		return c.mergeParts(ctx, from, to)
	}))
}

func (c *CatalogService) mergeParts(ctx context.Context, from, to domain.Part) error {
	if err := from.CanMergeInto(to); err != nil {
		return err
	}
	if err := c.repo.LockParts(ctx, from.ID, to.ID); err != nil {
		return err
	}
	if err := c.repo.MovePartRefs(ctx, from.ID, to.ID); err != nil {
		return err
	}
	return c.repo.DeletePart(ctx, from.ID)
}

// retryable reports a conflict that slipped past the locks as "catalog changed, retry".
func retryable(err error) error {
	if errors.Is(err, domain.ErrConflict) {
		return domain.FieldErrors{"into": "err.merge_retry"}
	}
	return err
}
