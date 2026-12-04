// Package payengine is a pure (no DB, no HTTP, no framework) payroll library
// for Happy People: money arithmetic, a rules-as-data calculation engine,
// run-level aggregation, statutory schedules, bank files, payout providers,
// ledger journals and a payslip PDF renderer.
//
// All statutory tables shipped with the package are MOCK: structurally correct
// but simplified, and not legal or tax advice.
package payengine

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"sort"
	"strings"
)

// Sentinel errors returned (wrapped) by Money operations.
var (
	ErrCurrencyMismatch = errors.New("payengine: currency mismatch")
	ErrOverflow         = errors.New("payengine: arithmetic overflow")
	ErrDivideByZero     = errors.New("payengine: division by zero")
	ErrInvalidCurrency  = errors.New("payengine: invalid currency code")
	ErrInvalidAmount    = errors.New("payengine: invalid amount")
)

// Rounding selects how a fractional minor unit is resolved.
//
//	HalfUp   - nearest; ties go away from zero (the default for statutory maths).
//	HalfEven - nearest; ties go to the even minor unit (banker's rounding).
//	Down     - truncate toward zero.
//	Up       - away from zero whenever there is any remainder.
//
// All modes are symmetric around zero (they act on the magnitude).
type Rounding int

const (
	HalfUp Rounding = iota
	HalfEven
	Down
	Up
)

func (r Rounding) String() string {
	switch r {
	case HalfUp:
		return "half_up"
	case HalfEven:
		return "half_even"
	case Down:
		return "down"
	case Up:
		return "up"
	}
	return "unknown"
}

// Money is an integer amount in the currency's minor unit. There are no floats
// anywhere in money paths. The zero value (empty currency) is not valid for
// arithmetic; use Zero or NewMoney.
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// ValidCurrency reports whether c is a 3-letter upper-case ISO-style code.
func ValidCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}

// NewMoney builds a Money, validating the currency code.
func NewMoney(minor int64, currency string) (Money, error) {
	if !ValidCurrency(currency) {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidCurrency, currency)
	}
	return Money{Minor: minor, Currency: currency}, nil
}

// M builds a Money without validation; intended for tests and literals.
func M(minor int64, currency string) Money { return Money{Minor: minor, Currency: currency} }

// Zero returns a zero amount in the given currency.
func Zero(currency string) Money { return Money{Currency: currency} }

func (m Money) IsZero() bool     { return m.Minor == 0 }
func (m Money) IsNegative() bool { return m.Minor < 0 }
func (m Money) IsPositive() bool { return m.Minor > 0 }

// Sign returns -1, 0 or 1.
func (m Money) Sign() int {
	switch {
	case m.Minor < 0:
		return -1
	case m.Minor > 0:
		return 1
	}
	return 0
}

func (m Money) same(o Money) error {
	if m.Currency != o.Currency {
		return fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.Currency, o.Currency)
	}
	return nil
}

// Add returns m+o or an error on currency mismatch / overflow.
func (m Money) Add(o Money) (Money, error) {
	if err := m.same(o); err != nil {
		return Money{}, err
	}
	s, err := addInt64(m.Minor, o.Minor)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: s, Currency: m.Currency}, nil
}

// Sub returns m-o or an error on currency mismatch / overflow.
func (m Money) Sub(o Money) (Money, error) {
	if err := m.same(o); err != nil {
		return Money{}, err
	}
	if o.Minor == math.MinInt64 {
		return Money{}, ErrOverflow
	}
	s, err := addInt64(m.Minor, -o.Minor)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: s, Currency: m.Currency}, nil
}

// Neg returns -m (errors only for MinInt64).
func (m Money) Neg() (Money, error) {
	if m.Minor == math.MinInt64 {
		return Money{}, ErrOverflow
	}
	return Money{Minor: -m.Minor, Currency: m.Currency}, nil
}

// Abs returns |m|.
func (m Money) Abs() (Money, error) {
	if m.Minor < 0 {
		return m.Neg()
	}
	return m, nil
}

// Cmp compares two amounts of the same currency: -1, 0, 1.
func (m Money) Cmp(o Money) (int, error) {
	if err := m.same(o); err != nil {
		return 0, err
	}
	switch {
	case m.Minor < o.Minor:
		return -1, nil
	case m.Minor > o.Minor:
		return 1, nil
	}
	return 0, nil
}

