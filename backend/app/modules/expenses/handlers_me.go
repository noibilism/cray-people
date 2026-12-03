package expenses

import (
	"database/sql"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

func routeID(ctx contractshttp.Context, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound("Expense claim")
	}
	return id, nil
}

// meEmployee resolves the caller's employee record (nil when the account has none).
func meEmployee(ctx contractshttp.Context) (*empRef, error) {
	p := core.PrincipalFrom(ctx)
	e, err := employeeOfUser(ctx, dbFor(ctx), p.TenantID, p.UserID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return e, nil
}

// meWriter requires an active employee record for any write.
func meWriter(ctx contractshttp.Context) (*empRef, error) {
	e, err := meEmployee(ctx)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, core.ErrForbidden("Your account is not linked to an employee record")
	}
	if e.Status == "terminated" {
		return nil, core.ErrForbidden("Terminated employees cannot file expense claims")
	}
	return e, nil
}

func actorOf(ctx contractshttp.Context) actor {
	p := core.PrincipalFrom(ctx)
	return actor{P: p, Name: p.Name}
}

func detailFor(ctx contractshttp.Context, s surface, id uuid.UUID) (*claimDetail, error) {
	db := dbFor(ctx)
	tenant := core.TenantID(ctx)
	c, ok, err := loadVisible(ctx, db, tenant, s, id)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if !ok {
		return nil, core.ErrNotFound("Expense claim")
	}
	d, err := loadDetail(ctx, db, tenant, s, c)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return d, nil
}

