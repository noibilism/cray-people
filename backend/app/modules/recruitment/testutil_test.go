package recruitment

import (
	"encoding/json"
	"math/rand"
	"strings"
)

func newRand(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }

func jsonUnmarshalStrict(s string, v any) error {
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	return d.Decode(v)
}
