package people

import (
	"context"
	"strings"
	"unicode"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
	"golang.org/x/text/unicode/norm"

	"crayhr/app/core"
)

// emailPart reduces a name to the letters and digits that can go in an email address.
func emailPart(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// emailLocalParts lists the usernames to try, best first: first.last, f.last, then first.last2 to first.last9.
func emailLocalParts(first, last string) []string {
	f, l := emailPart(first), emailPart(last)
	if f == "" || l == "" {
		return nil
	}
	out := []string{f + "." + l, f[:1] + "." + l}
	for i := 2; i <= 9; i++ {
		out = append(out, f+"."+l+string(rune('0'+i)))
	}
	return out
}

type emailOption struct {
	Email     string `json:"email"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"` // in_hr | in_google
}

type emailSuggestion struct {
	Connected bool          `json:"connected"`
	Domain    string        `json:"domain"`
	Options   []emailOption `json:"options"`
}

// workEmailOptions checks the candidate addresses against the HR records and the mail directory.
func workEmailOptions(ctx context.Context, db core.DBTX, tenant uuid.UUID, first, last string, want int) (emailSuggestion, error) {
	out := emailSuggestion{Options: []emailOption{}}
	if core.WorkEmails == nil {
		return out, nil
	}
	domain, connected, err := core.WorkEmails.Domain(ctx, db, tenant)
	if err != nil {
		return out, err
	}
	out.Connected, out.Domain = connected, domain
	if !connected || domain == "" {
		return out, nil
	}
	free := 0
	for _, lp := range emailLocalParts(first, last) {
		addr := lp + "@" + domain
		o := emailOption{Email: addr, Available: true}
		var taken bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id=$1 AND lower(work_email)=$2)`, tenant, addr).Scan(&taken); err != nil {
			return out, err
		}
		if taken {
			o.Available, o.Reason = false, "in_hr"
		} else if inDir, err := core.WorkEmails.Exists(ctx, db, tenant, addr); err != nil {
			return out, err
		} else if inDir {
			o.Available, o.Reason = false, "in_google"
		}
		out.Options = append(out.Options, o)
		if o.Available {
			free++
		}
		if free >= want || len(out.Options) >= 6 {
			break
		}
	}
	return out, nil
}

type suggestEmailReq struct {
	FirstName string `json:"first_name" validate:"required,notblank,max=80"`
	LastName  string `json:"last_name" validate:"required,notblank,max=80"`
}

// SuggestWorkEmail handles POST /admin/people/work-email/suggest.
func SuggestWorkEmail(ctx contractshttp.Context) contractshttp.Response {
	var req suggestEmailReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, _, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if len(emailLocalParts(req.FirstName, req.LastName)) == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"first_name": "needs letters a to z to build an address"}))
	}
	s, err := workEmailOptions(ctx, core.DBFor(ctx), p.TenantID, req.FirstName, req.LastName, 3)
	if err != nil {
		return core.Fail(ctx, core.ErrConflict("Could not check Google Workspace right now. Try again, or enter the address yourself."))
	}
	return core.OK(ctx, s)
}

// resolveCreateEmail fills in (or verifies) the work email when the admin asked the system to create the mailbox.
// The mailbox itself is created by the joiner plan that the hire event schedules.
func resolveCreateEmail(ctx context.Context, db core.DBTX, tenant uuid.UUID, req createEmployeeReq) (string, error) {
	if core.WorkEmails == nil {
		return "", core.ErrConflict("Connect Google Workspace under Integrations first")
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		s, err := workEmailOptions(ctx, db, tenant, req.FirstName, req.LastName, 1)
		if err != nil {
			return "", core.ErrConflict("Could not check Google Workspace right now. Try again, or enter the address yourself.")
		}
		if !s.Connected {
			return "", core.ErrConflict("Connect Google Workspace under Integrations first")
		}
		if s.Domain == "" {
			return "", core.ErrConflict("Set the primary domain on the Google Workspace connection first")
		}
		for _, o := range s.Options {
			if o.Available {
				return o.Email, nil
			}
		}
		return "", core.ErrConflict("No free address could be built from this name. Enter one yourself.")
	}
	domain, connected, err := core.WorkEmails.Domain(ctx, db, tenant)
	if err != nil {
		return "", err
	}
	if !connected {
		return "", core.ErrConflict("Connect Google Workspace under Integrations first")
	}
	if domain != "" && !strings.HasSuffix(email, "@"+domain) {
		return "", core.ErrValidation(map[string]string{"email": "must be on " + domain + " to be created in Google Workspace"})
	}
	if inDir, err := core.WorkEmails.Exists(ctx, db, tenant, email); err != nil {
		return "", core.ErrConflict("Could not check Google Workspace right now. Try again.")
	} else if inDir {
		return "", core.ErrConflict("This address already exists in Google Workspace. Choose \"I have their work email\" to link it.")
	}
	return email, nil
}
