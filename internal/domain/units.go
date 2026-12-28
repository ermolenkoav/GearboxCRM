package domain

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// Money is an amount in kopecks (RUB, single currency).
type Money int64

// ParseMoney parses "1234", "1 234,50", "1234.5" (rubles) into kopecks.
func ParseMoney(s string) (Money, error) {
	v, err := parseFixed(s, 2)
	return Money(v), err
}

// Mul multiplies a unit price by a quantity, rounding half away from zero.
func (m Money) Mul(q Qty) Money { return Money(roundDiv(int64(m)*int64(q), QtyScale)) }

// Qty is a quantity in thousandths of a unit (pcs, g, ml, cm).
type Qty int64

const QtyScale = 1000

func QtyOf(units int64) Qty { return Qty(units * QtyScale) }

func ParseQty(s string) (Qty, error) {
	v, err := parseFixed(s, 3)
	return Qty(v), err
}

var errNumber = errors.New("invalid number")

// parseFixed parses a decimal with '.' or ',' separator and optional spaces as
// group separators into an integer scaled by 10^scale.
func parseFixed(s string, scale int) (int64, error) {
	s = strings.NewReplacer(" ", "", " ", "", " ", "", ",", ".").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, errNumber
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" {
		intPart = "0"
	}
	if len(frac) > scale || strings.ContainsAny(frac, ".-+") {
		return 0, errNumber
	}
	frac += strings.Repeat("0", scale-len(frac))
	n, err := strconv.ParseInt(intPart+frac, 10, 64)
	if err != nil || strings.ContainsAny(intPart, "+") {
		return 0, errNumber
	}
	if neg {
		n = -n
	}
	return n, nil
}

func roundDiv(a, b int64) int64 {
	if (a < 0) != (b < 0) {
		return -((-a + b/2) / b)
	}
	return (a + b/2) / b
}

// Speed of a BB at the muzzle, stored in m/s.
type Speed float64

const fpsPerMPS = 3.28084

const maxSpeed Speed = 300 // m/s

// Valid is written so that NaN (accepted by ParseFloat) is not valid.
func (s Speed) Valid() bool { return s > 0 && s <= maxSpeed }

// ValidBBMass: grams; NaN is not valid.
func ValidBBMass(g float64) bool { return g > 0 && g <= 1 }

func SpeedFromFPS(fps float64) Speed { return Speed(math.Round(fps/fpsPerMPS*100) / 100) }

func (s Speed) MPS() float64 { return float64(s) }
func (s Speed) FPS() float64 { return math.Round(float64(s) * fpsPerMPS) }

// Joules is the muzzle energy for a BB of massG grams.
func (s Speed) Joules(massG float64) float64 {
	return math.Round(massG/1000*float64(s)*float64(s)/2*100) / 100
}

// Unit of measure of a part.
type Unit string

const (
	UnitPcs Unit = "pcs"
	UnitG   Unit = "g"
	UnitML  Unit = "ml"
	UnitCM  Unit = "cm"
)

var Units = []Unit{UnitPcs, UnitG, UnitML, UnitCM}

func (u Unit) Valid() bool {
	for _, x := range Units {
		if u == x {
			return true
		}
	}
	return false
}

// MulQty multiplies two quantities (e.g. consumables per service × services).
func (q Qty) MulQty(n Qty) Qty { return Qty(roundDiv(int64(q)*int64(n), QtyScale)) }
