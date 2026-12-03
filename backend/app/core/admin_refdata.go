package core

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

type fkind int

const (
	kString fkind = iota
	kBool
	kInt
	kUUID
)

type field struct {
	json     string
	col      string
	kind     fkind
	required bool
	max      int
	re       *regexp.Regexp
	upper    bool
	enum     []string
	reMsg    string
}

// refSpec drives the generic CRUD for small reference tables. Column and table
// names come from this static spec only; every value is a bound parameter.
type refSpec struct {
	name   string // singular, used in audit actions
	table  string
	fields []field
	order  string
	search []string // columns searched by ?q=
}

var (
	codeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)
	iso2Re = regexp.MustCompile(`^[A-Za-z]{2}$`)
	iso3Re = regexp.MustCompile(`^[A-Za-z]{3}$`)
)

var refSpecs = map[string]*refSpec{
	"entities": {name: "entity", table: "entities", order: "name, id", search: []string{"name", "code", "legal_name"}, fields: []field{
		{json: "code", col: "code", kind: kString, required: true, max: 40, re: codeRe, reMsg: "must be 1-40 letters, digits, . _ -"},
		{json: "name", col: "name", kind: kString, required: true, max: 120},
		{json: "legal_name", col: "legal_name", kind: kString, max: 200},
		{json: "country", col: "country", kind: kString, required: true, max: 2, re: iso2Re, upper: true, reMsg: "must be a 2 letter country code"},
		{json: "currency", col: "currency", kind: kString, required: true, max: 3, re: iso3Re, upper: true, reMsg: "must be a 3 letter currency code"},
		{json: "timezone", col: "timezone", kind: kString, max: 64},
		{json: "reg_number", col: "reg_number", kind: kString, max: 60},
		{json: "address", col: "address", kind: kString, max: 400},
		{json: "status", col: "status", kind: kString, enum: []string{"active", "inactive"}},
	}},
	"departments": {name: "department", table: "departments", order: "name, id", search: []string{"name", "code"}, fields: []field{
		{json: "code", col: "code", kind: kString, required: true, max: 40, re: codeRe, reMsg: "must be 1-40 letters, digits, . _ -"},
		{json: "name", col: "name", kind: kString, required: true, max: 120},
		{json: "entity_id", col: "entity_id", kind: kUUID},
		{json: "parent_id", col: "parent_id", kind: kUUID},
		{json: "active", col: "active", kind: kBool},
	}},
	"grades": {name: "grade", table: "grades", order: "level, name, id", search: []string{"name", "code"}, fields: []field{
		{json: "code", col: "code", kind: kString, required: true, max: 40, re: codeRe, reMsg: "must be 1-40 letters, digits, . _ -"},
		{json: "name", col: "name", kind: kString, required: true, max: 120},
		{json: "level", col: "level", kind: kInt},
		{json: "active", col: "active", kind: kBool},
	}},
	"locations": {name: "location", table: "locations", order: "name, id", search: []string{"name", "code", "city"}, fields: []field{
		{json: "code", col: "code", kind: kString, required: true, max: 40, re: codeRe, reMsg: "must be 1-40 letters, digits, . _ -"},
		{json: "name", col: "name", kind: kString, required: true, max: 120},
		{json: "entity_id", col: "entity_id", kind: kUUID},
		{json: "address", col: "address", kind: kString, max: 400},
		{json: "city", col: "city", kind: kString, max: 120},
		{json: "country", col: "country", kind: kString, max: 2, re: iso2Re, upper: true, reMsg: "must be a 2 letter country code"},
		{json: "timezone", col: "timezone", kind: kString, max: 64},
		{json: "active", col: "active", kind: kBool},
	}},
	"cost-centres": {name: "cost_centre", table: "cost_centres", order: "code, id", search: []string{"name", "code"}, fields: []field{
		{json: "code", col: "code", kind: kString, required: true, max: 40, re: codeRe, reMsg: "must be 1-40 letters, digits, . _ -"},
		{json: "name", col: "name", kind: kString, required: true, max: 120},
		{json: "entity_id", col: "entity_id", kind: kUUID},
		{json: "active", col: "active", kind: kBool},
	}},
}

func (s *refSpec) selectCols() string {
	cols := []string{"id"}
	for _, f := range s.fields {
		cols = append(cols, f.col)
	}
	cols = append(cols, "created_at", "updated_at")
	return strings.Join(cols, ", ")
}