// MulInt multiplies by an integer with overflow detection.
func (m Money) MulInt(k int64) (Money, error) {
	r, err := mulDiv(m.Minor, k, 1, Down)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: r, Currency: m.Currency}, nil
}

// MulDiv returns m*num/den rounded per mode, using a 128-bit intermediate so
// the product cannot silently overflow.
func (m Money) MulDiv(num, den int64, mode Rounding) (Money, error) {
	r, err := mulDiv(m.Minor, num, den, mode)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: r, Currency: m.Currency}, nil
}

// MulBp returns m * bp / 10000 (basis points: 100 bp = 1%).
func (m Money) MulBp(bp int64, mode Rounding) (Money, error) {
	return m.MulDiv(bp, 10000, mode)
}

// Allocate splits m across the given non-negative weights using the
// largest-remainder method. The parts always sum exactly to m. Ties in the
// remainder go to the lowest index.
func (m Money) Allocate(weights []int64) ([]Money, error) {
	if len(weights) == 0 {
		return nil, fmt.Errorf("%w: no weights", ErrInvalidAmount)
	}
	var sum uint64
	for _, w := range weights {
		if w < 0 {
			return nil, fmt.Errorf("%w: negative weight", ErrInvalidAmount)
		}
		s := sum + uint64(w)
		if s < sum {
			return nil, ErrOverflow
		}
		sum = s
	}
	if sum == 0 {
		return nil, ErrDivideByZero
	}
	neg := m.Minor < 0
	total := absU64(m.Minor)
	type part struct {
		idx  int
		q, r uint64
	}
	parts := make([]part, len(weights))
	var assigned uint64
	for i, w := range weights {
		q, r, err := mulDivU(total, uint64(w), sum) // #nosec G115 -- weights are validated non-negative at the top of the function
		if err != nil {
			return nil, err
		}
		parts[i] = part{i, q, r}
		assigned += q
	}
	left := total - assigned
	order := make([]int, len(parts))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return parts[order[a]].r > parts[order[b]].r })
	for i := uint64(0); i < left; i++ {
		parts[order[i]].q++
	}
	out := make([]Money, len(parts))
	for i, p := range parts {
		v, err := fromMag(p.q, neg)
		if err != nil {
			return nil, err
		}
		out[i] = Money{Minor: v, Currency: m.Currency}
	}
	return out, nil
}

// Sum adds all amounts (which must share a currency). An empty slice yields a
// zero amount in the given currency.
func Sum(currency string, ms ...Money) (Money, error) {
	acc := Zero(currency)
	var err error
	for _, m := range ms {
		if acc, err = acc.Add(m); err != nil {
			return Money{}, err
		}
	}
	return acc, nil
}

// Min / Max of two same-currency amounts.
func MinMoney(a, b Money) (Money, error) {
	c, err := a.Cmp(b)
	if err != nil {
		return Money{}, err
	}
	if c <= 0 {
		return a, nil
	}
	return b, nil
}

func MaxMoney(a, b Money) (Money, error) {
	c, err := a.Cmp(b)
	if err != nil {
		return Money{}, err
	}
	if c >= 0 {
		return a, nil
	}
	return b, nil
}

// Exponent returns the number of minor-unit decimal places of a currency.
func Exponent(currency string) int {
	switch currency {
	case "JPY", "KRW", "UGX", "RWF", "XOF", "XAF", "VND", "CLP":
		return 0
	case "KWD", "BHD", "OMR", "JOD", "TND":
		return 3
	}
	return 2
}

// Decimal renders the amount as a plain decimal string without grouping or
// currency, e.g. "-1234.50". Suitable for bank files.
func (m Money) Decimal() string {
	exp := Exponent(m.Currency)
	mag := absU64(m.Minor)
	s := fmt.Sprintf("%d", mag)
	if exp > 0 {
		if len(s) <= exp {
			s = strings.Repeat("0", exp-len(s)+1) + s
		}
		s = s[:len(s)-exp] + "." + s[len(s)-exp:]
	}
	if m.Minor < 0 {
		s = "-" + s
	}
	return s
}

