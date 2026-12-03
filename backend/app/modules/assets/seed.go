package assets

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// SeedOrder places the assets seed after people (100) and before content (900).
func (*Module) SeedOrder() int { return 700 }

type seedModel struct {
	typ, make, model string
	usd              int
}

var seedModels = []seedModel{
	{"laptop", "Dell", "Latitude 5440", 1150}, {"laptop", "HP", "EliteBook 840 G10", 1350}, {"laptop", "Lenovo", "ThinkPad T14 Gen 4", 1250},
	{"laptop", "Apple", "MacBook Pro 14 M3", 2200}, {"laptop", "Apple", "MacBook Air 13 M2", 1300},
	{"phone", "Samsung", "Galaxy A54", 380}, {"phone", "Apple", "iPhone 14", 820}, {"phone", "Tecno", "Camon 20 Pro", 260},
	{"monitor", "Dell", "P2422H 24in", 210}, {"monitor", "LG", "27UK850 4K", 390},
	{"tablet", "Apple", "iPad 10th gen", 480}, {"tablet", "Samsung", "Galaxy Tab S9", 720},
	{"hardware_key", "Yubico", "YubiKey 5C NFC", 55}, {"peripheral", "Logitech", "MX Keys and MX Master 3S", 190},
}

var seedFX = map[string]float64{"NGN": 1550, "KES": 129, "GHS": 15.5, "CAD": 1.37, "GBP": 0.79, "USD": 1}
var typeCode = map[string]string{"laptop": "LAP", "phone": "PHN", "monitor": "MON", "tablet": "TAB", "hardware_key": "KEY", "peripheral": "PER", "desktop": "DSK"}
var seedSuppliers = []string{"Computer Warehouse Group", "Slot Systems", "Jumia Business", "Dell Technologies", "Apple Authorised Reseller", "Hipcore"}

type seedDevice struct {
	id         uuid.UUID
	entity     uuid.UUID
	entityCode string
	tag, typ   string
	mk, model  string
	serial     string
	status     string
	condition  string
	location   string
	supplier   string
	purchase   time.Time
	cost       int64
	currency   string
	warranty   time.Time
	holder     *uuid.UUID
	assignedAt *time.Time
	ackAt      *time.Time
	retiredAt  *time.Time
	retireWhy  string
	prevHolder *uuid.UUID
	prevFrom   time.Time
	prevTo     time.Time
}

type seedEmp struct {
	id     uuid.UUID
	entity uuid.UUID
	userID *uuid.UUID
	email  string
	status string
	number string
}

func textArray(vals []string) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('"')
		sb.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v))
		sb.WriteByte('"')
	}
	sb.WriteByte('}')
	return sb.String()
}

func nullableTimes(ts []*time.Time) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		if t == nil {
			out[i] = "NULL"
			continue
		}
		out[i] = t.UTC().Format(time.RFC3339)
	}
	return out
}

// nullArray renders text[] where the literal NULL means SQL NULL.
func nullArray(vals []string) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			sb.WriteByte(',')
		}
		if v == "NULL" {
			sb.WriteString("NULL")
			continue
		}
		sb.WriteByte('"')
		sb.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v))
		sb.WriteByte('"')
	}
	sb.WriteByte('}')
	return sb.String()
}

func idPtrs(ids []*uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		if id == nil {
			out[i] = "NULL"
		} else {
			out[i] = id.String()
		}
	}
	return out
}

