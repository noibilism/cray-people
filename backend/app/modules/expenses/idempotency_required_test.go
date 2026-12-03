package expenses_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// SEC-003: batch pay moves money and needs an Idempotency-Key.
func TestBatchPayRequiresIdempotencyKey(t *testing.T) {
	fin := testkit.Demo(t, "cray", "ngozi.amadi@cray.test")
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/expenses/batch-pay", Token: fin.Access, Body: map[string]any{"ids": []string{}}})
	require.Equal(t, 400, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "Idempotency-Key")
	r = testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/expenses/batch-pay", Token: fin.Access, Body: map[string]any{"ids": []string{}}, Headers: map[string]string{"Idempotency-Key": "bad key!"}})
	require.Equal(t, 400, r.Status, string(r.Body))
}
