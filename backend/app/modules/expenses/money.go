package expenses

import (
	"fmt"
	"strings"
)

// allowedCurrencies is the ISO 4217 set a claim may use (multi-currency per claim).
var allowedCurrencies = map[string]bool{}

func init() {
	for _, c := range strings.Fields(`NGN GHS KES CAD USD GBP EUR ZAR XOF XAF TZS UGX RWF EGP MAD AED SAR INR CNY JPY AUD NZD CHF SEK NOK DKK
		ETB MUR BWP ZMW MWK NAD MZN AOA GMD SLE LRD SCR TND DZD`) {
		allowedCurrencies[c] = true
	}
}

// ValidCurrency reports whether c is a supported ISO currency code.
func ValidCurrency(c string) bool { return allowedCurrencies[c] }

// exponent returns the number of minor unit digits for a currency.
func exponent(c string) int {
	switch c {
	case "JPY", "UGX", "RWF", "XOF", "XAF":
		return 0
	case "TND":
		return 3
	}
	return 2
}

// FormatMoney renders minor units as "NGN 25,000.00" for messages.
func FormatMoney(minor int64, currency string) string {
	exp := exponent(currency)
	neg := minor < 0
	if neg {
		minor = -minor
	}
	pow := int64(1)
	for i := 0; i < exp; i++ {
		pow *= 10
	}
	whole, frac := minor/pow, minor%pow
	ws := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, ch := range ws {
		if i > 0 && (len(ws)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	out := b.String()
	if exp > 0 {
		out += fmt.Sprintf(".%0*d", exp, frac)
	}
	if neg {
		out = "-" + out
	}
	return currency + " " + out
}

const maxAmountMinor = int64(100000000000000)
