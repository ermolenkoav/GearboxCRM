package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type OrderStatus string

const (
	StatusAccepted     OrderStatus = "accepted"
	StatusInProgress   OrderStatus = "in_progress"
	StatusWaitingParts OrderStatus = "waiting_parts"
	StatusReady        OrderStatus = "ready"
	StatusIssued       OrderStatus = "issued"
	StatusCancelled    OrderStatus = "cancelled"
)

// OpenStatuses are shown on the board, in workflow order.
var OpenStatuses = []OrderStatus{StatusAccepted, StatusInProgress, StatusWaitingParts, StatusReady}

var transitions = map[OrderStatus][]OrderStatus{
	StatusAccepted:     {StatusInProgress, StatusWaitingParts, StatusReady, StatusCancelled},
	StatusInProgress:   {StatusWaitingParts, StatusReady, StatusCancelled},
	StatusWaitingParts: {StatusInProgress, StatusReady, StatusCancelled},
	StatusReady:        {StatusInProgress, StatusIssued, StatusCancelled},
	StatusIssued:       {StatusReady}, // reopen
	StatusCancelled:    {},
}

func (s OrderStatus) Next() []OrderStatus { return transitions[s] }

func (s OrderStatus) CanMoveTo(to OrderStatus) bool {
	for _, x := range transitions[s] {
		if x == to {
			return true
		}
	}
	return false
}

// Editable: lines may change only while the order is in work.
func (s OrderStatus) Editable() bool { return s != StatusIssued && s != StatusCancelled }

func (s OrderStatus) Valid() bool { _, ok := transitions[s]; return ok }

type Order struct {
	ID                  int64
	Year                int
	Seq                 int
	ClientID            int64
	Client              Client
	DeviceID            int64
	Device              Device
	Status              OrderStatus
	ReceivedOn          time.Time
	IssuedOn            *time.Time
	Complaint           string
	Notes               string
	SpeedBefore         *Speed
	SpeedAfter          *Speed
	BBMassG             float64
	ShotsSinceLastVisit *int64
	Lines               []Line
	CreatedAt           time.Time
}

// Number is "2026-0042".
func (o Order) Number() string { return FormatOrderNumber(o.Year, o.Seq) }

func FormatOrderNumber(year, seq int) string { return fmt.Sprintf("%d-%04d", year, seq) }

type LineKind string

const (
	LineService   LineKind = "service"
	LineComponent LineKind = "component"
)

type Line struct {
	ID             int64
	Kind           LineKind
	TemplateID     *int64
	PartID         *int64
	ClientSupplied bool
	Name           string
	Qty            Qty
	SalePrice      Money // per unit
	Items          []LineItem
	Replaces       []int64 // installation ids closed on issue
}

type LineItem struct {
	ID       int64
	PartID   int64
	PartName string
	Unit     Unit
	Qty      Qty
	Cost     Money
}

func (l Line) Revenue() Money { return l.SalePrice.Mul(l.Qty) }

func (l Line) Cost() Money {
	var c Money
	for _, it := range l.Items {
		c += it.Cost
	}
	return c
}

type Totals struct {
	Revenue Money
	Cost    Money
}

func (t Totals) Profit() Money { return t.Revenue - t.Cost }

func (o Order) Totals() Totals {
	var t Totals
	for _, l := range o.Lines {
		t.Revenue += l.Revenue()
		t.Cost += l.Cost()
	}
	return t
}

// Intake is the order acceptance form.
type Intake struct {
	ClientID            int64
	NewClient           *Client
	DeviceID            int64
	NewDevice           *Device
	ReceivedOn          time.Time
	Complaint           string
	SpeedBefore         *Speed
	BBMassG             float64
	ShotsSinceLastVisit *int64
}

func (in *Intake) Normalize() {
	in.Complaint = strings.TrimSpace(in.Complaint)
	if in.BBMassG == 0 {
		in.BBMassG = 0.20
	}
}

func (in Intake) Validate() error {
	fe := FieldErrors{}
	if in.ClientID == 0 && in.NewClient == nil {
		fe.Add("client_id", "err.required")
	}
	if in.DeviceID == 0 && in.NewDevice == nil {
		fe.Add("device_id", "err.required")
	}
	if in.ReceivedOn.IsZero() {
		fe.Add("received_on", "err.required")
	}
	if in.BBMassG <= 0 || in.BBMassG > 1 {
		fe.Add("bb_mass_g", "err.bb_mass")
	}
	if in.SpeedBefore != nil && (*in.SpeedBefore <= 0 || *in.SpeedBefore > 300) {
		fe.Add("speed_before", "err.speed")
	}
	if in.ShotsSinceLastVisit != nil && *in.ShotsSinceLastVisit < 0 {
		fe.Add("shots", "err.positive")
	}
	if in.NewClient != nil {
		var cfe FieldErrors
		if errors.As(in.NewClient.Validate(), &cfe) {
			for k, v := range cfe {
				fe.Add("client_"+k, v)
			}
		}
	}
	return fe.Err()
}