// Seed loads demo devices (about 420 for Cray, a handful for Acme), assignments, history, a few
// unreturned devices, an in-progress stocktake and a completed one. Idempotent: skipped when the tenant
// already has devices. Uses batch inserts.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var existing int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM assets WHERE tenant_id=$1`, sc.TenantID).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	total := 420
	if sc.TenantSlug != "cray" {
		total = 14
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte("assets:" + sc.TenantSlug))
	rng := rand.New(rand.NewSource(int64(h.Sum64() & 0x7fffffffffffffff))) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)
	now := time.Now().UTC().Truncate(time.Hour)

	// entities
	type ent struct {
		id       uuid.UUID
		code     string
		currency string
		loc      string
		heads    int
	}
	var ents []ent
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.code, e.currency, coalesce(l.name, e.name), (SELECT count(*) FROM employees p WHERE p.tenant_id=e.tenant_id AND p.entity_id=e.id)
		FROM entities e LEFT JOIN locations l ON l.tenant_id=e.tenant_id AND l.country=e.country AND l.code = (SELECT min(code) FROM locations x WHERE x.tenant_id=e.tenant_id AND x.country=e.country)
		WHERE e.tenant_id=$1 ORDER BY e.code`, sc.TenantID)
	if err != nil {
		return err
	}
	heads := 0
	for rows.Next() {
		var e ent
		if err := rows.Scan(&e.id, &e.code, &e.currency, &e.loc, &e.heads); err != nil {
			rows.Close()
			return err
		}
		heads += e.heads
		ents = append(ents, e)
	}
	rows.Close()
	if len(ents) == 0 || heads == 0 {
		return nil // people foundation not seeded: nothing to attach devices to
	}
	// employees by entity
	emps := map[uuid.UUID][]seedEmp{}
	byID := map[uuid.UUID]seedEmp{}
	erows, err := db.QueryContext(ctx, `SELECT e.id, e.entity_id, e.user_id, lower(e.work_email), e.status, e.employee_number FROM employees e WHERE e.tenant_id=$1 ORDER BY e.employee_number`, sc.TenantID)
	if err != nil {
		return err
	}
	for erows.Next() {
		var e seedEmp
		if err := erows.Scan(&e.id, &e.entity, &e.userID, &e.email, &e.status, &e.number); err != nil {
			erows.Close()
			return err
		}
		emps[e.entity] = append(emps[e.entity], e)
		byID[e.id] = e
	}
	erows.Close()

	var devs []*seedDevice
	seq := map[string]int{}
	remaining := total
	for ei, e := range ents {
		n := total * e.heads / heads
		if ei == len(ents)-1 {
			n = remaining
		}
		if n > remaining {
			n = remaining
		}
		remaining -= n
		pool := emps[e.id]
		cursor := 0 // next employee without a laptop
		for i := 0; i < n; i++ {
			// first pass: a laptop for most employees; then a mix
			var m seedModel
			switch {
			case i < n*55/100:
				m = seedModels[rng.Intn(5)]
			default:
				m = seedModels[5+rng.Intn(len(seedModels)-5)]
			}
			d := &seedDevice{id: uuid.New(), entity: e.id, entityCode: e.code, typ: m.typ, mk: m.make, model: m.model, location: e.loc}
			seq[e.code]++
			d.tag = fmt.Sprintf("%s-%s-%05d", e.code, typeCode[m.typ], seq[e.code])
			d.serial = fmt.Sprintf("%s%07X", strings.ToUpper(m.make[:2]), rng.Intn(0xFFFFFFF))
			ageDays := 30 + rng.Intn(1000)
			d.purchase = now.AddDate(0, 0, -ageDays)
			d.warranty = d.purchase.AddDate(2+rng.Intn(2), 0, 0)
			d.currency = e.currency
			fx, ok := seedFX[e.currency]
			if !ok {
				fx = 1
			}
			d.cost = int64(float64(m.usd)*fx*(0.92+rng.Float64()*0.16)) * 100
			d.supplier = seedSuppliers[rng.Intn(len(seedSuppliers))]
			switch {
			case ageDays < 120:
				d.condition = "new"
			case ageDays < 500:
				d.condition = "good"
			case ageDays < 800:
				d.condition = "fair"
			default:
				d.condition = "poor"
			}
			roll := rng.Intn(100)
			switch {
			case roll < 72 && len(pool) > 0:
				// assign: laptops walk the staff list so nobody gets two, others pick random holders
				var holder seedEmp
				if m.typ == "laptop" {
					holder = pool[cursor%len(pool)]
					cursor++
				} else {
					holder = pool[rng.Intn(len(pool))]
				}
				if holder.status == "terminated" {
					holder = pool[rng.Intn(len(pool))]
				}
				hid := holder.id
				at := now.AddDate(0, 0, -(1 + rng.Intn(ageDays)))
				if at.Before(d.purchase) {
					at = d.purchase.AddDate(0, 0, 2)
				}
				d.status, d.holder, d.assignedAt = StAssigned, &hid, &at
				if rng.Intn(100) < 88 || now.Sub(at) > 14*24*time.Hour {
					ack := at.Add(time.Duration(2+rng.Intn(40)) * time.Hour)
					d.ackAt = &ack
				}
			case roll < 90:
				d.status = StInStock
			case roll < 95:
				d.status = StRepair
				d.condition = "damaged"
			case roll < 98:
				d.status = StRetired
				t := now.AddDate(0, 0, -(5 + rng.Intn(200)))
				d.retiredAt, d.retireWhy = &t, "End of life"
				d.condition = "poor"
			default:
				d.status = StLost
			}
			// about one device in six has a closed earlier assignment in its history
			if len(pool) > 3 && rng.Intn(6) == 0 && d.status != StAssigned {
				p := pool[rng.Intn(len(pool))]
				pid := p.id
				d.prevHolder = &pid
				d.prevFrom = d.purchase.AddDate(0, 0, 3)
				d.prevTo = d.prevFrom.AddDate(0, 0, 60+rng.Intn(300))
				if d.prevTo.After(now) {
					d.prevTo = now.AddDate(0, 0, -1)
				}
			}
			devs = append(devs, d)
		}
	}

	// demo personas get a laptop (acknowledged); Tunde also has a monitor waiting for acknowledgement
	for _, e := range ents {
		for _, p := range emps[e.id] {
			if p.userID == nil {
				continue
			}
			has := false
			for _, d := range devs {
				if d.holder != nil && *d.holder == p.id && d.typ == "laptop" {
					has = true
					if d.ackAt == nil {
						ack := d.assignedAt.Add(3 * time.Hour)
						d.ackAt = &ack
					}
					break
				}
			}
			if !has {
				for _, d := range devs {
					if d.entity == e.id && d.typ == "laptop" && d.status == StInStock {
						hid := p.id
						at := now.AddDate(0, 0, -45)
						ack := at.Add(5 * time.Hour)
						d.status, d.holder, d.assignedAt, d.ackAt, d.prevHolder = StAssigned, &hid, &at, &ack, nil
						break
					}
				}
			}
			if p.email == "tunde.bello@cray.test" {
				for _, d := range devs {
					if d.entity == e.id && d.typ == "monitor" && d.status == StInStock {
						hid := p.id
						at := now.AddDate(0, 0, -2)
						d.status, d.holder, d.assignedAt, d.ackAt, d.prevHolder = StAssigned, &hid, &at, nil, nil
						break
					}
				}
			}
		}
	}

	// bulk insert devices
	const chunk = 200
	for start := 0; start < len(devs); start += chunk {
		end := start + chunk
		if end > len(devs) {
			end = len(devs)
		}
		part := devs[start:end]
		var ids, entities, tags, types, makes, models, serials, statuses, conds, locs, suppliers, pdates, wdates, currencies, costs, holders, assigned, acks, retired, whys, created []string
		var holderPtrs []*uuid.UUID
		var assignedT, ackT, retiredT []*time.Time
		for _, d := range part {
			ids = append(ids, d.id.String())
			entities = append(entities, d.entity.String())
			tags = append(tags, d.tag)
			types = append(types, d.typ)
			makes = append(makes, d.mk)
			models = append(models, d.model)
			serials = append(serials, d.serial)
			statuses = append(statuses, d.status)
			conds = append(conds, d.condition)
			locs = append(locs, d.location)
			suppliers = append(suppliers, d.supplier)
			pdates = append(pdates, d.purchase.Format("2006-01-02"))
			wdates = append(wdates, d.warranty.Format("2006-01-02"))
			currencies = append(currencies, d.currency)
			costs = append(costs, fmt.Sprint(d.cost))
			whys = append(whys, d.retireWhy)
			created = append(created, d.purchase.Add(9*time.Hour).Format(time.RFC3339))
			holderPtrs = append(holderPtrs, d.holder)
			assignedT = append(assignedT, d.assignedAt)
			ackT = append(ackT, d.ackAt)
			retiredT = append(retiredT, d.retiredAt)
		}
		holders, assigned, acks, retired = idPtrs(holderPtrs), nullableTimes(assignedT), nullableTimes(ackT), nullableTimes(retiredT)
		if _, err := db.ExecContext(ctx, `INSERT INTO assets (id, tenant_id, entity_id, asset_tag, type, make, model, serial, status, condition, location, supplier,
				purchase_date, purchase_cost_minor, purchase_currency, warranty_end, assigned_employee_id, assigned_at, ack_at, retired_at, retire_reason, created_at, updated_at)
			SELECT x.id::uuid, $1, x.ent::uuid, x.tag, x.typ, x.mk, x.model, x.serial, x.st, x.cond, x.loc, x.sup, x.pd::date, x.cost::bigint, x.cur, x.wd::date,
				x.holder::uuid, x.at::timestamptz, x.ack::timestamptz, x.ret::timestamptz, NULLIF(x.why,''), x.cr::timestamptz, x.cr::timestamptz
			FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::text[], $10::text[], $11::text[], $12::text[], $13::text[],
				$14::text[], $15::text[], $16::text[], $17::text[], $18::text[], $19::text[], $20::text[], $21::text[], $22::text[])
				AS x(id, ent, tag, typ, mk, model, serial, st, cond, loc, sup, pd, cost, cur, wd, holder, at, ack, ret, why, cr)`,
			sc.TenantID, textArray(ids), textArray(entities), textArray(tags), textArray(types), textArray(makes), textArray(models), textArray(serials), textArray(statuses),
			textArray(conds), textArray(locs), textArray(suppliers), textArray(pdates), textArray(costs), textArray(currencies), textArray(wdates),
			nullArray(holders), nullArray(assigned), nullArray(acks), nullArray(retired), textArray(whys), textArray(created)); err != nil {
			return fmt.Errorf("seed assets: %w", err)
		}
	}

	// assignments (current + closed earlier ones) and the history ledger
	var aAsset, aEmp, aFrom, aAck, aTo []string
	var eAsset, eKind, eEmp, eAt []string
	addEvent := func(asset uuid.UUID, kind string, emp *uuid.UUID, at time.Time) {
		eAsset = append(eAsset, asset.String())
		eKind = append(eKind, kind)
		if emp == nil {
			eEmp = append(eEmp, "NULL")
		} else {
			eEmp = append(eEmp, emp.String())
		}
		eAt = append(eAt, at.UTC().Format(time.RFC3339))
	}
	for _, d := range devs {
		addEvent(d.id, "created", nil, d.purchase.Add(9*time.Hour))
		if d.prevHolder != nil {
			aAsset, aEmp = append(aAsset, d.id.String()), append(aEmp, d.prevHolder.String())
			aFrom, aAck, aTo = append(aFrom, d.prevFrom.Format(time.RFC3339)), append(aAck, d.prevFrom.Add(4*time.Hour).Format(time.RFC3339)), append(aTo, d.prevTo.Format(time.RFC3339))
			addEvent(d.id, "assigned", d.prevHolder, d.prevFrom)
			addEvent(d.id, "returned", d.prevHolder, d.prevTo)
		}
		if d.holder != nil {
			aAsset, aEmp = append(aAsset, d.id.String()), append(aEmp, d.holder.String())
			aFrom = append(aFrom, d.assignedAt.Format(time.RFC3339))
			if d.ackAt != nil {
				aAck = append(aAck, d.ackAt.Format(time.RFC3339))
			} else {
				aAck = append(aAck, "NULL")
			}
			aTo = append(aTo, "NULL")
			addEvent(d.id, "assigned", d.holder, *d.assignedAt)
			if d.ackAt != nil {
				addEvent(d.id, "acknowledged", d.holder, *d.ackAt)
			}
		}
		switch d.status {
		case StRepair:
			addEvent(d.id, "repair", nil, now.AddDate(0, 0, -(1+rng.Intn(30))))
		case StRetired:
			addEvent(d.id, "retired", nil, *d.retiredAt)
		case StLost:
			addEvent(d.id, "lost", nil, now.AddDate(0, 0, -(10+rng.Intn(90))))
		}
	}
	if len(aAsset) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO asset_assignments (tenant_id, asset_id, employee_id, assigned_at, acknowledged_at, returned_at, return_condition)
			SELECT $1, a::uuid, e::uuid, f::timestamptz, k::timestamptz, t::timestamptz, CASE WHEN t IS NULL THEN NULL ELSE 'good' END
			FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS x(a, e, f, k, t)`,
			sc.TenantID, textArray(aAsset), textArray(aEmp), textArray(aFrom), nullArray(aAck), nullArray(aTo)); err != nil {
			return fmt.Errorf("seed assignments: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO asset_events (tenant_id, asset_id, kind, employee_id, created_at)
		SELECT $1, a::uuid, k, e::uuid, t::timestamptz FROM unnest($2::text[], $3::text[], $4::text[], $5::text[]) AS x(a, k, e, t)`,
		sc.TenantID, textArray(eAsset), textArray(eKind), nullArray(eEmp), textArray(eAt)); err != nil {
		return fmt.Errorf("seed history: %w", err)
	}

	// leavers that still hold devices: recovery cases opened as the employee.terminated event would
	if sc.TenantSlug == "cray" {
		picked := map[uuid.UUID]bool{}
		for _, d := range devs {
			if len(picked) >= 6 {
				break
			}
			if d.holder == nil || picked[*d.holder] || byID[*d.holder].userID != nil {
				continue
			}
			picked[*d.holder] = true
			last := now.AddDate(0, 0, -(4 + len(picked)*5)).Format("2006-01-02")
			if _, err := db.ExecContext(ctx, `INSERT INTO asset_recovery_cases (tenant_id, employee_id, last_day, reason) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
				sc.TenantID, *d.holder, last, []string{"Resignation", "End of contract", "Resignation", "Dismissal", "Resignation", "Redundancy"}[len(picked)-1]); err != nil {
				return err
			}
		}
	}

	// stocktakes: one finished (with variance) for the first entity, one in progress for the last
	if sc.TenantSlug == "cray" && len(ents) >= 2 {
		if err := seedStocktake(ctx, db, sc, ents[0].id, "Q3 stocktake "+ents[0].code, "completed", now.AddDate(0, 0, -60), rng); err != nil {
			return err
		}
		if err := seedStocktake(ctx, db, sc, ents[len(ents)-1].id, "Q4 stocktake "+ents[len(ents)-1].code, "in_progress", now.AddDate(0, 0, -2), rng); err != nil {
			return err
		}
	}
	return nil
}

