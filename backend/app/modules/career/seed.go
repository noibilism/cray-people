package career

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// The demo ladder. Titles live inside grades; rank orders every title across the grades.
type seedGrade struct {
	name, code string
	titles     []string
}

var seedLadder = []seedGrade{
	{"Associate", "ASSOC", []string{"Junior Associate", "Associate", "Senior Associate"}},
	{"Assistant Manager", "ASSTMGR", []string{"Assistant Manager"}},
	{"Manager", "MGR", []string{"Manager", "Senior Manager", "General Manager"}},
	{"Director", "DIR", []string{"Director", "Senior Director"}},
	{"Vice President", "VP", []string{"Vice President", "Senior Vice President"}},
	{"President", "PRES", []string{"President"}},
}

var seedFamilies = [][3]string{
	{"Payin", "PIN", "Collections: accepting customer payments in and reconciling them."},
	{"Payout", "POT", "Disbursements: sending money out to banks, wallets and partners."},
	{"Banking", "BNK", "Microfinance banking products, accounts, lending and core banking operations."},
	{"Treasury", "TRS", "Liquidity, settlement, FX and stablecoin treasury management."},
}

// per grade: the three competencies every family shares (title, description, example). Family specific ones are added by HR.
var seedCompetencies = map[string][][3]string{
	"ASSOC": {
		{"Delivers own work", "Completes assigned tasks to a good standard and on time.", "Finishes a ticket with tests and notes, and flags a risk early."},
		{"Learns quickly", "Builds the skills the role needs and asks for feedback.", "Picks up a new tool in a sprint and shares what they learned."},
		{"Works well with others", "Communicates clearly inside the team.", "Gives a clear update in the stand-up and answers questions promptly."},
	},
	"ASSTMGR": {
		{"Plans and prioritises", "Plans a small body of work and keeps it on track.", "Splits a project into weekly steps and reports progress."},
		{"Guides others", "Helps newer colleagues do good work.", "Pairs with a junior colleague and reviews their work with care."},
		{"Owns outcomes", "Takes responsibility for a result, not only a task.", "Follows a delivery through to the customer and fixes what is missed."},
	},
	"MGR": {
		{"Leads a team", "Sets direction, clears obstacles and develops the team.", "Holds regular one to ones and agrees clear goals with each person."},
		{"Manages performance", "Gives honest, timely feedback and acts on results.", "Runs a fair review and agrees a development plan."},
		{"Works across teams", "Builds working relationships beyond their own team.", "Aligns a shared deadline with two other teams."},
	},
	"DIR": {
		{"Sets function strategy", "Turns company goals into a plan for the function.", "Presents a yearly plan with measures and trade offs."},
		{"Builds leaders", "Grows managers and plans succession.", "Names successors and coaches managers through hard cases."},
		{"Manages budget and risk", "Owns budget, risk and compliance for the function.", "Keeps spend within plan and reports risks to the executive."},
	},
	"VP": {
		{"Shapes company direction", "Contributes to company strategy beyond own function.", "Brings a market insight that changes the company plan."},
		{"Leads through leaders", "Runs a large organisation through directors.", "Resolves a cross function conflict between directors."},
		{"Represents the company", "Builds trust with regulators, partners and boards.", "Leads a regulator or partner review with confidence."},
	},
	"PRES": {
		{"Sets the vision", "Defines where the company is going and why.", "Explains the three year plan to staff, board and partners."},
		{"Accountable for results", "Answers for the whole company's performance.", "Reports results to the board and acts on gaps."},
		{"Builds the culture", "Models and protects the values of the company.", "Acts on a values breach at any level."},
	},
}

// Seed loads the demo ladder: grades by name (created when missing), levels, families, level notes and a few competencies per
// family and grade. It never maps an employee: HR does that. Demo data only: it does nothing in production or staging, even
// when SEED_PROD is set. A tenant that already has a level or a family is skipped, so a reseed never overwrites HR edits.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	if sc.Env == "production" || sc.Env == "staging" {
		return nil
	}
	return seedLadder4(ctx, db, sc.TenantID)
}

