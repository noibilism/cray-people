package recruitment

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

var stageKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)

// ensureStages creates the default pipeline for a tenant that has none. Safe to call repeatedly.
func ensureStages(ctx context.Context, db core.DBTX, tenant uuid.UUID) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM recruitment_stages WHERE tenant_id=$1`, tenant).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	for i, s := range defaultStages {
		if _, err := db.ExecContext(ctx, `INSERT INTO recruitment_stages (tenant_id, key, name, kind, position) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (tenant_id, key) DO NOTHING`,
			tenant, s.Key, s.Name, s.Kind, (i+1)*10); err != nil {
			return err
		}
	}
	return nil
}

// loadStages returns the tenant's stages in pipeline order (all, including inactive).
func loadStages(ctx context.Context, db core.DBTX, tenant uuid.UUID) ([]stage, error) {
	if err := ensureStages(ctx, db, tenant); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, key, name, kind, position, active FROM recruitment_stages WHERE tenant_id=$1 ORDER BY position, key`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []stage{}
	for rows.Next() {
		var s stage
		if err := rows.Scan(&s.ID, &s.Key, &s.Name, &s.Kind, &s.Position, &s.Active); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func stageByKey(ss []stage, key string) (stage, bool) {
	for _, s := range ss {
		if s.Key == key {
			return s, true
		}
	}
	return stage{}, false
}

func firstOfKind(ss []stage, kind string) (stage, bool) {
	for _, s := range ss {
		if s.Kind == kind && s.Active {
			return s, true
		}
	}
	return stage{}, false
}

type stageIn struct {
	Key      string `json:"key" validate:"required,max=30"`
	Name     string `json:"name" validate:"required,max=60"`
	Kind     string `json:"kind" validate:"required,oneof=initial active offer hired rejected"`
	Position *int   `json:"position" validate:"omitempty,min=0,max=1000"`
	Active   *bool  `json:"active"`
}

type stagesReq struct {
	Stages []stageIn `json:"stages" validate:"required,min=3,max=20,dive"`
}

// validateStageSet checks the structural rules of a pipeline.
func validateStageSet(in []stageIn) map[string]string {
	errs := map[string]string{}
	seen := map[string]bool{}
	kinds := map[string]int{}
	for i, s := range in {
		f := fmt.Sprintf("stages[%d]", i)
		if !stageKeyRe.MatchString(s.Key) {
			errs[f+".key"] = "use lowercase letters, digits and underscores (2 to 30 characters)"
		}
		if seen[s.Key] {
			errs[f+".key"] = "is repeated"
		}
		seen[s.Key] = true
		if s.Active == nil || *s.Active {
			kinds[s.Kind]++
		}
	}
	for _, k := range []string{KindInitial, KindHired, KindRejected} {
		if kinds[k] != 1 {
			errs["stages"] = "the pipeline needs exactly one active stage each of kind initial, hired and rejected"
		}
	}
	if kinds[KindOffer] < 1 {
		errs["stages"] = "the pipeline needs at least one active stage of kind offer"
	}
	return errs
}

// AdminStagesGet handles GET /admin/recruitment/stages.
func AdminStagesGet(ctx contractshttp.Context) contractshttp.Response {
	ss, err := loadStages(ctx, dbFor(ctx), core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"stages": ss, "criteria": DefaultCriteria})
}

// AdminStagesPatch handles PATCH /admin/recruitment/stages. The body is the full desired
// pipeline: existing keys are renamed and reordered, new keys are added, omitted keys that
// hold no applications are removed, omitted keys in use are refused.
func AdminStagesPatch(ctx contractshttp.Context) contractshttp.Response {
	var req stagesReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if errs := validateStageSet(req.Stages); len(errs) > 0 {
		return core.Fail(ctx, core.ErrValidation(errs))
	}
	db := dbFor(ctx)
	tenant := core.TenantID(ctx)
	if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 450))`, tenant.String()); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cur, err := loadStages(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	want := map[string]stageIn{}
	for _, s := range req.Stages {
		want[s.Key] = s
	}
	for _, c := range cur {
		w, ok := want[c.Key]
		if ok {
			if w.Kind != c.Kind {
				var used int
				if err := db.QueryRowContext(ctx, `SELECT count(*) FROM applications WHERE tenant_id=$1 AND stage_key=$2`, tenant, c.Key).Scan(&used); err != nil {
					return core.Fail(ctx, core.ErrInternal(err))
				}
				if used > 0 {
					return core.Fail(ctx, core.ErrConflict("A stage that holds applications cannot change kind.").WithDetail("stage", c.Key))
				}
			}
			if w.Active != nil && !*w.Active {
				var used int
				if err := db.QueryRowContext(ctx, `SELECT count(*) FROM applications WHERE tenant_id=$1 AND stage_key=$2`, tenant, c.Key).Scan(&used); err != nil {
					return core.Fail(ctx, core.ErrInternal(err))
				}
				if used > 0 {
					return core.Fail(ctx, core.ErrConflict("A stage that holds applications cannot be switched off. Move them first.").WithDetail("stage", c.Key))
				}
			}
			continue
		}
		var used int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM applications WHERE tenant_id=$1 AND stage_key=$2`, tenant, c.Key).Scan(&used); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if used > 0 {
			return core.Fail(ctx, core.ErrConflict("A stage that holds applications cannot be removed. Move them first.").WithDetail("stage", c.Key))
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM recruitment_stages WHERE tenant_id=$1 AND id=$2`, tenant, c.ID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	for i, s := range req.Stages {
		pos := (i + 1) * 10
		if s.Position != nil {
			pos = *s.Position
		}
		active := true
		if s.Active != nil {
			active = *s.Active
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO recruitment_stages (tenant_id, key, name, kind, position, active) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, key) DO UPDATE SET name=EXCLUDED.name, kind=EXCLUDED.kind, position=EXCLUDED.position, active=EXCLUDED.active`,
			tenant, s.Key, s.Name, s.Kind, pos, active); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	out, err := loadStages(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "recruitment.stages.update", ObjectType: "recruitment_stages", ObjectID: tenant.String(),
		Before: map[string]any{"count": len(cur)}, After: map[string]any{"count": len(out)}})
	return core.OK(ctx, map[string]any{"stages": out, "criteria": DefaultCriteria})
}
