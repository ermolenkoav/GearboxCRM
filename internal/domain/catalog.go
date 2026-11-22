package domain

import "strings"

type Manufacturer struct {
	ID   int64
	Name string
}

type DeviceModel struct {
	ID               int64
	ManufacturerID   int64
	ManufacturerName string
	Name             string
}

// Title is "G&G TGM R5S ETU".
func (m DeviceModel) Title() string { return strings.TrimSpace(m.ManufacturerName + " " + m.Name) }

type PartCategory struct {
	Code   string
	NameRU string
	NameEN string
}

func (c PartCategory) Name(locale string) string {
	if locale == "en" {
		return c.NameEN
	}
	return c.NameRU
}

type PartKind string

const (
	KindComponent  PartKind = "component"
	KindConsumable PartKind = "consumable"
)

type Part struct {
	ID               int64
	ManufacturerID   *int64
	ManufacturerName string
	Name             string
	Kind             PartKind
	CategoryCode     *string
	Unit             Unit
	Comment          string
}

func (p Part) Title() string { return strings.TrimSpace(p.ManufacturerName + " " + p.Name) }

func (p *Part) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.Comment = strings.TrimSpace(p.Comment)
	if p.Kind == KindConsumable {
		p.CategoryCode = nil
	}
}

func (p Part) Validate() error {
	fe := FieldErrors{}
	if p.Name == "" {
		fe.Add("name", "err.required")
	}
	if p.Kind != KindComponent && p.Kind != KindConsumable {
		fe.Add("kind", "err.required")
	}
	if p.Kind == KindComponent && (p.CategoryCode == nil || *p.CategoryCode == "") {
		fe.Add("category", "err.required")
	}
	if !p.Unit.Valid() {
		fe.Add("unit", "err.required")
	}
	return fe.Err()
}

// CanMergeInto reports whether a duplicate part may be merged into target: the same
// kind and unit, otherwise stock quantities and installations would lose meaning.
func (p Part) CanMergeInto(target Part) error {
	if p.ID == target.ID {
		return FieldErrors{"into": "err.merge_same"}
	}
	if p.Kind != target.Kind || p.Unit != target.Unit {
		return FieldErrors{"into": "err.merge_incompatible"}
	}
	return nil
}

// SameName compares catalog names the way the unique indexes do (lower(name) in Postgres):
// both sides lower-cased, no other folding — EqualFold would also match e.g. σ/ς or K/K
// that the database treats as different.
func SameName(a, b string) bool {
	return strings.ToLower(a) == strings.ToLower(b) //nolint:staticcheck // SA6005: EqualFold folds more than Postgres lower()
}

// MergeConflictError: merging manufacturers would merge two same-name parts of
// different kind or unit. The admin has to rename or fix one of them first.
type MergeConflictError struct{ PartName string }

func (e *MergeConflictError) Error() string { return "merge conflict: part " + e.PartName }
