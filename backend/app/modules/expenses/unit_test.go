package expenses_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/modules/expenses"
)

func TestFormatMoney(t *testing.T) {
	cases := []struct {
		minor int64
		cur   string
		want  string
	}{
		{250000, "NGN", "2,500.00"}, {0, "NGN", "0.00"}, {-1050, "USD", "-10.50"}, {1500, "JPY", "1,500"}, {123456789, "GBP", "1,234,567.89"},
	}
	for _, c := range cases {
		require.Contains(t, expenses.FormatMoney(c.minor, c.cur), c.want, c.cur)
	}
}

func TestValidCurrency(t *testing.T) {
	for _, c := range []string{"NGN", "USD", "GBP", "EUR"} {
		require.True(t, expenses.ValidCurrency(c), c)
	}
	for _, c := range []string{"", "ngn", "ZZZ", "NG"} {
		require.False(t, expenses.ValidCurrency(c), c)
	}
}
