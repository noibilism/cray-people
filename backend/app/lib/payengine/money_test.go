package payengine

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func TestMoneyAddSubCmp(t *testing.T) {
	a, b := M(150, "NGN"), M(-50, "NGN")
	s, err := a.Add(b)
	if err != nil || s.Minor != 100 {
		t.Fatalf("add: %v %v", s, err)
	}
	s, err = a.Sub(b)
	if err != nil || s.Minor != 200 {
		t.Fatalf("sub: %v %v", s, err)
	}
	if c, _ := a.Cmp(b); c != 1 {
		t.Fatal("cmp")
	}
	if c, _ := b.Cmp(a); c != -1 {
		t.Fatal("cmp")
	}
	if c, _ := a.Cmp(a); c != 0 {
		t.Fatal("cmp")
	}
	if _, err := a.Add(M(1, "GHS")); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := a.Sub(M(1, "GHS")); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := a.Cmp(M(1, "GHS")); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := MinMoney(a, M(1, "GHS")); err == nil {
		t.Fatal("min mismatch")
	}
	if _, err := MaxMoney(a, M(1, "GHS")); err == nil {
		t.Fatal("max mismatch")
	}
	if m, _ := MinMoney(a, b); m != b {
		t.Fatal("min")
	}
	if m, _ := MaxMoney(a, b); m != a {
		t.Fatal("max")
	}
	if m, _ := MaxMoney(b, a); m != a {
		t.Fatal("max2")
	}
	if m, _ := MinMoney(b, a); m != b {
		t.Fatal("min2")
	}
	if !Zero("NGN").IsZero() || !a.IsPositive() || !b.IsNegative() || a.Sign() != 1 || b.Sign() != -1 || Zero("X").Sign() != 0 {
		t.Fatal("sign helpers")
	}
}

func TestMoneyOverflow(t *testing.T) {
	max, min := M(math.MaxInt64, "USD"), M(math.MinInt64, "USD")
	if _, err := max.Add(M(1, "USD")); !errors.Is(err, ErrOverflow) {
		t.Fatal("add overflow")
	}
	if _, err := min.Add(M(-1, "USD")); !errors.Is(err, ErrOverflow) {
		t.Fatal("neg add overflow")
	}
	if _, err := max.Sub(M(-1, "USD")); !errors.Is(err, ErrOverflow) {
		t.Fatal("sub overflow")
	}
	if _, err := M(0, "USD").Sub(min); !errors.Is(err, ErrOverflow) {
		t.Fatal("sub minint")
	}
	if _, err := min.Neg(); !errors.Is(err, ErrOverflow) {
		t.Fatal("neg minint")
	}
	if _, err := min.Abs(); !errors.Is(err, ErrOverflow) {
		t.Fatal("abs minint")
	}
	if v, err := M(-5, "USD").Abs(); err != nil || v.Minor != 5 {
		t.Fatal("abs")
	}
	if v, err := M(5, "USD").Abs(); err != nil || v.Minor != 5 {
		t.Fatal("abs")
	}
	if _, err := max.MulInt(2); !errors.Is(err, ErrOverflow) {
		t.Fatal("mul overflow")
	}
	if v, err := M(math.MaxInt64/2, "USD").MulInt(2); err != nil || v.Minor != math.MaxInt64-1 {
		t.Fatalf("mul ok: %v %v", v, err)
	}
	if v, err := M(math.MinInt64/2, "USD").MulInt(2); err != nil || v.Minor != math.MinInt64 {
		t.Fatalf("mul minint ok: %v %v", v, err)
	}
	if _, err := max.MulBp(10001, HalfUp); !errors.Is(err, ErrOverflow) {
		t.Fatal("mulbp overflow")
	}
	if _, err := M(1, "USD").MulDiv(1, 0, HalfUp); !errors.Is(err, ErrDivideByZero) {
		t.Fatal("div0")
	}
	// rounding up at the top of the range overflows
	if _, err := mulDiv(math.MaxInt64, 1, 2, HalfUp); err != nil {
		t.Fatalf("max/2 ok: %v", err)
	}
	if _, err := mulDiv(math.MaxInt64, 3, 2, Up); !errors.Is(err, ErrOverflow) {
		t.Fatal("overflow on 128-bit quotient")
	}
	if _, err := mulDiv(math.MinInt64, 1, 1, Up); err != nil {
		t.Fatalf("minint identity: %v", err)
	}
	if _, err := mulDiv(math.MaxInt64, 1, -1, Down); err != nil {
		t.Fatalf("neg den: %v", err)
	}
	if _, err := mulDiv(math.MinInt64, -1, 1, Down); !errors.Is(err, ErrOverflow) {
		t.Fatal("minint * -1 overflows")
	}
	if _, err := Sum("USD", max, M(1, "USD")); !errors.Is(err, ErrOverflow) {
		t.Fatal("sum overflow")
	}
	if _, err := Sum("USD", M(1, "NGN")); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatal("sum mismatch")
	}
	if s, err := Sum("USD"); err != nil || s.Minor != 0 || s.Currency != "USD" {
		t.Fatal("empty sum")
	}
}