// decode parses and validates a body strictly against the spec. partial=true is PATCH.
func (s *refSpec) decode(ctx contractshttp.Context, partial bool) (map[string]any, error) {
	var raw map[string]json.RawMessage
	if err := DecodeJSON(ctx, &raw); err != nil {
		return nil, err
	}
	known := map[string]*field{}
	for i := range s.fields {
		known[s.fields[i].json] = &s.fields[i]
	}
	out := map[string]any{}
	errs := map[string]string{}
	for k, rv := range raw {
		f := known[k]
		if f == nil {
			errs[k] = "is not a known field"
			continue
		}
		val, msg := parseField(f, rv)
		if msg != "" {
			errs[k] = msg
			continue
		}
		out[f.col] = val
	}
	if !partial {
		for _, f := range s.fields {
			if _, ok := out[f.col]; !ok && f.required {
				if _, bad := errs[f.json]; !bad {
					errs[f.json] = "is required"
				}
			}
		}
	}
	if partial && len(out) == 0 && len(errs) == 0 {
		errs["body"] = "must contain at least one field"
	}
	if len(errs) > 0 {
		return nil, ErrValidation(errs)
	}
	return out, nil
}

func parseField(f *field, rv json.RawMessage) (any, string) {
	if bytes.Equal(bytes.TrimSpace(rv), []byte("null")) {
		if f.required || f.kind == kBool || f.kind == kInt {
			return nil, "must not be null"
		}
		return nil, ""
	}
	switch f.kind {
	case kString:
		var s string
		if err := json.Unmarshal(rv, &s); err != nil {
			return nil, "must be a string"
		}
		s = strings.TrimSpace(s)
		if f.required && s == "" {
			return nil, "is required"
		}
		if f.max > 0 && len([]rune(s)) > f.max {
			return nil, fmt.Sprintf("must be at most %d characters", f.max)
		}
		if f.upper {
			s = strings.ToUpper(s)
		}
		if f.re != nil && s != "" && !f.re.MatchString(s) {
			return nil, f.reMsg
		}
		if len(f.enum) > 0 {
			ok := false
			for _, e := range f.enum {
				ok = ok || e == s
			}
			if !ok {
				return nil, "must be one of: " + strings.Join(f.enum, ", ")
			}
		}
		if s == "" && !f.required {
			return nil, ""
		}
		return s, ""
	case kBool:
		var b bool
		if err := json.Unmarshal(rv, &b); err != nil {
			return nil, "must be true or false"
		}
		return b, ""
	case kInt:
		var n int
		if err := json.Unmarshal(rv, &n); err != nil || n < -1000000 || n > 1000000 {
			return nil, "must be an integer"
		}
		return n, ""
	case kUUID:
		var s string
		if err := json.Unmarshal(rv, &s); err != nil {
			return nil, "must be a UUID"
		}
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, "must be a UUID"
		}
		return id, ""
	}
	return nil, "invalid"
}

func refRow(s *refSpec, row interface{ Scan(...any) error }) (map[string]any, error) {
	vals := make([]any, len(s.fields)+3)
	ptrs := make([]any, len(vals))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := row.Scan(ptrs...); err != nil {
		return nil, err
	}
	out := map[string]any{}
	out["id"] = asString(vals[0])
	for i, f := range s.fields {
		out[f.json] = normalizeScan(vals[i+1])
	}
	out["created_at"] = vals[len(vals)-2]
	out["updated_at"] = vals[len(vals)-1]
	return out, nil
}

func asString(v any) string {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case string:
		return t
	}
	return fmt.Sprint(v)
}

func normalizeScan(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

// RefList returns the GET handler for a reference table (any admin may read).
func RefList(key string) contractshttp.HandlerFunc {
	s := refSpecs[key]
	return func(ctx contractshttp.Context) contractshttp.Response {
		p := PrincipalFrom(ctx)
		pq, err := ParsePage(ctx)
		if err != nil {
			return Fail(ctx, err)
		}
		page := pq.Page
		if page == 0 {
			page = 1
		}
		args := []any{p.TenantID}
		where := []string{"tenant_id = $1"}
		if q := strings.TrimSpace(ctx.Request().Query("q")); q != "" {
			args = append(args, "%"+escapeLike(q)+"%")
			var ors []string
			for _, c := range s.search {
				ors = append(ors, fmt.Sprintf("%s ILIKE $%d ESCAPE '\\'", c, len(args)))
			}
			where = append(where, "("+strings.Join(ors, " OR ")+")")
		}
		for _, f := range s.fields {
			if f.json == "entity_id" || f.json == "active" || f.json == "status" {
				if v := ctx.Request().Query(f.json); v != "" {
					val, msg := parseQueryField(&f, v)
					if msg != "" {
						return Fail(ctx, ErrValidation(map[string]string{f.json: msg}))
					}
					args = append(args, val)
					where = append(where, fmt.Sprintf("%s = $%d", f.col, len(args)))
				}
			}
		}
		w := strings.Join(where, " AND ")
		var total int64
		if err := DBFor(ctx).QueryRowContext(ctx, "SELECT count(*) FROM "+s.table+" WHERE "+w, args...).Scan(&total); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		args = append(args, pq.Limit, (page-1)*pq.Limit)
		rows, err := DBFor(ctx).QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d", s.selectCols(), s.table, w, s.order, len(args)-1, len(args)), args...)
		if err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			m, err := refRow(s, rows)
			if err != nil {
				return Fail(ctx, ErrInternal(err))
			}
			out = append(out, m)
		}
		if err := rows.Err(); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		return PageReply(ctx, out, PageInfo{Total: Total(total), Page: page, Limit: pq.Limit})
	}
}

