package domain

import "testing"

func TestOrderTotals(t *testing.T) {
	// spec: услуга 2 000 ₽ (себестоимость 150 ₽) и поршень 900 ₽ (себестоимость 500 ₽)
	o := Order{Lines: []Line{
		{Kind: LineService, Qty: QtyOf(1), SalePrice: 200000, Items: []LineItem{{Cost: 10000}, {Cost: 5000}}},
		{Kind: LineComponent, Qty: QtyOf(1), SalePrice: 90000, Items: []LineItem{{Cost: 50000}}},
	}}
	tt := o.Totals()
	if tt.Revenue != 290000 || tt.Cost != 65000 || tt.Profit() != 225000 {
		t.Fatalf("%+v profit %d", tt, tt.Profit())
	}
}

func TestStatusTransitions(t *testing.T) {
	ok := [][2]OrderStatus{{StatusAccepted, StatusInProgress}, {StatusInProgress, StatusWaitingParts},
		{StatusWaitingParts, StatusInProgress}, {StatusReady, StatusIssued}, {StatusIssued, StatusReady},
		{StatusAccepted, StatusCancelled}}
	for _, p := range ok {
		if !p[0].CanMoveTo(p[1]) {
			t.Errorf("%s → %s must be allowed", p[0], p[1])
		}
	}
	bad := [][2]OrderStatus{{StatusAccepted, StatusIssued}, {StatusIssued, StatusCancelled}, {StatusCancelled, StatusAccepted}}
	for _, p := range bad {
		if p[0].CanMoveTo(p[1]) {
			t.Errorf("%s → %s must be denied", p[0], p[1])
		}
	}
	if FormatOrderNumber(2026, 42) != "2026-0042" {
		t.Error("number format")
	}
}
