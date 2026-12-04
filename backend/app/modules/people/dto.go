package people

import "time"

// ---------- requests ----------

type createEmployeeReq struct {
	applicationID   string // set by CreateEmployee for recruitment hires; never bound from JSON
	FirstName       string `json:"first_name" validate:"required,notblank,max=80"`
	LastName        string `json:"last_name" validate:"required,notblank,max=80"`
	PreferredName   string `json:"preferred_name" validate:"max=80"`
	Email           string `json:"email" validate:"omitempty,email,max=254"`
	CreateWorkEmail bool   `json:"create_work_email"` // have the system pick the address and create the mailbox in Google Workspace
	PersonalEmail   string `json:"personal_email" validate:"omitempty,email,max=254"`
	Phone           string `json:"phone" validate:"max=32"`
	EntityID        string `json:"entity_id" validate:"max=80"`
	JobTitle        string `json:"job_title" validate:"max=120"`
	Department      string `json:"department" validate:"max=120"`
	DepartmentID    string `json:"department_id" validate:"max=64"`
	Grade           string `json:"grade" validate:"max=120"`
	GradeID         string `json:"grade_id" validate:"max=64"`
	Location        string `json:"location" validate:"max=120"`
	LocationID      string `json:"location_id" validate:"max=64"`
	CostCentre      string `json:"cost_centre" validate:"max=120"`
	CostCentreID    string `json:"cost_centre_id" validate:"max=64"`
	ManagerID       string `json:"manager_id" validate:"max=64"`
	EmploymentType  string `json:"employment_type" validate:"omitempty,oneof=full_time part_time contract intern"`
	StartDate       string `json:"start_date" validate:"max=10"`
	ProbationEnd    string `json:"probation_end" validate:"max=10"`
	Country         string `json:"country" validate:"omitempty,len=2"`
	PayCurrency     string `json:"pay_currency" validate:"omitempty,len=3"`
}

type patchEmployeeReq struct {
	FirstName      opt `json:"first_name"`
	LastName       opt `json:"last_name"`
	PreferredName  opt `json:"preferred_name"`
	Email          opt `json:"email"`
	PersonalEmail  opt `json:"personal_email"`
	Phone          opt `json:"phone"`
	JobTitle       opt `json:"job_title"`
	Department     opt `json:"department"`
	DepartmentID   opt `json:"department_id"`
	Grade          opt `json:"grade"`
	GradeID        opt `json:"grade_id"`
	Location       opt `json:"location"`
	LocationID     opt `json:"location_id"`
	CostCentre     opt `json:"cost_centre"`
	CostCentreID   opt `json:"cost_centre_id"`
	ManagerID      opt `json:"manager_id"`
	EmploymentType opt `json:"employment_type"`
	ProbationEnd   opt `json:"probation_end"`
	StartDate      opt `json:"start_date"`
	Status         opt `json:"status"`
	PayCurrency    opt `json:"pay_currency"`
}

type transferReq struct {
	EntityID     string `json:"entity_id" validate:"max=80"`
	Department   string `json:"department" validate:"max=120"`
	DepartmentID string `json:"department_id" validate:"max=64"`
	Location     string `json:"location" validate:"max=120"`
	LocationID   string `json:"location_id" validate:"max=64"`
	CostCentreID string `json:"cost_centre_id" validate:"max=64"`
	ManagerID    string `json:"manager_id" validate:"max=64"`
	Effective    string `json:"effective" validate:"required,max=10"`
	Reason       string `json:"reason" validate:"max=500"`
}

type promoteReq struct {
	JobTitle  string `json:"job_title" validate:"required,notblank,max=120"`
	Grade     string `json:"grade" validate:"max=120"`
	GradeID   string `json:"grade_id" validate:"max=64"`
	Effective string `json:"effective" validate:"required,max=10"`
	Reason    string `json:"reason" validate:"max=500"`
}

type terminateReq struct {
	LastDay string `json:"last_day" validate:"required,max=10"`
	Reason  string `json:"reason" validate:"required,oneof=resignation dismissal redundancy end_of_contract retirement death other"`
	Notes   string `json:"notes" validate:"max=1000"`
}

type revealReq struct {
	Field   string `json:"field" validate:"required,max=40"`
	MFACode string `json:"mfa_code" validate:"required,min=6,max=12"`
}

type selfPatchReq struct {
	Phone                        opt `json:"phone"`
	PreferredName                opt `json:"preferred_name"`
	PersonalEmail                opt `json:"personal_email"`
	Address                      opt `json:"address"`
	EmergencyContactName         opt `json:"emergency_contact_name"`
	EmergencyContactPhone        opt `json:"emergency_contact_phone"`
	EmergencyContactRelationship opt `json:"emergency_contact_relationship"`
	LegalName                    opt `json:"legal_name"`
	DateOfBirth                  opt `json:"date_of_birth"`
}

type changeRequestDetails struct {
	BankCode    string `json:"bank_code" validate:"max=12"`
	BankName    string `json:"bank_name" validate:"max=120"`
	AccountName string `json:"account_name" validate:"max=120"`
}

