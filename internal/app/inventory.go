package app

import (
	"context"
	"strings"

	"gearboxcrm/internal/domain"
)

// InventoryService: a master's stock — lots, FIFO write-offs, adjustments.
type InventoryService struct {
	stock   StockRepo
	catalog CatalogRepo
	tx      TxManager
	clock   Clock
}

func NewInventoryService(s StockRepo, c CatalogRepo, tx TxManager, clock Clock) *InventoryService {
	return &InventoryService{stock: s, catalog: c, tx: tx, clock: clock}
}

func (s *InventoryService) List(ctx context.Context, sc domain.Scope, f StockFilter) ([]domain.StockItem, error) {
	f.Q = strings.TrimSpace(f.Q)
	return s.stock.ListStock(ctx, sc, f)
}

type StockCard struct {
	Item  domain.StockItem
	Lots  []domain.Lot
	Moves []domain.Move
}

func (s *InventoryService) Card(ctx context.Context, sc domain.Scope, partID int64) (StockCard, error) {
	it, err := s.stock.StockItem(ctx, sc, partID)
	if err != nil {
		return StockCard{}, err
	}
	lots, err := s.stock.Lots(ctx, sc, partID, false)
	if err != nil {
		return StockCard{}, err
	}
	moves, err := s.stock.Moves(ctx, sc, partID, 100)
	return StockCard{Item: it, Lots: lots, Moves: moves}, err
}

// Receive books a lot and, if given, sets the sale price; the stock card is created on first receipt.
func (s *InventoryService) Receive(ctx context.Context, sc domain.Scope, r domain.Receipt) error {
	r.Supplier, r.Note = strings.TrimSpace(r.Supplier), strings.TrimSpace(r.Note)
	if r.ReceivedOn.IsZero() {
		r.ReceivedOn = Today(s.clock)
	}
	if err := r.Validate(); err != nil {
		return err
	}
	if _, err := s.catalog.PartByID(ctx, r.PartID); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.stock.EnsureStockItem(ctx, sc, r.PartID); err != nil {
			return err
		}
		lotID, err := s.stock.CreateLot(ctx, sc, r)
		if err != nil {
			return err
		}
		if err := s.stock.AddMove(ctx, sc, domain.Move{LotID: lotID, Kind: domain.MoveReceipt, Qty: r.Qty, UnitCost: r.UnitCost}, nil); err != nil {
			return err
		}
		if r.SalePrice == nil {
			return nil
		}
		return s.stock.SetSalePrice(ctx, sc, r.PartID, *r.SalePrice)
	})
}

// UpdateItem sets the default sale price and the minimal stock (creating the card if needed).
func (s *InventoryService) UpdateItem(ctx context.Context, sc domain.Scope, partID int64, price domain.Money, minQty domain.Qty) error {
	if price < 0 || minQty < 0 {
		return domain.FieldErrors{"sale_price": "err.positive"}
	}
	if _, err := s.catalog.PartByID(ctx, partID); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.stock.EnsureStockItem(ctx, sc, partID); err != nil {
			return err
		}
		return s.stock.UpdateStockItem(ctx, sc, partID, price, minQty)
	})
}

// WriteOff removes qty (defect, inventory shortage) by FIFO with a reason.
func (s *InventoryService) WriteOff(ctx context.Context, sc domain.Scope, partID int64, qty domain.Qty, reason string) error {
	reason = strings.TrimSpace(reason)
	fe := domain.FieldErrors{}
	if qty <= 0 {
		fe.Add("qty", "err.positive")
	}
	if reason == "" {
		fe.Add("reason", "err.required")
	}
	if err := fe.Err(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		allocs, err := s.allocate(ctx, sc, partID, qty)
		if err != nil {
			return err
		}
		return s.book(ctx, sc, allocs, domain.MoveAdjust, reason, nil)
	})
}

// consume writes off qty for an order item (must run inside a transaction).
func (s *InventoryService) consume(ctx context.Context, sc domain.Scope, partID int64, qty domain.Qty) ([]domain.Allocation, error) {
	return s.allocate(ctx, sc, partID, qty)
}

func (s *InventoryService) allocate(ctx context.Context, sc domain.Scope, partID int64, qty domain.Qty) ([]domain.Allocation, error) {
	lots, err := s.stock.LockLots(ctx, sc, partID)
	if err != nil {
		return nil, err
	}
	allocs, available, ok := domain.AllocateFIFO(lots, qty)
	if !ok {
		p, perr := s.catalog.PartByID(ctx, partID)
		if perr != nil {
			return nil, perr
		}
		return nil, &domain.InsufficientStockError{PartID: partID, PartName: p.Title(), Unit: p.Unit, Available: available}
	}
	return allocs, nil
}

// book applies allocations to lots and journals them (consume/adjust: negative qty).
func (s *InventoryService) book(ctx context.Context, sc domain.Scope, allocs []domain.Allocation, kind domain.MoveKind, reason string, orderItemID *int64) error {
	sign := domain.Qty(-1)
	if kind == domain.MoveReturn || kind == domain.MoveReceipt {
		sign = 1
	}
	for _, a := range allocs {
		if err := s.stock.ChangeLotQty(ctx, sc, a.LotID, sign*a.Qty); err != nil {
			return err
		}
		if err := s.stock.AddMove(ctx, sc, domain.Move{LotID: a.LotID, Kind: kind, Qty: sign * a.Qty, UnitCost: a.UnitCost, Reason: reason}, orderItemID); err != nil {
			return err
		}
	}
	return nil
}

// returnItem puts everything still consumed by an order item back into its lots.
func (s *InventoryService) returnItem(ctx context.Context, sc domain.Scope, orderItemID int64) error {
	net, err := s.stock.NetConsumed(ctx, sc, orderItemID)
	if err != nil {
		return err
	}
	return s.book(ctx, sc, net, domain.MoveReturn, "", &orderItemID)
}
