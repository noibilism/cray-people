package recruitment

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Vacancy statuses.
const (
	VacDraft  = "draft"
	VacOpen   = "open"
	VacClosed = "closed"
)

// Stage kinds. The kind, not the key, drives behaviour so tenants can rename stages.
const (
	KindInitial  = "initial"
	KindActive   = "active"
	KindOffer    = "offer"
	KindHired    = "hired"
	KindRejected = "rejected"
)

// Offer statuses.
const (
	OfferDraft     = "draft"
	OfferSent      = "sent"
	OfferAccepted  = "accepted"
	OfferDeclined  = "declined"
	OfferExpired   = "expired"
	OfferWithdrawn = "withdrawn"
)

// offerTransitions is the offer state machine.
var offerTransitions = map[string][]string{
	OfferDraft: {OfferSent, OfferWithdrawn},
	OfferSent:  {OfferAccepted, OfferDeclined, OfferExpired, OfferWithdrawn},
}

// CanOfferTransition reports whether an offer may move from one status to another.
func CanOfferTransition(from, to string) bool {
	for _, t := range offerTransitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Event names.
const (
	EventOfferAccepted = "offer.accepted"
	EventEmployeeHired = "employee.hired"
)

var (
	employmentTypes = map[string]bool{"full_time": true, "part_time": true, "contract": true, "internship": true}
	workModes       = map[string]bool{"on_site": true, "hybrid": true, "remote": true}
	interviewTypes  = map[string]bool{"phone": true, "video": true, "onsite": true, "panel": true, "technical": true}
	interviewStatus = map[string]bool{"scheduled": true, "completed": true, "cancelled": true}
	recommendations = map[string]int{"strong_yes": 4, "yes": 3, "no": 2, "strong_no": 1}
	currencies      = map[string]bool{"NGN": true, "USD": true, "KES": true, "GHS": true, "CAD": true, "GBP": true, "EUR": true, "ZAR": true}
)

// defaultStages are created lazily for each tenant.
var defaultStages = []stage{
	{Key: "applied", Name: "Applied", Kind: KindInitial},
	{Key: "screening", Name: "Screening", Kind: KindActive},
	{Key: "interview", Name: "Interview", Kind: KindActive},
	{Key: "offer", Name: "Offer", Kind: KindOffer},
	{Key: "hired", Name: "Hired", Kind: KindHired},
	{Key: "rejected", Name: "Rejected", Kind: KindRejected},
}

// DefaultCriteria are the scorecard criteria the UI offers.
var DefaultCriteria = []string{"Technical skill", "Communication", "Culture add"}

type stage struct {
	ID       uuid.UUID `json:"id"`
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Position int       `json:"position"`
	Active   bool      `json:"active"`
}

type salaryBand struct {
	MinMinor *int64 `json:"min_minor"`
	MaxMinor *int64 `json:"max_minor"`
	Currency string `json:"currency,omitempty"`
	Visible  bool   `json:"visible"`
}

type vacancyOut struct {
	ID              uuid.UUID   `json:"id"`
	Title           string      `json:"title"`
	Department      string      `json:"department"`
	DepartmentID    *uuid.UUID  `json:"department_id"`
	DepartmentPath  string      `json:"department_path"`
	Location        string      `json:"location"`
	EntityID        *uuid.UUID  `json:"entity_id"`
	EntityName      string      `json:"entity_name"`
	EmploymentType  string      `json:"employment_type"`
	WorkMode        string      `json:"work_mode"`
	Description     string      `json:"description"`
	Requirements    string      `json:"requirements"`
	Status          string      `json:"status"`
	Openings        int         `json:"openings"`
	ApplicantsCount int         `json:"applicants_count"`
	PostedAt        *time.Time  `json:"posted_at"`
	ClosesAt        *string     `json:"closes_at"`
	Salary          *salaryBand `json:"salary"`
	CreatedAt       time.Time   `json:"created_at"`
	Version         int         `json:"version"`
}

type publicVacancy struct {
	ID             uuid.UUID   `json:"id"`
	Title          string      `json:"title"`
	Department     string      `json:"department"`
	Location       string      `json:"location"`
	EntityName     string      `json:"entity_name"`
	EmploymentType string      `json:"employment_type"`
	WorkMode       string      `json:"work_mode"`
	Description    string      `json:"description"`
	Requirements   string      `json:"requirements"`
	PostedAt       *time.Time  `json:"posted_at"`
	ClosesAt       *string     `json:"closes_at"`
	Salary         *salaryBand `json:"salary,omitempty"`
	TenantName     string      `json:"tenant_name"`
}

type applicationOut struct {
	ID            uuid.UUID  `json:"id"`
	VacancyID     uuid.UUID  `json:"vacancy_id"`
	VacancyTitle  string     `json:"vacancy_title"`
	CandidateID   uuid.UUID  `json:"candidate_id"`
	FirstName     string     `json:"first_name"`
	LastName      string     `json:"last_name"`
	CandidateName string     `json:"candidate_name"`
	Email         string     `json:"email"`
	Phone         string     `json:"phone"`
	Location      string     `json:"location"`
	Stage         string     `json:"stage"`
	StageName     string     `json:"stage_name"`
	StageKind     string     `json:"stage_kind"`
	AppliedAt     time.Time  `json:"applied_at"`
	StageChanged  time.Time  `json:"stage_changed_at"`
	Score         *float64   `json:"score"`
	ScorecardDue  bool       `json:"scorecard_due"`
	CVURL         *string    `json:"cv_url"`
	NextStep      *string    `json:"next_step"`
	EmployeeID    *uuid.UUID `json:"employee_id"`
	Anonymised    bool       `json:"anonymised"`
	RejectReason  string     `json:"reject_reason,omitempty"`
	Version       int        `json:"version"`
}

type noteOut struct {
	ID         uuid.UUID `json:"id"`
	AuthorName string    `json:"author_name"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

type rating struct {
	Criterion string `json:"criterion"`
	Score     int    `json:"score"`
}

type scorecardOut struct {
	ID             uuid.UUID  `json:"id"`
	InterviewerID  uuid.UUID  `json:"interviewer_id"`
	AuthorName     string     `json:"author_name"`
	InterviewID    *uuid.UUID `json:"interview_id"`
	Recommendation string     `json:"recommendation"`
	Overall        float64    `json:"overall"`
	Comment        string     `json:"comment"`
	Ratings        []rating   `json:"ratings"`
	CreatedAt      time.Time  `json:"created_at"`
	appID          uuid.UUID
}

type interviewOut struct {
	ID          uuid.UUID `json:"id"`
	StartsAt    time.Time `json:"starts_at"`
	DurationMin int       `json:"duration_min"`
	Type        string    `json:"type"`
	Panel       string    `json:"panel"`
	Location    string    `json:"location"`
	Status      string    `json:"status"`
}

type offerOut struct {
	ID          uuid.UUID  `json:"id"`
	SalaryMinor int64      `json:"salary_minor"`
	Currency    string     `json:"currency"`
	StartDate   string     `json:"start_date"`
	ExpiresAt   time.Time  `json:"expires_at"`
	Status      string     `json:"status"`
	SentAt      *time.Time `json:"sent_at"`
	RespondedAt *time.Time `json:"responded_at"`
	CreatedAt   time.Time  `json:"created_at"`
	Version     int        `json:"version"`
}

type historyOut struct {
	From      *string   `json:"from"`
	To        string    `json:"to"`
	ActorName string    `json:"actor_name"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type applicationDetail struct {
	applicationOut
	CoverNote  string         `json:"cover_note"`
	Notes      []noteOut      `json:"notes"`
	Scorecards []scorecardOut `json:"scorecards"`
	Interviews []interviewOut `json:"interviews"`
	Offer      *offerOut      `json:"offer"`
	History    []historyOut   `json:"history"`
}

func itoa(i int) string { return strconv.Itoa(i) }

func timeNow() time.Time { return time.Now().UTC() }

// likeEscape escapes LIKE metacharacters in a user supplied search term.
func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

type qb struct{ args []any }

func (q *qb) add(v any) string {
	q.args = append(q.args, v)
	return "$" + strconv.Itoa(len(q.args))
}
