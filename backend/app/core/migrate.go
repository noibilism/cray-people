package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var coreMigrations embed.FS

// CoreMigrations exposes the core migration FS.
func CoreMigrations() fs.FS { return coreMigrations }

const migrationLockKey int64 = 7412203991

// Migration is one SQL file.
type Migration struct {
	Version  int
	Name     string
	Module   string
	SQL      string
	Checksum string
}

func loadMigrations(module string, fsys fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, fmt.Errorf("module %s: %w", module, err)
	}
	rng, ok := moduleRanges[module]
	if !ok {
		return nil, fmt.Errorf("module %q has no migration range", module)
	}
	var out []Migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(e.Name(), "_")
		n, err := strconv.Atoi(prefix)
		if !ok || err != nil || len(prefix) != 3 {
			return nil, fmt.Errorf("migration %s/%s: name must be NNN_<module>_<what>.sql", module, e.Name())
		}
		if n < rng[0] || n > rng[1] {
			return nil, fmt.Errorf("migration %s/%s: version %d outside the %s range %d-%d", module, e.Name(), n, module, rng[0], rng[1])
		}
		b, err := fs.ReadFile(fsys, path.Join("migrations", e.Name()))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		out = append(out, Migration{Version: n, Name: e.Name(), Module: module, SQL: string(b), Checksum: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

// AllMigrations returns core + module migrations in numeric order.
func AllMigrations() ([]Migration, error) {
	all, err := loadMigrations("core", coreMigrations)
	if err != nil {
		return nil, err
	}
	for _, m := range Modules() {
		ms, err := loadMigrations(m.Name(), m.Migrations())
		if err != nil {
			return nil, err
		}
		all = append(all, ms...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Version < all[j].Version })
	for i := 1; i < len(all); i++ {
		if all[i].Version == all[i-1].Version {
			return nil, fmt.Errorf("duplicate migration version %03d: %s and %s", all[i].Version, all[i-1].Name, all[i].Name)
		}
	}
	return all, nil
}

// Migrate applies all pending migrations under a cluster-wide advisory lock so
// concurrent instances cannot race. It then syncs the permission catalogue and
// grants the runtime role access. Safe to run repeatedly.
func Migrate(ctx context.Context) error {
	all, err := AllMigrations()
	if err != nil {
		return err
	}
	db, err := OwnerPool()
	if err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrate: connect: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return fmt.Errorf("migrate: lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLockKey)
	}()
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version integer PRIMARY KEY, name text NOT NULL, module text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return fmt.Errorf("migrate: schema_migrations: %w", err)
	}
	applied := map[int]string{}
	rows, err := conn.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		var c string
		if err := rows.Scan(&v, &c); err != nil {
			rows.Close()
			return err
		}
		applied[v] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range all {
		if sum, ok := applied[m.Version]; ok {
			if sum != m.Checksum {
				return fmt.Errorf("migrate: applied migration %s was modified (never edit an applied file)", m.Name)
			}
			continue
		}
		if err := applyOne(ctx, conn, m); err != nil {
			return fmt.Errorf("migrate: %s: %w", m.Name, err)
		}
		Log().Info("migration applied", "version", m.Version, "name", m.Name)
	}
	if err := syncPermissions(ctx, conn); err != nil {
		return fmt.Errorf("migrate: permissions: %w", err)
	}
	if err := grantAppRole(ctx, conn); err != nil {
		return fmt.Errorf("migrate: grants: %w", err)
	}
	return nil
}

func applyOne(ctx context.Context, conn *sql.Conn, m Migration) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// No parameters: the driver uses the simple protocol, so multi statement files work.
	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, module, checksum) VALUES ($1,$2,$3,$4)`, m.Version, m.Name, m.Module, m.Checksum); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// MigrationVersion returns the highest applied migration (for /readyz).
func MigrationVersion(ctx context.Context) (int, error) {
	var v sql.NullInt64
	if err := Pool().QueryRowContext(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, err
	}
	return int(v.Int64), nil
}

// PendingMigrations counts migrations on disk that are not yet applied.
func PendingMigrations(ctx context.Context) (int, error) {
	all, err := AllMigrations()
	if err != nil {
		return 0, err
	}
	rows, err := Pool().QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	have := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		have[v] = true
	}
	n := 0
	for _, m := range all {
		if !have[m.Version] {
			n++
		}
	}
	return n, rows.Err()
}

func appRoleName() string { return Env("DB_APP_ROLE", "cray_app") }

func grantAppRole(ctx context.Context, conn *sql.Conn) error {
	role := appRoleName()
	var exists bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1 AND rolname <> current_user)`, role).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if pw := os.Getenv("APP_DB_PASSWORD"); pw != "" {
		var stmt string
		if err := conn.QueryRowContext(ctx, `SELECT format('ALTER ROLE %I LOGIN PASSWORD %L', $1::text, $2::text)`, role, pw).Scan(&stmt); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	var qrole string
	if err := conn.QueryRowContext(ctx, `SELECT quote_ident($1::text)`, role).Scan(&qrole); err != nil {
		return err
	}
	stmts := []string{
		"GRANT USAGE ON SCHEMA public TO " + qrole,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + qrole,
		"GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO " + qrole,
		"GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO " + qrole,
		"REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM " + qrole,
		"REVOKE INSERT, UPDATE, DELETE ON permissions FROM " + qrole,
		"REVOKE INSERT, UPDATE, DELETE ON schema_migrations FROM " + qrole,
	}
	for _, s := range stmts {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}
