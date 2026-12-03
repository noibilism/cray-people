package providers

import (
	"crypto/rand"
	"math/big"
)

func ptr[T any](v T) *T { return &v }

// randomPassword returns a 24 char password meeting common complexity rules.
// It is used only for accounts created suspended with forced reset; it is never
// logged or returned.
func randomPassword() string {
	const (
		lower = "abcdefghijkmnopqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
		sym   = "!@#$%^&*-_=+"
	)
	all := lower + upper + digit + sym
	pick := func(set string) byte {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		return set[n.Int64()]
	}
	b := []byte{pick(lower), pick(upper), pick(digit), pick(sym)}
	for len(b) < 24 {
		b = append(b, pick(all))
	}
	for i := len(b) - 1; i > 0; i-- {
		j, _ := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		b[i], b[j.Int64()] = b[j.Int64()], b[i]
	}
	return string(b)
}