func TestRoundingTable(t *testing.T) {
	// value = a*num/den
	cases := []struct {
		name        string
		a, num, den int64
		half, even  int64
		down, up    int64
	}{
		{"exact", 10, 1, 2, 5, 5, 5, 5},
		{"tie .5 odd", 5, 1, 2, 3, 2, 2, 3},  // 2.5
		{"tie .5 even", 7, 1, 2, 4, 4, 3, 4}, // 3.5
		{"below half", 1, 1, 3, 0, 0, 0, 1},  // 0.333
		{"above half", 2, 1, 3, 1, 1, 0, 1},  // 0.667
		{"neg tie odd", -5, 1, 2, -3, -2, -2, -3},
		{"neg tie even", -7, 1, 2, -4, -4, -3, -4},
		{"neg below", -1, 1, 3, 0, 0, 0, -1},
		{"neg above", -2, 1, 3, -1, -1, 0, -1},
		{"neg den", 5, 1, -2, -3, -2, -2, -3},
		{"zero", 0, 7, 3, 0, 0, 0, 0},
		{"bp 7.5%", 100, 750, 10000, 8, 8, 7, 8}, // 7.5
		{"bp 12.5 even", 100, 1250, 10000, 13, 12, 12, 13},
		{"two negatives", -5, -1, 2, 3, 2, 2, 3},
	}
	for _, c := range cases {
		for mode, want := range map[Rounding]int64{HalfUp: c.half, HalfEven: c.even, Down: c.down, Up: c.up} {
			got, err := mulDiv(c.a, c.num, c.den, mode)
			if err != nil || got != want {
				t.Errorf("%s %s: got %d want %d (%v)", c.name, mode, got, want, err)
			}
		}
	}
	if Rounding(9).String() != "unknown" || HalfUp.String() != "half_up" || HalfEven.String() != "half_even" || Down.String() != "down" || Up.String() != "up" {
		t.Fatal("rounding strings")
	}
}

func TestMulBpMoney(t *testing.T) {
	v, err := M(123456, "NGN").MulBp(800, HalfUp) // 8%
	if err != nil || v.Minor != 9876 {            // 9876.48
		t.Fatalf("got %v %v", v, err)
	}
	v, _ = M(123456, "NGN").MulBp(800, Up)
	if v.Minor != 9877 {
		t.Fatalf("up got %v", v)
	}
	v, _ = M(5, "NGN").MulDiv(1, 2, HalfEven)
	if v.Minor != 2 {
		t.Fatalf("banker got %v", v)
	}
}

