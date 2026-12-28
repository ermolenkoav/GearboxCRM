package app

import (
	"context"

	"gearboxcrm/internal/domain"
)

// TemplateService: a master's service templates with planned consumables.
type TemplateService struct {
	repo  TemplateRepo
	stock StockRepo
}

func NewTemplateService(r TemplateRepo, s StockRepo) *TemplateService {
	return &TemplateService{repo: r, stock: s}
}

// TemplateView adds the standard cost (current FIFO price of the planned consumables).
type TemplateView struct {
	domain.ServiceTemplate
	StdCost  domain.Money
	CostFull bool // false — some consumable is not in stock in the needed amount
}

func (v TemplateView) StdProfit() domain.Money { return v.SalePrice - v.StdCost }

// Active returns templates for the order form: without the standard cost, which takes a
// query per consumable.
func (s *TemplateService) Active(ctx context.Context, sc domain.Scope) ([]domain.ServiceTemplate, error) {
	return s.repo.ListTemplates(ctx, sc, true)
}

// List returns all templates with their standard cost (the services page).
func (s *TemplateService) List(ctx context.Context, sc domain.Scope) ([]TemplateView, error) {
	ts, err := s.repo.ListTemplates(ctx, sc, false)
	if err != nil {
		return nil, err
	}
	out := make([]TemplateView, 0, len(ts))
	for _, t := range ts {
		v, err := s.view(ctx, sc, t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *TemplateService) Get(ctx context.Context, sc domain.Scope, id int64) (TemplateView, error) {
	t, err := s.repo.TemplateByID(ctx, sc, id)
	if err != nil {
		return TemplateView{}, err
	}
	return s.view(ctx, sc, t)
}

func (s *TemplateService) view(ctx context.Context, sc domain.Scope, t domain.ServiceTemplate) (TemplateView, error) {
	v := TemplateView{ServiceTemplate: t, CostFull: true}
	for _, it := range t.Items {
		lots, err := s.stock.Lots(ctx, sc, it.PartID, true)
		if err != nil {
			return v, err
		}
		allocs, _, ok := domain.AllocateFIFO(lots, it.Qty)
		if !ok {
			v.CostFull = false
			continue
		}
		v.StdCost += domain.TotalCost(allocs)
	}
	return v, nil
}

func (s *TemplateService) Save(ctx context.Context, sc domain.Scope, t domain.ServiceTemplate) (int64, error) {
	t.Normalize()
	if err := t.Validate(); err != nil {
		return 0, err
	}
	return s.repo.SaveTemplate(ctx, sc, t)
}