func seedStocktake(ctx context.Context, db core.DBTX, sc core.SeedCtx, entity uuid.UUID, name, status string, started time.Time, rng *rand.Rand) error {
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO stocktakes (tenant_id, entity_id, name, started_at) VALUES ($1,$2,$3,$4) RETURNING id`, sc.TenantID, entity, name, started).Scan(&id); err != nil {
		return err
	}
	// expected = live devices of the entity; scan ~85% (completed) or ~55% (in progress)
	pct := 55
	if status == "completed" {
		pct = 94
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO stocktake_items (tenant_id, stocktake_id, asset_id, asset_tag, expected, scanned, scanned_at)
		SELECT a.tenant_id, $2, a.id, a.asset_tag, true, s.sc, CASE WHEN s.sc THEN $4::timestamptz + (random()*interval '36 hours') END
		FROM assets a, LATERAL (SELECT (abs(hashtext(a.asset_tag || $2::uuid::text)) % 100) < $3 AS sc) s
		WHERE a.tenant_id=$1 AND a.entity_id=$5 AND a.status IN ('in_stock','assigned','repair')`, sc.TenantID, id, pct, started, entity); err != nil {
		return err
	}
	// two devices found that were not on the list: a tag of another entity and a tag nobody registered
	if _, err := db.ExecContext(ctx, `INSERT INTO stocktake_items (tenant_id, stocktake_id, asset_id, asset_tag, expected, scanned, scanned_at)
		SELECT a.tenant_id, $2, a.id, a.asset_tag, false, true, $4::timestamptz FROM assets a
		WHERE a.tenant_id=$1 AND a.entity_id<>$3 AND a.status='in_stock' ORDER BY a.asset_tag LIMIT 1`, sc.TenantID, id, entity, started.Add(2*time.Hour)); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO stocktake_items (tenant_id, stocktake_id, asset_tag, expected, scanned, scanned_at) VALUES ($1,$2,'UNLABELLED-0042',false,true,$3)`,
		sc.TenantID, id, started.Add(3*time.Hour)); err != nil {
		return err
	}
	if status == "completed" {
		if _, err := db.ExecContext(ctx, `UPDATE stocktakes s SET status='completed', completed_at=$3,
			expected_count=c.e, counted_count=c.c, missing_count=c.m, unexpected_count=c.u
			FROM (SELECT count(*) FILTER (WHERE expected) e, count(*) FILTER (WHERE expected AND scanned) c, count(*) FILTER (WHERE expected AND NOT scanned) m, count(*) FILTER (WHERE NOT expected) u
			      FROM stocktake_items WHERE tenant_id=$1 AND stocktake_id=$2) c
			WHERE s.tenant_id=$1 AND s.id=$2`, sc.TenantID, id, started.Add(72*time.Hour)); err != nil {
			return err
		}
	}
	_ = rng
	return nil
}