func parseQueryField(f *field, v string) (any, string) {
	switch f.kind {
	case kBool:
		switch v {
		case "true":
			return true, ""
		case "false":
			return false, ""
		}
		return nil, "must be true or false"
	case kUUID:
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, "must be a UUID"
		}
		return id, ""
	}
	for _, e := range f.enum {
		if e == v {
			return v, ""
		}
	}
	if len(f.enum) > 0 {
		return nil, "is invalid"
	}
	return v, ""
}

// RefCreate returns the POST handler (needs settings).
func RefCreate(key string) contractshttp.HandlerFunc {
	s := refSpecs[key]
	return func(ctx contractshttp.Context) contractshttp.Response {
		p := PrincipalFrom(ctx)
		vals, err := s.decode(ctx, false)
		if err != nil {
			return Fail(ctx, err)
		}
		cols, ph, args := []string{"tenant_id"}, []string{"$1"}, []any{p.TenantID}
		for _, f := range s.fields {
			if v, ok := vals[f.col]; ok {
				args = append(args, v)
				cols = append(cols, f.col)
				ph = append(ph, fmt.Sprintf("$%d", len(args)))
			}
		}
		row := DBFor(ctx).QueryRowContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING %s", s.table, strings.Join(cols, ","), strings.Join(ph, ","), s.selectCols()), args...)
		m, err := refRow(s, row)
		if err != nil {
			return Fail(ctx, refWriteError(s, err))
		}
		_ = Audit.Record(ctx, AuditEvent{Action: "admin." + s.name + ".create", ObjectType: s.name, ObjectID: asString(m["id"]), After: m})
		return Created(ctx, m)
	}
}

// RefUpdate returns the PATCH handler (needs settings).
func RefUpdate(key string) contractshttp.HandlerFunc {
	s := refSpecs[key]
	return func(ctx contractshttp.Context) contractshttp.Response {
		p := PrincipalFrom(ctx)
		id, err := uuid.Parse(ctx.Request().Route("id"))
		if err != nil {
			return Fail(ctx, ErrNotFound(s.name))
		}
		vals, err := s.decode(ctx, true)
		if err != nil {
			return Fail(ctx, err)
		}
		before, err := refRow(s, DBFor(ctx).QueryRowContext(ctx, fmt.Sprintf("SELECT %s FROM %s WHERE tenant_id=$1 AND id=$2 FOR UPDATE", s.selectCols(), s.table), p.TenantID, id))
		if err == sql.ErrNoRows {
			return Fail(ctx, ErrNotFound(s.name))
		}
		if err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		sets, args := []string{}, []any{p.TenantID, id}
		for _, f := range s.fields {
			if v, ok := vals[f.col]; ok {
				args = append(args, v)
				sets = append(sets, fmt.Sprintf("%s = $%d", f.col, len(args)))
			}
		}
		sets = append(sets, "updated_at = now()")
		row := DBFor(ctx).QueryRowContext(ctx, fmt.Sprintf("UPDATE %s SET %s WHERE tenant_id=$1 AND id=$2 RETURNING %s", s.table, strings.Join(sets, ", "), s.selectCols()), args...)
		m, err := refRow(s, row)
		if err != nil {
			return Fail(ctx, refWriteError(s, err))
		}
		b, a := Diff(before, m)
		delete(a, "updated_at")
		delete(b, "updated_at")
		_ = Audit.Record(ctx, AuditEvent{Action: "admin." + s.name + ".update", ObjectType: s.name, ObjectID: id.String(), Before: b, After: a})
		return OK(ctx, m)
	}
}

func refWriteError(s *refSpec, err error) error {
	switch {
	case IsUniqueViolation(err):
		return ErrConflict("A " + strings.ReplaceAll(s.name, "_", " ") + " with this code already exists")
	case IsFKViolation(err):
		return ErrValidation(map[string]string{"entity_id": "refers to something that does not exist"})
	}
	return ErrInternal(err)
}