type createChangeRequestReq struct {
	Field   string                `json:"field" validate:"required,max=40"`
	Value   string                `json:"value" validate:"required,max=500"`
	Details *changeRequestDetails `json:"details"`
	Reason  string                `json:"reason" validate:"max=500"`
}

type adminCreateChangeRequestReq struct {
	EmployeeID string                `json:"employee_id" validate:"required,uuid"`
	Field      string                `json:"field" validate:"required,max=40"`
	Value      string                `json:"value" validate:"required,max=500"`
	Details    *changeRequestDetails `json:"details"`
	Reason     string                `json:"reason" validate:"max=500"`
}

type decideReq struct {
	Reason string `json:"reason" validate:"max=500"`
}

type documentMetaReq struct {
	Name      string `json:"name" validate:"omitempty,notblank,max=200"`
	ExpiresAt opt    `json:"expires_at"`
}

type rejectDocReq struct {
	Reason string `json:"reason" validate:"required,notblank,max=500"`
}

type savedViewReq struct {
	Name    string         `json:"name" validate:"required,notblank,max=80"`
	Sort    string         `json:"sort" validate:"omitempty,oneof=name -name start_date -start_date number"`
	Filters map[string]any `json:"filters"`
}

// ---------- responses ----------

// PersonRow is one row of the admin list.
type PersonRow struct {
	ID             string  `json:"id"`
	EmployeeNo     string  `json:"employee_no"`
	FirstName      string  `json:"first_name"`
	LastName       string  `json:"last_name"`
	Name           string  `json:"name"`
	Email          string  `json:"email"`
	JobTitle       string  `json:"job_title"`
	Department     string  `json:"department"`
	DepartmentPath string  `json:"department_path"`
	DepartmentID   *string `json:"department_id"`
	EntityID       string  `json:"entity_id"`
	EntityName     string  `json:"entity_name"`
	EntityCode     string  `json:"entity_code"`
	Location       string  `json:"location"`
	Country        string  `json:"country"`
	Status         string  `json:"status"`
	StatusRaw      string  `json:"status_raw"`
	EmploymentType string  `json:"employment_type"`
	StartDate      string  `json:"start_date"`
	LastDay        *string `json:"last_day"`
	ManagerID      *string `json:"manager_id"`
	ManagerName    string  `json:"manager_name"`
	AvatarURL      *string `json:"avatar_url"`
}

// DirectoryPerson holds public fields only: no salary, bank, ID numbers, date of birth or personal contact.
type DirectoryPerson struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	FirstName      string  `json:"first_name"`
	LastName       string  `json:"last_name"`
	Title          string  `json:"title"`
	Department     string  `json:"department"`
	DepartmentPath string  `json:"department_path"`
	Location       string  `json:"location"`
	Entity         string  `json:"entity"`
	Email          string  `json:"email"`
	Phone          string  `json:"phone"`
	ManagerID      *string `json:"manager_id"`
	ManagerName    string  `json:"manager_name"`
	StartDate      string  `json:"start_date"`
	AvatarURL      *string `json:"avatar_url"`
}

type historyOut struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	State       string         `json:"state"`
	EffectiveAt string         `json:"effective_at"`
	At          time.Time      `json:"at"`
	Change      string         `json:"change"`
	Reason      *string        `json:"reason"`
	By          string         `json:"by"`
	Changes     map[string]any `json:"changes"`
}

type documentOut struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	Status       string     `json:"status"`
	Verification string     `json:"verification_status"`
	ExpiryStatus string     `json:"expiry_status"`
	ExpiresAt    *string    `json:"expires_at"`
	UploadedAt   time.Time  `json:"uploaded_at"`
	SizeBytes    int64      `json:"size_bytes"`
	ContentType  string     `json:"content_type"`
	VerifiedAt   *time.Time `json:"verified_at"`
	Reason       *string    `json:"rejection_reason"`
	URL          string     `json:"url"`
	DownloadURL  string     `json:"download_url"`
}

type changeRequestOut struct {
	ID           string     `json:"id"`
	EmployeeID   string     `json:"employee_id"`
	EmployeeName string     `json:"employee_name,omitempty"`
	Field        string     `json:"field"`
	Label        string     `json:"label"`
	Current      string     `json:"current"`
	Requested    string     `json:"requested"`
	OldValue     string     `json:"old_value"`
	NewValue     string     `json:"new_value"`
	Details      any        `json:"details,omitempty"`
	Status       string     `json:"status"`
	Reason       *string    `json:"reason"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
}

type bankOut struct {
	BankName            string    `json:"bank_name"`
	AccountName         string    `json:"account_name"`
	AccountNumberMasked string    `json:"account_number_masked"`
	Currency            string    `json:"currency"`
	UpdatedAt           time.Time `json:"updated_at"`
	PendingChange       bool      `json:"pending_change"`
	// EffectiveFrom is the first day a pay run may use the account (3 working days after a change); OnHold is true before it.
	EffectiveFrom *string `json:"effective_from,omitempty"`
	OnHold        bool    `json:"on_hold"`
}
