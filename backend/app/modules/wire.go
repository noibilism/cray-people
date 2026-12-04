package modules

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/content/searchreg"
	"crayhr/app/lib/payengine"
	"crayhr/app/modules/expenses"
	"crayhr/app/modules/learning"
	"crayhr/app/modules/payroll"
	"crayhr/app/modules/people"
	"crayhr/app/modules/recruitment"
)

// wire connects modules to each other. This file is the composition root: it is the only
// place that imports more than one feature module for the purpose of integration, so the
// modules themselves stay independent of each other.
func wire() {
	registerDepartmentUsages()
	// Global search: people and courses contribute hits to /search (content owns the endpoint).
	searchreg.Register(searchreg.GroupPeople, func(ctx context.Context, db searchreg.DB, _ string, q string, limit int) ([]searchreg.Hit, error) {
		out := []searchreg.Hit{}
		for _, h := range people.Search(ctx, db, q, limit) {
			out = append(out, searchreg.Hit{ID: h.ID, Type: h.Type, Title: h.Title, Subtitle: h.Subtitle, Href: h.Href})
		}
		return out, nil
	})
	searchreg.Register(searchreg.GroupCourses, func(ctx context.Context, db searchreg.DB, _ string, q string, limit int) ([]searchreg.Hit, error) {
		hits, err := learning.Search(ctx, db, q, limit)
		if err != nil {
			return nil, err
		}
		out := make([]searchreg.Hit, 0, len(hits))
		for _, h := range hits {
			out = append(out, searchreg.Hit{ID: h.ID.String(), Type: h.Type, Title: h.Title, Subtitle: h.Subtitle, Href: h.Href})
		}
		return out, nil
	})

	// Hiring: an accepted offer creates the employee through the people module.
	recruitment.SetEmployeeCreator(recruitment.EmployeeCreatorFunc(func(ctx context.Context, db core.DBTX, p *core.Principal, h recruitment.NewHire) (uuid.UUID, error) {
		empType := h.EmploymentType
		if empType == "internship" { // recruitment and people name this type differently
			empType = "intern"
		}
		e, err := people.CreateEmployee(ctx, db, p, people.NewEmployee{
			FirstName: h.FirstName, LastName: h.LastName, Email: h.Email, EntityID: h.EntityID.String(),
			JobTitle: h.JobTitle, Department: h.Department, Location: h.Location, EmploymentType: empType,
			StartDate: h.StartDate, Phone: h.Phone, Source: "recruitment", ApplicationID: h.ApplicationID.String(), LenientRefs: true, WorkEmailFromDirectory: true,
		})
		if err != nil {
			return uuid.Nil, err
		}
		return e.ID, nil
	}))

	// Expenses post their journals through payroll's ledger outbox (LedgerTrack when configured).
	expenses.SetJournalPoster(expenses.JournalPosterFunc(func(ctx context.Context, db core.DBTX, entityID uuid.UUID, j expenses.Journal) error {
		if err := j.Validate(); err != nil {
			return err
		}
		pj := &payengine.Journal{IdempotencyKey: j.IdempotencyKey, EntityID: entityID.String(), RunID: j.SourceID, Description: j.Description, Date: j.Date}
		for _, p := range j.Postings {
			side := payengine.Debit
			if p.Side == "credit" {
				side = payengine.Credit
			}
			pj.Postings = append(pj.Postings, payengine.Posting{Account: p.Account, Side: side, Amount: payengine.M(p.AmountMinor, p.Currency)})
		}
		src := payroll.JournalSource{Type: j.SourceType}
		if id, err := uuid.Parse(j.SourceID); err == nil {
			src.ID = id
		}
		_, err := payroll.PostJournalFor(ctx, db, entityID, pj, src)
		return err
	}))
}