func TestAllocate(t *testing.T) {
	cases := []struct {
		total   int64
		weights []int64
		want    []int64
	}{
		{100, []int64{1, 1, 1}, []int64{34, 33, 33}},
		{101, []int64{1, 1, 1}, []int64{34, 34, 33}},
		{5, []int64{70, 30}, []int64{4, 1}}, // 3.5 / 1.5 -> equal remainder .5, first index wins
		{-100, []int64{1, 1, 1}, []int64{-34, -33, -33}},
		{0, []int64{3, 4}, []int64{0, 0}},
		{10, []int64{0, 5}, []int64{0, 10}},
		{7, []int64{1}, []int64{7}},
		{math.MinInt64, []int64{1, 1}, []int64{math.MinInt64 / 2, math.MinInt64 / 2}},
	}
	for _, c := range cases {
		got, err := M(c.total, "NGN").Allocate(c.weights)
		if err != nil {
			t.Fatalf("%v: %v", c, err)
		}
		var sum int64
		for i, g := range got {
			sum += g.Minor
			if g.Minor != c.want[i] {
				t.Errorf("total %d weights %v: part %d got %d want %d", c.total, c.weights, i, g.Minor, c.want[i])
			}
		}
		if sum != c.total {
			t.Errorf("sum %d != %d", sum, c.total)
		}
	}
	if _, err := M(1, "X").Allocate(nil); err == nil {
		t.Fatal("no weights")
	}
	if _, err := M(1, "X").Allocate([]int64{-1, 2}); err == nil {
		t.Fatal("negative weight")
	}
	if _, err := M(1, "X").Allocate([]int64{0, 0}); !errors.Is(err, ErrDivideByZero) {
		t.Fatal("zero weights")
	}
	if _, err := M(1, "X").Allocate([]int64{math.MaxInt64, math.MaxInt64, math.MaxInt64}); !errors.Is(err, ErrOverflow) {
		t.Fatal("weight overflow")
	}
}

func TestFormatDecimalParse(t *testing.T) {
	cases := []struct {
		m       Money
		dec, fm string
	}{
		{M(0, "NGN"), "0.00", "0.00"},
		{M(5, "NGN"), "0.05", "0.05"},
		{M(123456789, "NGN"), "1234567.89", "1,234,567.89"},
		{M(-100050, "NGN"), "-1000.50", "-1,000.50"},
		{M(999, "NGN"), "9.99", "9.99"},
		{M(1000, "JPY"), "1000", "1,000"},
		{M(1234567, "KWD"), "1234.567", "1,234.567"},
		{M(math.MinInt64, "NGN"), "-92233720368547758.08", "-92,233,720,368,547,758.08"},
	}
	for _, c := range cases {
		if got := c.m.Decimal(); got != c.dec {
			t.Errorf("decimal %v: %s want %s", c.m, got, c.dec)
		}
		if got := c.m.Format(); got != c.fm {
			t.Errorf("format %v: %s want %s", c.m, got, c.fm)
		}
		back, err := ParseMoney(c.dec, c.m.Currency)
		if err != nil || back != c.m {
			t.Errorf("roundtrip %v: %v %v", c.m, back, err)
		}
	}
	if M(150, "NGN").String() != "NGN 1.50" {
		t.Fatal("string")
	}
	good := map[string]int64{"10": 1000, "10.5": 1050, "0.07": 7, "-0.07": -7, ".5": 50, "007.00": 700}
	for s, want := range good {
		v, err := ParseMoney(s, "NGN")
		if err != nil || v.Minor != want {
			t.Errorf("parse %q: %v %v", s, v, err)
		}
	}
	bad := []string{"", "-", ".", "1.", "1.234", "1,000", "abc", "1e3", "--1", "+1", " 1", "92233720368547758.08", "99999999999999999999999"}
	for _, s := range bad {
		if _, err := ParseMoney(s, "NGN"); err == nil {
			t.Errorf("parse %q should fail", s)
		}
	}
	if _, err := ParseMoney("1", "ngn"); !errors.Is(err, ErrInvalidCurrency) {
		t.Fatal("bad currency")
	}
	if _, err := ParseMoney("1.5", "JPY"); err == nil {
		t.Fatal("JPY has no decimals")
	}
	if _, err := NewMoney(1, "NG"); !errors.Is(err, ErrInvalidCurrency) {
		t.Fatal("new money")
	}
	if m, err := NewMoney(1, "NGN"); err != nil || m.Minor != 1 {
		t.Fatal("new money ok")
	}
	for _, c := range []string{"NGN", "usd", "NG", "NGNN", "N1N", ""} {
		want := c == "NGN"
		if ValidCurrency(c) != want {
			t.Errorf("ValidCurrency(%q)", c)
		}
	}
}