// seedLadder4 loads the grades, levels, families, notes and competencies for one tenant. A tenant that already has a level or a
// family is skipped. Callers decide whether the environment allows it.
func seedLadder4(ctx context.Context, db core.DBTX, tenantID uuid.UUID) error {
	sc := struct{ TenantID uuid.UUID }{tenantID}
	var have bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM career_levels WHERE tenant_id=$1) OR EXISTS (SELECT 1 FROM career_families WHERE tenant_id=$1)`, sc.TenantID).Scan(&have); err != nil {
		return err
	}
	if have {
		return nil
	}
	var maxLevel int
	if err := db.QueryRowContext(ctx, `SELECT coalesce(max(level),0) FROM grades WHERE tenant_id=$1`, sc.TenantID).Scan(&maxLevel); err != nil {
		return err
	}
	rank := 0
	levelIDs := []uuid.UUID{}
	gradeByCode := map[string]uuid.UUID{}
	for _, g := range seedLadder {
		var gid uuid.UUID
		// map to an existing grade by name (case insensitive), else create it
		err := db.QueryRowContext(ctx, `SELECT id FROM grades WHERE tenant_id=$1 AND lower(name)=lower($2) ORDER BY active DESC, created_at LIMIT 1`, sc.TenantID, g.name).Scan(&gid)
		if err != nil {
			maxLevel++
			if err := db.QueryRowContext(ctx, `INSERT INTO grades (tenant_id, code, name, level) VALUES ($1,$2,$3,$4)
				ON CONFLICT (tenant_id, code) DO UPDATE SET name=grades.name RETURNING id`, sc.TenantID, g.code, g.name, maxLevel).Scan(&gid); err != nil {
				return fmt.Errorf("seed grade %s: %w", g.name, err)
			}
		}
		gradeByCode[g.code] = gid
		for _, title := range g.titles {
			rank++
			var lid uuid.UUID
			if err := db.QueryRowContext(ctx, `INSERT INTO career_levels (tenant_id, grade_id, title, rank) VALUES ($1,$2,$3,$4) RETURNING id`, sc.TenantID, gid, title, rank).Scan(&lid); err != nil {
				return fmt.Errorf("seed level %s: %w", title, err)
			}
			levelIDs = append(levelIDs, lid)
		}
	}
	for i, f := range seedFamilies {
		var fid uuid.UUID
		if err := db.QueryRowContext(ctx, `INSERT INTO career_families (tenant_id, name, code, description, sort) VALUES ($1,$2,$3,$4,$5) RETURNING id`, sc.TenantID, f[0], f[1], f[2], (i+1)*10).Scan(&fid); err != nil {
			return fmt.Errorf("seed family %s: %w", f[0], err)
		}
		for code, comps := range seedCompetencies {
			for j, c := range comps {
				if _, err := db.ExecContext(ctx, `INSERT INTO career_competencies (tenant_id, family_id, grade_id, title, description, example_behaviour, sort) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
					sc.TenantID, fid, gradeByCode[code], c[0], c[1], c[2], (j+1)*10); err != nil {
					return fmt.Errorf("seed competency %s: %w", c[0], err)
				}
			}
		}
		// one line per title: what makes it different inside its grade
		n := 0
		for _, g := range seedLadder {
			for k, title := range g.titles {
				note := fmt.Sprintf("%s in %s: %s", title, f[0], levelNote(g, k))
				if _, err := db.ExecContext(ctx, `INSERT INTO career_level_notes (tenant_id, family_id, level_id, note) VALUES ($1,$2,$3,$4)`, sc.TenantID, fid, levelIDs[n], note); err != nil {
					return fmt.Errorf("seed note %s: %w", title, err)
				}
				n++
			}
		}
	}
	return nil
}

func levelNote(g seedGrade, idx int) string {
	if len(g.titles) == 1 {
		return "the single title of the " + g.name + " grade."
	}
	switch idx {
	case 0:
		return "works with guidance and builds the basics of the grade."
	case len(g.titles) - 1:
		return "works with little guidance, owns larger scope and helps others in the grade."
	}
	return "works independently on the usual scope of the grade."
}