// Format renders "1,234.50" with thousands grouping (no currency code).
func (m Money) Format() string {
	d := m.Decimal()
	sign := ""
	if strings.HasPrefix(d, "-") {
		sign, d = "-", d[1:]
	}
	intPart, frac := d, ""
	if i := strings.IndexByte(d, '.'); i >= 0 {
		intPart, frac = d[:i], d[i:]
	}
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return sign + b.String() + frac
}

// String renders "NGN 1,234.50".
func (m Money) String() string { return m.Currency + " " + m.Format() }

// ParseMoney parses a plain decimal string ("1234.5", "-0.07", "10") into Money
// without ever touching floats. More fractional digits than the currency
// exponent is an error (no silent rounding).
func ParseMoney(s, currency string) (Money, error) {
	if !ValidCurrency(currency) {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidCurrency, currency)
	}
	exp := Exponent(currency)
	orig := s
	neg := false
	if strings.HasPrefix(s, "-") {
		neg, s = true, s[1:]
	}
	if s == "" {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, orig)
	}
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i+1:]
		if frac == "" {
			return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, orig)
		}
	}
	if intPart == "" && frac == "" {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, orig)
	}
	if len(frac) > exp {
		return Money{}, fmt.Errorf("%w: too many decimals in %q", ErrInvalidAmount, orig)
	}
	frac += strings.Repeat("0", exp-len(frac))
	digits := intPart + frac
	if digits == "" {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, orig)
	}
	var mag uint64
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if c < '0' || c > '9' {
			return Money{}, fmt.Errorf("%w: %q", ErrInvalidAmount, orig)
		}
		hi, lo := bits.Mul64(mag, 10)
		if hi != 0 {
			return Money{}, ErrOverflow
		}
		sum, carry := bits.Add64(lo, uint64(c-'0'), 0)
		if carry != 0 {
			return Money{}, ErrOverflow
		}
		mag = sum
	}
	v, err := fromMag(mag, neg)
	if err != nil {
		return Money{}, err
	}
	return Money{Minor: v, Currency: currency}, nil
}

// ---- integer helpers ----

func addInt64(a, b int64) (int64, error) {
	s := a + b
	if (a > 0 && b > 0 && s < 0) || (a < 0 && b < 0 && s >= 0) {
		return 0, ErrOverflow
	}
	return s, nil
}

func absU64(v int64) uint64 {
	if v < 0 {
		return uint64(-(v + 1)) + 1 // #nosec G115 -- v is negative here and v+1 cannot overflow; the negation fits uint64
	}
	return uint64(v)
}

func fromMag(mag uint64, neg bool) (int64, error) {
	if neg {
		if mag > 1<<63 {
			return 0, ErrOverflow
		}
		if mag == 1<<63 {
			return math.MinInt64, nil
		}
		return -int64(mag), nil // #nosec G115 -- magnitude was range-checked against the int64 minimum just above
	}
	if mag > math.MaxInt64 {
		return 0, ErrOverflow
	}
	return int64(mag), nil
}

// mulDivU returns floor(a*b/d) and the remainder using a 128-bit product.
func mulDivU(a, b, d uint64) (q, r uint64, err error) {
	if d == 0 {
		return 0, 0, ErrDivideByZero
	}
	hi, lo := bits.Mul64(a, b)
	if hi >= d {
		return 0, 0, ErrOverflow
	}
	q, r = bits.Div64(hi, lo, d)
	return q, r, nil
}

// mulDiv computes a*num/den rounded per mode with full overflow checking.
func mulDiv(a, num, den int64, mode Rounding) (int64, error) {
	if den == 0 {
		return 0, ErrDivideByZero
	}
	if a == 0 || num == 0 {
		return 0, nil
	}
	neg := (a < 0) != (num < 0) != (den < 0)
	ud := absU64(den)
	q, r, err := mulDivU(absU64(a), absU64(num), ud)
	if err != nil {
		return 0, err
	}
	if r != 0 {
		half := ud - r // distance of the remainder from a full unit
		up := false
		switch mode {
		case HalfUp:
			up = r >= half
		case HalfEven:
			up = r > half || (r == half && q&1 == 1)
		case Up:
			up = true
		case Down:
			up = false
		}
		if up {
			q++
			if q == 0 {
				return 0, ErrOverflow
			}
		}
	}
	return fromMag(q, neg)
}
