package assets

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/upload"
)

const (
	importMaxBytes = 2 << 20
	importMaxRows  = 5000
)

// ImportError is one rejected CSV row.
type ImportError struct {
	Row     int    `json:"row"`
	Tag     string `json:"asset_tag,omitempty"`
	Message string `json:"message"`
}

// ImportSummary is the result of a CSV import.
type ImportSummary struct {
	Total   int           `json:"total"`
	Created int           `json:"created"`
	Skipped int           `json:"skipped"`
	Errors  []ImportError `json:"errors"`
}

// currencyExponent returns the number of minor unit digits. Happy People currencies all use 2.
func currencyExponent(cur string) int {
	switch cur {
	case "JPY", "KRW", "UGX", "RWF", "XOF", "XAF":
		return 0
	case "KWD", "BHD", "OMR", "TND":
		return 3
	}
	return 2
}

// ParseMinor converts a decimal string such as "1,250.50" to minor units without floats.
func ParseMinor(s, cur string) (int64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, errors.New("empty amount")
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return 0, errors.New("amount must not be negative")
	}
	exp := currencyExponent(cur)
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > exp {
		if strings.Trim(frac[exp:], "0") != "" {
			return 0, errors.New("too many decimal places")
		}
		frac = frac[:exp]
	}
	for len(frac) < exp {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, errors.New("not a number")
	}
	f := int64(0)
	if frac != "" {
		if f, err = strconv.ParseInt(frac, 10, 64); err != nil {
			return 0, errors.New("not a number")
		}
	}
	scale := int64(math.Pow10(exp))
	if w > (math.MaxInt64-f)/scale || w > 100_000_000_000_000/scale {
		return 0, errors.New("amount too large")
	}
	return w*scale + f, nil
}

// AdminImport handles POST /admin/assets/import (multipart field "file", CSV).
func AdminImport(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	up, err := upload.Read(ctx.Request().Origin(), "file", importMaxBytes, []upload.Kind{upload.CSV})
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	sum, err := importRows(ctx, db, p, sc, up.Data)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "assets.asset.import", ObjectType: "asset", ObjectID: uuid.Nil.String(),
		After: map[string]any{"file": up.OriginalName, "created": sum.Created, "skipped": sum.Skipped, "errors": len(sum.Errors)}})
	return core.Created(ctx, sum)
}

func importRows(ctx contractshttp.Context, db core.DBTX, p *core.Principal, sc core.Scope, data []byte) (*ImportSummary, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, core.ErrValidation(map[string]string{"file": "the CSV has no header row"})
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, need := range []string{"asset_tag", "type"} {
		if _, ok := col[need]; !ok {
			return nil, core.ErrValidation(map[string]string{"file": "missing required column " + need})
		}
	}
	// entity code -> id
	ents := map[string]uuid.UUID{}
	rows, err := db.QueryContext(ctx, `SELECT lower(code), id FROM entities WHERE tenant_id=$1`, p.TenantID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		var c string
		var id uuid.UUID
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		ents[c] = id
	}
	rows.Close()

	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	sum := &ImportSummary{Errors: []ImportError{}}
	var created []uuid.UUID
	rowNo := 1
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		rowNo++
		if err != nil {
			sum.Total++
			sum.Errors = append(sum.Errors, ImportError{Row: rowNo, Message: "malformed CSV row"})
			continue
		}
		if rowNo-1 > importMaxRows {
			return nil, core.ErrValidation(map[string]string{"file": "at most 5000 rows per import"})
		}
		sum.Total++
		tag := get(rec, "asset_tag")
		bad := func(m string) { sum.Errors = append(sum.Errors, ImportError{Row: rowNo, Tag: tag, Message: m}) }
		typ := strings.ToLower(get(rec, "type"))
		cond := strings.ToLower(get(rec, "condition"))
		if cond == "" {
			cond = "new"
		}
		switch {
		case tag == "" || len(tag) > 40:
			bad("asset_tag is required (max 40 characters)")
			continue
		case !inList(AssetTypes, typ):
			bad("type must be one of " + strings.Join(AssetTypes, ", "))
			continue
		case !inList(Conditions, cond):
			bad("condition must be one of " + strings.Join(Conditions, ", "))
			continue
		}
		entity := uuid.Nil
		if code := strings.ToLower(get(rec, "entity")); code != "" {
			id, ok := ents[code]
			if !ok {
				bad("unknown entity code")
				continue
			}
			entity = id
		} else if p.EntityID != nil {
			entity = *p.EntityID
		} else {
			bad("entity is required")
			continue
		}
		if !sc.Allows(uuid.Nil, &entity, false) {
			bad("you cannot manage devices of this entity")
			continue
		}
		cur := strings.ToUpper(get(rec, "purchase_currency"))
		var cost *int64
		if c := get(rec, "purchase_cost"); c != "" {
			if cur == "" || !currencyRe.MatchString(cur) {
				bad("purchase_currency is required with purchase_cost")
				continue
			}
			m, err := ParseMinor(c, cur)
			if err != nil {
				bad("purchase_cost: " + err.Error())
				continue
			}
			cost = &m
		} else if cur != "" {
			bad("purchase_cost is required with purchase_currency")
			continue
		}
		pd, wd, verr := validateMoneyDates(cost, cur, get(rec, "purchase_date"), get(rec, "warranty_end"))
		if verr != nil {
			bad("invalid purchase_date or warranty_end (use YYYY-MM-DD)")
			continue
		}
		if len(get(rec, "make")) > 80 || len(get(rec, "model")) > 120 || len(get(rec, "serial")) > 80 || len(get(rec, "location")) > 100 || len(get(rec, "supplier")) > 120 {
			bad("a text field is too long")
			continue
		}
		var id uuid.UUID
		err = db.QueryRowContext(ctx, `INSERT INTO assets (tenant_id, entity_id, asset_tag, type, make, model, serial, condition, location, supplier,
			purchase_date, purchase_cost_minor, purchase_currency, warranty_end, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) ON CONFLICT DO NOTHING RETURNING id`,
			p.TenantID, entity, tag, typ, get(rec, "make"), get(rec, "model"), nullStr(get(rec, "serial")), cond, get(rec, "location"), get(rec, "supplier"),
			pd, cost, nullStr(cur), wd, get(rec, "notes"), p.UserID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			sum.Skipped++
			bad("a device with this asset tag or serial already exists")
			continue
		}
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		created = append(created, id)
	}
	sum.Created = len(created)
	if len(created) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO asset_events (tenant_id, asset_id, kind, actor_user_id, detail)
			SELECT $1, x, 'imported', $3, '{}'::jsonb FROM unnest($2::uuid[]) AS x`, p.TenantID, uuidList(created), p.UserID); err != nil {
			return nil, core.ErrInternal(err)
		}
	}
	return sum, nil
}

func uuidList(ids []uuid.UUID) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(id.String())
	}
	sb.WriteByte('}')
	return sb.String()
}
