package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

const zeroUUID = "00000000-0000-0000-0000-000000000000"

// Realms are the Postgres-visible trust contexts of a transaction (app.realm).
// RLS policies consult them: platform and impersonation sessions can never read
// tables that were protected with enable_tenant_rls(tbl, sensitive => true).
const (
	RealmTenant        = "tenant"
	RealmPlatform      = "platform"
	RealmImpersonation = "impersonation"
	RealmSystem        = "system"
)

// DBTX is the database handle modules use. It is satisfied by *sql.Tx and by the
// lazy per-request handle returned from DBFor. Never keep a DBTX after its request.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	poolMu    sync.RWMutex
	appPool   *sql.DB
	ownerPool *sql.DB
	appCfg    *Config
)

// ErrNoTenantContext is returned when data is touched without a tenant transaction.
var ErrNoTenantContext = errors.New("core: no tenant database context (fail closed)")

func buildDSN(host, port, name, user, pass, ssl string) string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, pass),
		Host:   host + ":" + port,
		Path:   "/" + name,
	}
	q := u.Query()
	q.Set("sslmode", ssl)
	u.RawQuery = q.Encode()
	return u.String()
}

func withRuntimeParams(dsn string, cfg *Config) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("invalid database url: %w", err)
	}
	q := u.Query()
	if q.Get("application_name") == "" {
		q.Set("application_name", "cray-people")
	}
	if cfg.DBStatementTimeout > 0 && q.Get("statement_timeout") == "" {
		q.Set("statement_timeout", fmt.Sprintf("%d", cfg.DBStatementTimeout.Milliseconds()))
	}
	if q.Get("idle_in_transaction_session_timeout") == "" {
		q.Set("idle_in_transaction_session_timeout", "60000")
	}
	if q.Get("lock_timeout") == "" {
		q.Set("lock_timeout", "10000")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// InitDB opens the runtime pool (connections are lazy) and stores the config.
func InitDB(cfg *Config) error {
	dsn, err := withRuntimeParams(cfg.DSN(), cfg)
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(cfg.DBMaxOpen)
	db.SetMaxIdleConns(cfg.DBMaxIdle)
	db.SetConnMaxLifetime(cfg.DBConnMaxLife)
	db.SetConnMaxIdleTime(cfg.DBConnMaxIdle)
	poolMu.Lock()
	old := appPool
	appPool, appCfg = db, cfg
	poolMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

// Pool returns the runtime pool (the non-superuser role).
func Pool() *sql.DB {
	poolMu.RLock()
	defer poolMu.RUnlock()
	return appPool
}

// AppConfig returns the loaded process configuration.
func AppConfig() *Config {
	poolMu.RLock()
	defer poolMu.RUnlock()
	return appCfg
}

func openOwnerPool(cfg *Config) (*sql.DB, error) {
	dsn := cfg.MigrateDSN()
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("application_name", "cray-people-migrate")
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(10 * time.Minute)
	return db, nil
}

// OwnerPool returns the migration/seed pool, opening it on first use.
func OwnerPool() (*sql.DB, error) {
	poolMu.Lock()
	defer poolMu.Unlock()
	if ownerPool != nil {
		return ownerPool, nil
	}
	if appCfg == nil {
		return nil, errors.New("core: InitDB not called")
	}
	db, err := openOwnerPool(appCfg)
	if err != nil {
		return nil, err
	}
	ownerPool = db
	return db, nil
}

// CloseDB closes both pools (graceful shutdown).
func CloseDB() {
	poolMu.Lock()
	defer poolMu.Unlock()
	if appPool != nil {
		_ = appPool.Close()
		appPool = nil
	}
	if ownerPool != nil {
		_ = ownerPool.Close()
		ownerPool = nil
	}
}

// CheckDBRole verifies the runtime role cannot bypass RLS. Fail closed.
func CheckDBRole(ctx context.Context) error {
	var super, bypass bool
	var name string
	err := Pool().QueryRowContext(ctx, `SELECT current_user, r.rolsuper, r.rolbypassrls FROM pg_roles r WHERE r.rolname = current_user`).Scan(&name, &super, &bypass)
	if err != nil {
		return fmt.Errorf("core: cannot inspect database role: %w", err)
	}
	if super || bypass {
		msg := fmt.Sprintf("database role %q is superuser/BYPASSRLS: row level security would not protect tenants", name)
		if cfg := AppConfig(); cfg != nil && cfg.AllowUnsafeDBRole && cfg.IsDev() {
			Log().Warn(msg + " (allowed by ALLOW_UNSAFE_DB_ROLE in dev)")
			return nil
		}
		return errors.New("core: " + msg)
	}
	// SEC-015: in staging and production the runtime role must not own the tables. An owner can disable triggers
	// (the append-only audit log) and ALTER away RLS; the owner connection belongs in DATABASE_MIGRATE_URL only.
	if cfg := AppConfig(); cfg != nil && cfg.IsProd() {
		if owned, err := RoleOwnsTables(ctx, Pool()); err != nil {
			return fmt.Errorf("core: cannot inspect table ownership: %w", err)
		} else if owned > 0 {
			return fmt.Errorf("core: database role %q owns %d tables; run the API as a non-owner role (DATABASE_URL) and set DATABASE_MIGRATE_URL to the owner", name, owned)
		}
	}
	return nil
}

// RoleOwnsTables counts the ordinary tables of the current schema owned by the connected role.
func RoleOwnsTables(ctx context.Context, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace ns ON ns.oid = c.relnamespace
		WHERE c.relkind IN ('r','p') AND ns.nspname = current_schema() AND c.relowner = (SELECT oid FROM pg_roles WHERE rolname = current_user)`).Scan(&n)
	return n, err
}

// TxOptions describes the security context of a transaction.
type TxOptions struct {
	TenantID uuid.UUID
	Realm    string
	ActorID  uuid.UUID
	ReadOnly bool
}

// txState owns one lazily begun transaction with the RLS context applied.
type txState struct {
	mu       sync.Mutex
	opts     TxOptions
	tx       *sql.Tx
	begun    bool
	finished bool
	beginErr error
	base     context.Context
	queries  atomic.Int64 // statements issued, for X-DB-Query-Count in non-production
	// deferred run just before COMMIT, inside the same transaction. The audit chain uses this so its per-tenant
	// advisory lock is held for the insert and the commit only, not for the rest of the handler.
	deferred []func(ctx context.Context, db DBTX) error
	// afterCommit run once, only when the transaction really committed. They must not touch the transaction.
	afterCommit []func()
}

// AfterCommit queues fn to run after the request transaction committed (never on rollback), for side effects that
// cannot be undone such as sending mail. Without a request transaction (nil state) fn is not run and false is returned.
// fn runs in its own goroutine so a slow side effect never delays the response.
func AfterCommit(ctx context.Context, fn func()) bool {
	st := stateFrom(ctx)
	if st == nil || st.tx == nil {
		return false
	}
	st.tx.mu.Lock()
	st.tx.afterCommit = append(st.tx.afterCommit, fn)
	st.tx.mu.Unlock()
	return true
}

// deferToCommit queues fn to run inside the transaction right before it commits. The caller must have begun the
// transaction (ensure) so the hook always has one to run in.
func (t *txState) deferToCommit(fn func(ctx context.Context, db DBTX) error) {
	t.mu.Lock()
	t.deferred = append(t.deferred, fn)
	t.mu.Unlock()
}

func (t *txState) ensure() (*sql.Tx, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return nil, errors.New("core: transaction already finished")
	}
	if t.begun {
		return t.tx, t.beginErr
	}
	t.begun = true
	if t.opts.Realm == "" {
		t.opts.Realm = RealmTenant
	}
	if (t.opts.Realm == RealmTenant || t.opts.Realm == RealmImpersonation) && t.opts.TenantID == uuid.Nil {
		t.beginErr = ErrNoTenantContext
		return nil, t.beginErr
	}
	pool := Pool()
	if pool == nil {
		t.beginErr = errors.New("core: database not initialised")
		return nil, t.beginErr
	}
	// READ COMMITTED is pinned, not inherited from the server default: the audit chain append (audit.go insert) relies on a
	// losing writer seeing the winner's committed row when it re-reads the head after an ON CONFLICT miss. Under
	// REPEATABLE READ it would keep reading its old snapshot and could never recover.
	tx, err := pool.BeginTx(t.base, &sql.TxOptions{ReadOnly: t.opts.ReadOnly, Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.beginErr = err
		return nil, err
	}
	tid := ""
	if t.opts.TenantID != uuid.Nil {
		tid = t.opts.TenantID.String()
	}
	aid := ""
	if t.opts.ActorID != uuid.Nil {
		aid = t.opts.ActorID.String()
	}
	if _, err := tx.ExecContext(t.base, `SELECT set_config('app.tenant_id',$1,true), set_config('app.realm',$2,true), set_config('app.actor_id',$3,true)`, tid, t.opts.Realm, aid); err != nil {
		_ = tx.Rollback()
		t.beginErr = err
		return nil, err
	}
	t.tx = tx
	return tx, nil
}

// finish commits or rolls back. Safe to call more than once.
func (t *txState) finish(commit bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return nil
	}
	t.finished = true
	if t.tx == nil {
		return nil
	}
	if commit {
		for _, fn := range t.deferred {
			if err := fn(t.base, t.tx); err != nil {
				_ = t.tx.Rollback()
				return err
			}
		}
		t.deferred = nil
		if err := t.tx.Commit(); err != nil {
			t.afterCommit = nil
			return err
		}
		if hooks := t.afterCommit; len(hooks) > 0 {
			t.afterCommit = nil
			go func() {
				for _, fn := range hooks {
					func() {
						defer func() { _ = recover() }()
						fn()
					}()
				}
			}()
		}
		return nil
	}
	t.deferred = nil
	t.afterCommit = nil
	return t.tx.Rollback()
}

func (t *txState) open() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tx != nil && !t.finished
}

type lazyDB struct{ t *txState }

// ctxFor returns the context handed to database/sql. It is always the transaction's own
// base context (a plain stdlib context), never the caller's: handlers pass the pooled
// framework request object as ctx, and database/sql keeps reading its Done/Err from a
// background goroutine after the handler has returned and the object was reused.
func (l lazyDB) ctxFor() context.Context {
	if l.t.base != nil {
		return l.t.base
	}
	return context.Background()
}

func (l lazyDB) ExecContext(_ context.Context, q string, args ...any) (sql.Result, error) {
	l.t.queries.Add(1)
	tx, err := l.t.ensure()
	if err != nil {
		return nil, err
	}
	return tx.ExecContext(l.ctxFor(), q, args...)
}

func (l lazyDB) QueryContext(_ context.Context, q string, args ...any) (*sql.Rows, error) {
	l.t.queries.Add(1)
	tx, err := l.t.ensure()
	if err != nil {
		return nil, err
	}
	return tx.QueryContext(l.ctxFor(), q, args...)
}

func (l lazyDB) QueryRowContext(_ context.Context, q string, args ...any) *sql.Row {
	l.t.queries.Add(1)
	tx, err := l.t.ensure()
	if err != nil {
		// A closed-pool handle yields a Row whose Scan returns the error.
		return failedRow(context.Background(), err)
	}
	return tx.QueryRowContext(l.ctxFor(), q, args...)
}

// failedRow produces a *sql.Row that reports err on Scan, by querying a closed handle.
func failedRow(ctx context.Context, err error) *sql.Row {
	db, _ := sql.Open("pgx", "postgres://invalid")
	_ = db.Close()
	_ = err
	return db.QueryRowContext(ctx, "SELECT 1")
}

// failDB is returned by DBFor when there is no tenant context: every call errors.
type failDB struct{}

func (failDB) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, ErrNoTenantContext
}
func (failDB) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, ErrNoTenantContext
}
func (failDB) QueryRowContext(_ context.Context, _ string, _ ...any) *sql.Row {
	return failedRow(context.Background(), ErrNoTenantContext)
}

// DBFor is THE accessor modules use for data. It returns the request's tenant
// scoped transaction (RLS context applied, committed on success, rolled back on
// error). Outside a tenant context every call fails closed.
func DBFor(ctx context.Context) DBTX {
	if st := stateFrom(ctx); st != nil && st.tx != nil {
		return lazyDB{st.tx}
	}
	return failDB{}
}

// WithTx runs fn inside a transaction with the given security context and
// commits if fn returns nil. Use it for jobs, seeding and tests; HTTP handlers
// already run inside the per-request transaction.
func WithTx(ctx context.Context, opts TxOptions, fn func(ctx context.Context, db DBTX) error) (err error) {
	st := newState(ctx)
	if parent := stateFrom(ctx); parent != nil {
		st.RequestID, st.IP, st.UserAgent = parent.RequestID, parent.IP, parent.UserAgent
		st.Principal, st.Platform = parent.Principal, parent.Platform
	}
	st.TenantID = opts.TenantID
	st.Realm = opts.Realm
	// Detach from the caller's context: it may be a pooled framework request object whose
	// Done/Err must never be read by database/sql background goroutines. Keep values and a deadline.
	timeout := 30 * time.Second
	if cfg := AppConfig(); cfg != nil && cfg.RequestTimeout > 0 {
		timeout = cfg.RequestTimeout
	}
	base, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	st.tx = &txState{opts: opts, base: base}
	cctx := context.WithValue(base, stateKey{}, st)
	defer func() {
		if r := recover(); r != nil {
			_ = st.tx.finish(false)
			panic(r)
		}
	}()
	if err = fn(cctx, lazyDB{st.tx}); err != nil {
		_ = st.tx.finish(false)
		return err
	}
	return st.tx.finish(true)
}

// WithTenantTx is WithTx for the normal tenant realm.
func WithTenantTx(ctx context.Context, tenantID uuid.UUID, fn func(ctx context.Context, db DBTX) error) error {
	return WithTx(ctx, TxOptions{TenantID: tenantID, Realm: RealmTenant}, fn)
}

// WithSystemTx runs fn in the system realm (no tenant): for tenant lookup by
// slug, schedulers and platform code. Tenant-owned tables return no rows here.
func WithSystemTx(ctx context.Context, fn func(ctx context.Context, db DBTX) error) error {
	return WithTx(ctx, TxOptions{Realm: RealmSystem}, fn)
}

// IsUniqueViolation reports a Postgres unique_violation (23505).
func IsUniqueViolation(err error) bool { return pgCode(err) == "23505" }

// IsFKViolation reports a foreign_key_violation (23503).
func IsFKViolation(err error) bool { return pgCode(err) == "23503" }

func pgCode(err error) string {
	var pe interface{ SQLState() string }
	if errors.As(err, &pe) {
		return pe.SQLState()
	}
	return ""
}