// MeList handles GET /me/expenses.
func MeList(ctx contractshttp.Context) contractshttp.Response {
	emp, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if emp == nil {
		return core.PageReply(ctx, []claimOut{}, core.PageInfo{Limit: core.DefaultLimit})
	}
	f, err := parseFilter(ctx, nil, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f.EmployeeID = nil
	return listClaims(ctx, surface{kind: "me", emp: emp}, f)
}

// MeGet handles GET /me/expenses/{id}.
func MeGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if emp == nil {
		return core.Fail(ctx, core.ErrNotFound("Expense claim"))
	}
	d, err := detailFor(ctx, surface{kind: "me", emp: emp}, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// MeCreate handles POST /me/expenses (creates a draft).
func MeCreate(ctx contractshttp.Context) contractshttp.Response {
	var req claimReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cats, err := loadCategories(ctx, db, p.TenantID, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	in, err := buildClaimInput(req, cats)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := insertClaim(ctx, db, p.TenantID, emp, p.UserID, in)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := addHistory(ctx, db, p.TenantID, id, "created", "", StDraft, &p.UserID, p.Name, ""); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := refreshFlags(ctx, db, p.TenantID, id, false); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ent := emp.EntityID
	total, _ := in.total()
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.claim.create", ObjectType: "expense_claim", ObjectID: id.String(), EntityID: &ent,
		After: map[string]any{"status": StDraft, "amount_minor": total, "currency": in.Currency, "lines": len(in.Lines)}})
	d, err := detailFor(ctx, surface{kind: "me", emp: emp}, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, d)
}

// MePatch handles PATCH /me/expenses/{id} (draft or info_requested only).
func MePatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req claimPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s := surface{kind: "me", emp: emp}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	cur, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	l, err := lockClaim(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l.Status != StDraft && l.Status != StInfoRequested {
		return core.Fail(ctx, invalidState(l, "edited"))
	}
	cats, err := loadCategories(ctx, db, p.TenantID, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	byCode, _ := categoryIndex(cats)
	active := make([]category, 0, len(cats))
	for _, c := range cats {
		if c.Active {
			active = append(active, c)
		}
	}
	merged := claimReq{Currency: cur.Currency, Description: cur.Description, Merchant: cur.Merchant}
	if req.Description != nil {
		merged.Description = *req.Description
	}
	if req.Merchant != nil {
		merged.Merchant = *req.Merchant
	}
	if req.Currency != nil {
		merged.Currency = *req.Currency
	}
	single := req.Category != nil || req.AmountMinor != nil || req.Date != nil
	switch {
	case req.Lines != nil:
		if single {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"lines": "use either lines or category, amount_minor and date, not both"}))
		}
		merged.Lines = *req.Lines
	case len(cur.Lines) == 1:
		ln := cur.Lines[0]
		r := lineReq{Category: ln.Category, AmountMinor: ln.AmountMinor, Date: ln.Date, Description: ln.Description, Merchant: ln.Merchant}
		if req.Category != nil {
			r.Category = *req.Category
		}
		if req.AmountMinor != nil {
			r.AmountMinor = *req.AmountMinor
		}
		if req.Date != nil {
			r.Date = *req.Date
		}
		if req.Merchant != nil {
			r.Merchant = *req.Merchant
		}
		merged.Category, merged.AmountMinor, merged.Date, merged.Merchant = r.Category, r.AmountMinor, r.Date, r.Merchant
	default:
		if single {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"lines": "this claim has several lines; send the full lines list"}))
		}
		merged.Lines = make([]lineReq, len(cur.Lines))
		for i, ln := range cur.Lines {
			merged.Lines[i] = lineReq{Category: ln.Category, AmountMinor: ln.AmountMinor, Date: ln.Date, Description: ln.Description, Merchant: ln.Merchant}
		}
	}
	// keep inactive categories valid for lines that already use them
	for _, c := range cats {
		if !c.Active {
			for _, ln := range cur.Lines {
				if ln.Category == c.Code {
					active = append(active, c)
					break
				}
			}
		}
	}
	_ = byCode
	in, err := buildClaimInput(merged, active)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if err := replaceClaim(ctx, db, p.TenantID, id, in); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := addHistory(ctx, db, p.TenantID, id, "edited", "", "", &p.UserID, p.Name, ""); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := refreshFlags(ctx, db, p.TenantID, id, false); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	total, _ := in.total()
	ent := emp.EntityID
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.claim.update", ObjectType: "expense_claim", ObjectID: id.String(), EntityID: &ent,
		Before: map[string]any{"amount_minor": cur.AmountMinor, "currency": cur.Currency}, After: map[string]any{"amount_minor": total, "currency": in.Currency}})
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// MeSubmit handles POST /me/expenses/{id}/submit.
func MeSubmit(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s := surface{kind: "me", emp: emp}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if _, ok, err := loadVisible(ctx, db, p.TenantID, s, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !ok {
		return core.Fail(ctx, core.ErrNotFound("Expense claim"))
	}
	l, err := lockClaim(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := submitClaim(ctx, db, p.TenantID, actorOf(ctx), l); err != nil {
		return core.Fail(ctx, err)
	}
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// MeWithdraw handles POST /me/expenses/{id}/withdraw.
func MeWithdraw(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := meWriter(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s := surface{kind: "me", emp: emp}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if _, ok, err := loadVisible(ctx, db, p.TenantID, s, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !ok {
		return core.Fail(ctx, core.ErrNotFound("Expense claim"))
	}
	l, err := lockClaim(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := withdrawClaim(ctx, db, p.TenantID, actorOf(ctx), l); err != nil {
		return core.Fail(ctx, err)
	}
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// ExpensePolicy handles GET /expense-policy: the limits that apply to the caller.
func ExpensePolicy(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := dbFor(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	emp, err := meEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	currency := tenantDefaultCurrency(ctx, db, p.TenantID)
	var entity uuid.UUID
	var grade *uuid.UUID
	if emp != nil {
		currency, entity, grade = emp.Currency, emp.EntityID, emp.GradeID
	} else if p.EntityID != nil {
		entity = *p.EntityID
	}
	if want := strings.ToUpper(ctx.Request().Query("currency")); want != "" {
		if !ValidCurrency(want) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"currency": "is not supported"}))
		}
		currency = want
	}
	st, err := loadSettings(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rules, err := loadRules(ctx, db, p.TenantID, currency)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cats, err := loadCategories(ctx, db, p.TenantID, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type catOut struct {
		Code                     string `json:"code"`
		Name                     string `json:"name"`
		Description              string `json:"description"`
		LimitMinor               *int64 `json:"limit_minor"`
		PerClaimMinor            *int64 `json:"per_claim_minor"`
		PerMonthMinor            *int64 `json:"per_month_minor"`
		ReceiptRequiredOverMinor *int64 `json:"receipt_required_over_minor"`
	}
	out := make([]catOut, 0, len(cats))
	var general *int64
	for _, c := range cats {
		lim := rules.resolve(c.ID, entity, grade, currency)
		out = append(out, catOut{Code: c.Code, Name: c.Name, Description: c.Description, LimitMinor: lim.PerClaim, PerClaimMinor: lim.PerClaim, PerMonthMinor: lim.PerMonth, ReceiptRequiredOverMinor: lim.ReceiptAbove})
		if general == nil {
			general = lim.ReceiptAbove
		}
	}
	// the all-category receipt rule
	gl := rules.resolve(uuid.Nil, entity, grade, currency)
	if gl.ReceiptAbove != nil {
		general = gl.ReceiptAbove
	}
	return core.OK(ctx, map[string]any{
		"currency": currency, "submit_within_days": st.WindowDays, "submission_window_days": st.WindowDays,
		"receipt_required_over_minor": general, "categories": out,
	})
}

var errNoRows = sql.ErrNoRows
