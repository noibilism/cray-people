package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

var idemKeyRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`)

const idemTTL = 24 * time.Hour

// idemSealLabel binds a sealed response to this purpose and tenant (the AAD of the field-encryption envelope).
const idemSealLabel = "core.idempotency.response"

type idemState struct {
	tenant uuid.UUID
	scope  string
	key    string
}

func (i *idemState) store(ctx context.Context, status int, body []byte, ctype string) error {
	if status >= 400 {
		return nil // the transaction rolls back, freeing the key
	}
	// SEC2-002: replies carry one-time secrets (webhook signing secrets, revealed bank numbers, signed download links,
	// invite links), so the stored copy is sealed with the tenant key. A database read no longer shows them.
	sealed, err := Svc().Crypto.Encrypt(i.tenant, idemSealLabel, body)
	if err != nil {
		return err
	}
	_, err = DBFor(ctx).ExecContext(ctx, `UPDATE idempotency_keys SET status='completed', response_status=$4, response_type=$5, response_body=$6
		WHERE tenant_id=$1 AND scope=$2 AND key=$3`, i.tenant, i.scope, i.key, status, ctype, []byte(sealed))
	return err
}

type idemMiddleware struct{ required bool }

// Idempotent makes a POST/PUT/PATCH/DELETE route safe to retry with an
// Idempotency-Key header: the first call runs, later calls with the same key and
// identical body replay the stored response (header Idempotent-Replayed: true);
// the same key with a different body is a conflict. Place it after RequireAuth.
// required=true rejects requests without the header (money moving, provisioning).
func Idempotent(required bool) contractshttp.Middleware { return &idemMiddleware{required} }

func (m *idemMiddleware) Signature() string {
	if m.required {
		return "core:idempotent:required"
	}
	return "core:idempotent"
}

func (m *idemMiddleware) Handle(ctx contractshttp.Context) {
	r := ctx.Request().Origin()
	if !isUnsafeMethod(r.Method) {
		ctx.Request().Next()
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		if m.required {
			Abort(ctx, ErrBadRequest("Idempotency-Key header is required"))
			return
		}
		ctx.Request().Next()
		return
	}
	if !idemKeyRe.MatchString(key) {
		Abort(ctx, ErrBadRequest("Idempotency-Key must be 8-128 characters of letters, digits, . _ : -"))
		return
	}
	st := stateFrom(ctx)
	if st == nil || st.TenantID == uuid.Nil || st.Principal == nil {
		Abort(ctx, ErrUnauthenticated(""))
		return
	}
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, MaxJSONBytes+1<<20))
		if err != nil {
			Abort(ctx, ErrBadRequest("Could not read request body"))
			return
		}
		body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	sum := sha256.Sum256(append([]byte(r.Method+" "+r.URL.RequestURI()+"\n"), body...)) // the query string is part of the request
	reqHash := hex.EncodeToString(sum[:])
	scope := r.Method + " " + ctx.Request().OriginPath() + " u:" + st.Principal.UserID.String()
	db := DBFor(ctx)
	res, err := db.ExecContext(ctx, `INSERT INTO idempotency_keys (tenant_id, scope, key, request_hash, expires_at) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, scope, key) DO NOTHING`, st.TenantID, scope, key, reqHash, time.Now().Add(idemTTL))
	if err != nil {
		Abort(ctx, ErrInternal(err))
		return
	}
	if n, _ := res.RowsAffected(); n == 1 {
		st.idem = &idemState{tenant: st.TenantID, scope: scope, key: key}
		ctx.Request().Next()
		return
	}
	var (
		prevHash, status string
		rs               sql.NullInt64
		rt               sql.NullString
		rb               []byte
		exp              time.Time
	)
	err = db.QueryRowContext(ctx, `SELECT request_hash, status, response_status, response_type, response_body, expires_at FROM idempotency_keys
		WHERE tenant_id=$1 AND scope=$2 AND key=$3`, st.TenantID, scope, key).Scan(&prevHash, &status, &rs, &rt, &rb, &exp)
	if err != nil {
		Abort(ctx, ErrInternal(err))
		return
	}
	if time.Now().After(exp) {
		_, _ = db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE tenant_id=$1 AND scope=$2 AND key=$3`, st.TenantID, scope, key)
		Abort(ctx, ErrConflict("Idempotency key expired, retry with a new key"))
		return
	}
	if !ConstantTimeEqual(prevHash, reqHash) {
		Abort(ctx, newErr(http.StatusUnprocessableEntity, CodeConflict, "Idempotency-Key was already used with a different request"))
		return
	}
	if status != "completed" || !rs.Valid {
		Abort(ctx, ErrConflict("A request with this Idempotency-Key is still in progress"))
		return
	}
	plain, derr := Svc().Crypto.Decrypt(st.TenantID, idemSealLabel, string(rb))
	if derr != nil {
		Abort(ctx, ErrInternal(derr))
		return
	}
	rp := &Reply{ctx: ctx, status: int(rs.Int64), body: plain, contentType: rt.String, abort: true}
	rp.Header("Idempotent-Replayed", "true")
	_ = rp.Render()
}

// PurgeExpiredIdempotency deletes expired keys of every tenant (call from a schedule).
func PurgeExpiredIdempotency(ctx context.Context) error {
	var ids []uuid.UUID
	err := WithSystemTx(ctx, func(ctx context.Context, db DBTX) error {
		rows, err := db.QueryContext(ctx, `SELECT id FROM tenants WHERE status <> 'deleted'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := WithTenantTx(ctx, id, func(ctx context.Context, db DBTX) error {
			_, err := db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE expires_at < now()`)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
