package payroll

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReferenceDayIsThePayDateOrTodayIfLater(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	now := d("2026-12-04").Add(15 * time.Hour)
	require.Equal(t, d("2026-12-25"), referenceDay(d("2026-12-25"), now), "a future pay date is the reference")
	require.Equal(t, d("2026-12-04"), referenceDay(d("2026-12-04"), now), "pay day today")
	require.Equal(t, d("2026-12-04"), referenceDay(d("2026-11-25"), now), "a pay date that has passed: money moves today")
}

func TestBankStateConstantsMatchTheSchema(t *testing.T) {
	// the line states are stored in a CHECK constrained column and drive the exception codes
	require.ElementsMatch(t, []string{"ok", "prior_in_use", "on_hold", "missing"}, []string{bankOK, bankPriorInUse, bankOnHold, bankMissing})
}
