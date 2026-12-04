package integrations

import "time"

// SetLinkBudget overrides the time one link-existing request may spend on provider lookups; the returned func restores it.
func SetLinkBudget(d time.Duration) func() {
	linkBudgetOverride.Store(int64(d))
	return func() { linkBudgetOverride.Store(0) }
}

// SetLookupSlots overrides the per-tenant limit of concurrent self link lookups; the returned func restores it.
func SetLookupSlots(n int) func() {
	lookupSlotsOverride.Store(int64(n))
	return func() { lookupSlotsOverride.Store(0) }
}

// LinkBudget exposes the production budget calculation.
func LinkBudget() time.Duration { return linkBudget() }

// SetLookupWait overrides how long a self link waits for a lookup slot; the returned func restores it.
func SetLookupWait(d time.Duration) func() {
	lookupWaitOverride.Store(int64(d))
	return func() { lookupWaitOverride.Store(0) }
}
