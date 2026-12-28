// Package domain holds entities, value objects and business rules. Pure Go: no
// database, HTTP or framework imports.
package domain

import (
	"errors"
	"sort"
	"strings"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrForbidden     = errors.New("forbidden")
	ErrConflict      = errors.New("conflict")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrThrottled     = errors.New("too many attempts")
	ErrInvalidStatus = errors.New("invalid status transition")
	ErrFrozen        = errors.New("order is issued or cancelled")
	ErrReplaced      = errors.New("order's component is replaced by another order")
)

// FieldErrors maps a form field to an i18n message key. It is an error so use
// cases can return it directly; the web layer renders it next to the fields.
type FieldErrors map[string]string //nolint:errname // a set of per-field errors, used in ~80 places

func (f FieldErrors) Error() string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	s := "invalid:"
	for _, k := range keys {
		s += " " + k + "=" + f[k]
	}
	return s
}

// Add records the first error for a field.
func (f FieldErrors) Add(field, key string) {
	if _, ok := f[field]; !ok {
		f[field] = key
	}
}

// Err returns nil when there are no errors (so `return fe.Err()` is safe).
func (f FieldErrors) Err() error {
	if len(f) == 0 {
		return nil
	}
	return f
}

// InsufficientStockError reports how much of a part is available.
type InsufficientStockError struct {
	PartID    int64
	PartName  string
	Unit      Unit
	Available Qty
}

func (e *InsufficientStockError) Error() string { return "insufficient stock" }

// Scope identifies the master whose data a use case may touch. Every use case on
// working data takes a Scope; there is no "unscoped" access path.
type Scope struct {
	MasterID int64
}

func trimSpace(s string) string { return strings.TrimSpace(s) }
