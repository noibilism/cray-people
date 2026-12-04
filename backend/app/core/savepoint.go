package core

import (
	"context"
	"fmt"
)

// Savepoint is a SAVEPOINT that is aware of the deferred-to-commit queue (audit rows). Rolling back to it also drops
// every deferred hook queued since it began, so an audit entry for work that was rolled back is never written.
// Use it instead of raw SAVEPOINT / ROLLBACK TO statements anywhere the rolled back work may have audited.
type Savepoint struct {
	name string
	mark int
	st   *txState
}

// BeginSavepoint issues SAVEPOINT name and records the deferred queue length. name must be a fixed identifier.
func BeginSavepoint(ctx context.Context, db DBTX, name string) (*Savepoint, error) {
	if _, err := db.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return nil, err
	}
	sp := &Savepoint{name: name}
	if st := stateFrom(ctx); st != nil && st.tx != nil {
		sp.st = st.tx
		st.tx.mu.Lock()
		sp.mark = len(st.tx.deferred)
		st.tx.mu.Unlock()
	}
	return sp, nil
}

// Rollback undoes the savepoint's writes and its queued audits, then releases it.
func (s *Savepoint) Rollback(ctx context.Context, db DBTX) error {
	if _, err := db.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+s.name); err != nil {
		return err
	}
	if s.st != nil {
		s.st.mu.Lock()
		if s.mark <= len(s.st.deferred) {
			s.st.deferred = s.st.deferred[:s.mark]
		}
		s.st.mu.Unlock()
	}
	if _, err := db.ExecContext(ctx, "RELEASE SAVEPOINT "+s.name); err != nil {
		return fmt.Errorf("release savepoint %s: %w", s.name, err)
	}
	return nil
}

// Release keeps the savepoint's writes and queued audits.
func (s *Savepoint) Release(ctx context.Context, db DBTX) error {
	_, err := db.ExecContext(ctx, "RELEASE SAVEPOINT "+s.name)
	return err
}