// oracle computes a*num/den rounded with math/big.
func oracle(a, num, den int64, mode Rounding) (*big.Int, bool) {
	if den == 0 {
		return nil, false
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(num))
	d := big.NewInt(den)
	neg := (n.Sign() < 0) != (d.Sign() < 0)
	n.Abs(n)
	d.Abs(d)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Sign() != 0 {
		twice := new(big.Int).Lsh(r, 1)
		c := twice.Cmp(d)
		up := false
		switch mode {
		case HalfUp:
			up = c >= 0
		case HalfEven:
			up = c > 0 || (c == 0 && q.Bit(0) == 1)
		case Up:
			up = true
		}
		if up {
			q.Add(q, big.NewInt(1))
		}
	}
	if neg {
		q.Neg(q)
	}
	return q, true
}

func FuzzMulDiv(f *testing.F) {
	f.Add(int64(100), int64(750), int64(10000), uint8(0))
	f.Add(int64(math.MaxInt64), int64(math.MaxInt64), int64(math.MaxInt64), uint8(1))
	f.Add(int64(math.MinInt64), int64(-1), int64(1), uint8(2))
	f.Add(int64(-5), int64(1), int64(2), uint8(3))
	f.Fuzz(func(t *testing.T, a, num, den int64, m uint8) {
		mode := Rounding(m % 4)
		got, err := mulDiv(a, num, den, mode)
		want, ok := oracle(a, num, den, mode)
		if !ok {
			if !errors.Is(err, ErrDivideByZero) {
				t.Fatalf("want div0, got %v", err)
			}
			return
		}
		if want.IsInt64() {
			if err != nil || got != want.Int64() {
				t.Fatalf("mulDiv(%d,%d,%d,%s)=%d,%v want %s", a, num, den, mode, got, err, want)
			}
		} else if !errors.Is(err, ErrOverflow) {
			t.Fatalf("mulDiv(%d,%d,%d,%s) should overflow (want %s), got %d,%v", a, num, den, mode, want, got, err)
		}
	})
}

func FuzzParseMoney(f *testing.F) {
	f.Add("123.45")
	f.Add("-0.01")
	f.Add("9223372036854775807")
	f.Add("1e5")
	f.Fuzz(func(t *testing.T, s string) {
		m, err := ParseMoney(s, "NGN")
		if err != nil {
			return
		}
		back, err := ParseMoney(m.Decimal(), "NGN")
		if err != nil || back != m {
			t.Fatalf("roundtrip %q -> %v -> %v (%v)", s, m, back, err)
		}
	})
}

func FuzzAllocate(f *testing.F) {
	f.Add(int64(100), int64(1), int64(2), int64(3))
	f.Add(int64(-7), int64(5), int64(0), int64(5))
	f.Fuzz(func(t *testing.T, total, w1, w2, w3 int64) {
		parts, err := M(total, "NGN").Allocate([]int64{w1, w2, w3})
		if err != nil {
			return
		}
		var sum int64
		for _, p := range parts {
			if (total >= 0 && p.Minor < 0) || (total < 0 && p.Minor > 0) {
				t.Fatalf("sign flip: %v", parts)
			}
			sum += p.Minor
		}
		if sum != total {
			t.Fatalf("allocate lost value: %d != %d (%v)", sum, total, parts)
		}
	})
}
