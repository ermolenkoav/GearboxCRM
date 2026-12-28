package domain

import "time"

type StockItem struct {
	PartID    int64
	Part      Part
	SalePrice Money
	MinQty    Qty
	OnHand    Qty   // Σ qty_left
	Value     Money // Σ qty_left × unit_cost
}

func (s StockItem) BelowMin() bool { return s.MinQty > 0 && s.OnHand < s.MinQty }

type Lot struct {
	ID          int64
	PartID      int64
	ReceivedOn  time.Time
	QtyReceived Qty
	QtyLeft     Qty
	UnitCost    Money
	Supplier    string
	Note        string
}

type Receipt struct {
	PartID     int64
	ReceivedOn time.Time
	Qty        Qty
	UnitCost   Money
	Supplier   string
	Note       string
	SalePrice  *Money // new default sale price; nil keeps the current one
}

func (r Receipt) Validate() error {
	fe := FieldErrors{}
	if r.PartID == 0 {
		fe.Add("part_id", "err.required")
	}
	if r.Qty <= 0 {
		fe.Add("qty", "err.positive")
	}
	if r.UnitCost < 0 {
		fe.Add("unit_cost", "err.positive")
	}
	if r.SalePrice != nil && *r.SalePrice < 0 {
		fe.Add("sale_price", "err.positive")
	}
	if r.ReceivedOn.IsZero() {
		fe.Add("received_on", "err.required")
	}
	return fe.Err()
}

type MoveKind string

const (
	MoveReceipt MoveKind = "receipt"
	MoveConsume MoveKind = "consume"
	MoveReturn  MoveKind = "return"
	MoveAdjust  MoveKind = "adjust"
)

type Move struct {
	ID       int64
	LotID    int64
	Kind     MoveKind
	Qty      Qty // signed
	UnitCost Money
	Reason   string
	At       time.Time
}

// Allocation is the part of a write-off taken from one lot.
type Allocation struct {
	LotID    int64
	Qty      Qty
	UnitCost Money
}

func (a Allocation) Cost() Money { return a.UnitCost.Mul(a.Qty) }

// AllocateFIFO takes qty from lots in the given order (oldest first). It returns
// the allocations, or the available total when stock is insufficient.
func AllocateFIFO(lots []Lot, qty Qty) ([]Allocation, Qty, bool) {
	var (
		out       []Allocation
		available Qty
	)
	for _, l := range lots {
		available += l.QtyLeft
	}
	if qty <= 0 || available < qty {
		return nil, available, false
	}
	need := qty
	for _, l := range lots {
		if need == 0 {
			break
		}
		take := min(l.QtyLeft, need)
		if take == 0 {
			continue
		}
		out = append(out, Allocation{LotID: l.ID, Qty: take, UnitCost: l.UnitCost})
		need -= take
	}
	return out, available, true
}

// TotalCost sums allocation costs.
func TotalCost(as []Allocation) Money {
	var c Money
	for _, a := range as {
		c += a.Cost()
	}
	return c
}

// ServiceTemplate is a service with a sale price and planned consumables.
type ServiceTemplate struct {
	ID        int64
	Name      string
	SalePrice Money
	Active    bool
	Items     []TemplateItem
}

type TemplateItem struct {
	PartID   int64
	PartName string
	Unit     Unit
	Qty      Qty
}

func (t *ServiceTemplate) Normalize() { t.Name = trimSpace(t.Name) }

func (t ServiceTemplate) Validate() error {
	fe := FieldErrors{}
	if t.Name == "" {
		fe.Add("name", "err.required")
	}
	if t.SalePrice < 0 {
		fe.Add("sale_price", "err.positive")
	}
	seen := map[int64]bool{}
	for _, it := range t.Items {
		if it.Qty <= 0 {
			fe.Add("items", "err.positive")
		}
		if seen[it.PartID] {
			fe.Add("items", "err.duplicate")
		}
		seen[it.PartID] = true
	}
	return fe.Err()
}
