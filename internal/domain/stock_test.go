package domain

import "testing"

func TestAllocateFIFO(t *testing.T) {
	lots := []Lot{{ID: 1, QtyLeft: QtyOf(3), UnitCost: 50000}, {ID: 2, QtyLeft: QtyOf(10), UnitCost: 60000}}
	tests := []struct {
		name  string
		qty   Qty
		ok    bool
		cost  Money
		parts int
	}{
		{"within first lot", QtyOf(2), true, 100000, 1},
		{"across lots (spec: 3×500 + 2×600)", QtyOf(5), true, 270000, 2},
		{"exactly all", QtyOf(13), true, 750000, 2},
		{"insufficient", QtyOf(14), false, 0, 0},
		{"zero", 0, false, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, avail, ok := AllocateFIFO(lots, tt.qty)
			if ok != tt.ok || TotalCost(got) != tt.cost || len(got) != tt.parts {
				t.Fatalf("got %+v ok=%v cost=%d", got, ok, TotalCost(got))
			}
			if avail != QtyOf(13) {
				t.Errorf("available = %d", avail)
			}
		})
	}
}

func TestAllocateFIFOFractional(t *testing.T) {
	// смазка: 1 г по 8 ₽ и 100 г по 9 ₽ → 2.5 г = 1×8 + 1.5×9 = 21.5 ₽
	lots := []Lot{{ID: 1, QtyLeft: QtyOf(1), UnitCost: 800}, {ID: 2, QtyLeft: QtyOf(100), UnitCost: 900}}
	got, _, ok := AllocateFIFO(lots, 2500)
	if !ok || TotalCost(got) != 2150 {
		t.Fatalf("got %+v cost %d", got, TotalCost(got))
	}
}
