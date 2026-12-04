package people

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
)

// seedPDF is a tiny valid PDF used as the content of every seeded document.
var seedPDF = []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 100]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")

var seedBanks = map[string][]string{
	"NG": {"Guaranty Trust Bank", "Access Bank", "Zenith Bank", "First Bank of Nigeria", "United Bank for Africa", "Kuda Microfinance Bank"},
	"KE": {"Equity Bank", "KCB Bank", "Co-operative Bank of Kenya"},
	"GH": {"GCB Bank", "Ecobank Ghana", "Stanbic Bank Ghana"},
	"CA": {"Royal Bank of Canada", "TD Canada Trust", "Scotiabank"},
	"GB": {"Barclays", "HSBC UK", "Lloyds Bank"},
}

var seedStreets = []string{"12 Admiralty Way, Lekki", "5 Awolowo Road, Ikoyi", "27 Allen Avenue, Ikeja", "3 Ngong Road, Nairobi", "14 Oxford Street, Accra", "88 King Street West, Toronto", "9 Bourdillon Road, Ikoyi", "41 Adeola Odeku, Victoria Island"}

func h32(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

type seedEmp struct {
	ID       uuid.UUID
	Number   string
	First    string
	Last     string
	Country  string
	Currency string
	Title    string
	Start    time.Time
}

// seedPeopleExtras adds profiles, bank accounts, documents, history and change requests for every employee of
// the tenant. Everything is deterministic and idempotent (conflict-free inserts or guarded by existence checks).
func seedPeopleExtras(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	rows, err := db.QueryContext(ctx, `SELECT id, employee_number, first_name, last_name, country, pay_currency, job_title, start_date FROM employees WHERE tenant_id = $1 ORDER BY employee_number`, sc.TenantID)
	if err != nil {
		return err
	}
	var emps []seedEmp
	for rows.Next() {
		var e seedEmp
		if err := rows.Scan(&e.ID, &e.Number, &e.First, &e.Last, &e.Country, &e.Currency, &e.Title, &e.Start); err != nil {
			rows.Close()
			return err
		}
		emps = append(emps, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(emps) == 0 {
		return nil
	}
	if err := seedProfilesAndBanks(ctx, db, sc, emps); err != nil {
		return err
	}
	if err := seedBioData(ctx, db, sc, emps); err != nil {
		return err
	}
	if err := seedDocuments(ctx, db, sc); err != nil {
		return err
	}
	if err := seedHistory(ctx, db, sc); err != nil {
		return err
	}
	return seedChangeRequests(ctx, db, sc, emps)
}

func seedProfilesAndBanks(ctx context.Context, db core.DBTX, sc core.SeedCtx, emps []seedEmp) error {
	type prof struct {
		Emp     string `json:"emp"`
		DOB     string `json:"dob"`
		NID     string `json:"nid"`
		NIDL4   string `json:"nidl4"`
		Tax     string `json:"tax"`
		TaxL4   string `json:"taxl4"`
		PIN     string `json:"pin"`
		PINL4   string `json:"pinl4"`
		Address string `json:"address"`
		ECName  string `json:"ecname"`
		ECPhone string `json:"ecphone"`
		ECRel   string `json:"ecrel"`
	}
	type bank struct {
		Emp, Bank, Code, Name, Enc, L4, Ccy string
	}
	var profs []prof
	var banks []bank
	cr := sc.Crypto
	enc := func(label, v string) (string, error) { return cr.EncryptString(sc.TenantID, label, v) }
	rels := []string{"Spouse", "Parent", "Sibling", "Friend"}
	for _, e := range emps {
		h := h32(e.Number)
		dob := time.Date(1968+int(h%34), time.Month(1+h/7%12), 1+int(h/13%28), 0, 0, 0, 0, time.UTC).Format(dateLayout)
		nid := fmt.Sprintf("%011d", 10000000000+uint64(h)*7%80000000000)
		tax := fmt.Sprintf("%010d", 1000000000+uint64(h)*13%8000000000)
		pin := fmt.Sprintf("PEN%012d", 100000000000+uint64(h)*17%800000000000)
		dobE, err := enc(lblDOB, dob)
		if err != nil {
			return err
		}
		nidE, err := enc(lblNationalID, nid)
		if err != nil {
			return err
		}
		taxE, err := enc(lblTaxID, tax)
		if err != nil {
			return err
		}
		pinE, err := enc(lblPensionPIN, pin)
		if err != nil {
			return err
		}
		profs = append(profs, prof{e.ID.String(), dobE, nidE, last4(nid), taxE, last4(tax), pinE, last4(pin),
			seedStreets[h%uint32(len(seedStreets))], firstNames[(h/3)%uint32(len(firstNames))] + " " + e.Last, fmt.Sprintf("+234803%07d", h%10000000), rels[h%4]}) // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
		list := seedBanks[e.Country]
		if len(list) == 0 {
			list = seedBanks["NG"]
		}
		acct := fmt.Sprintf("%010d", 2000000000+uint64(h)*29%7000000000)
		acctE, err := enc(lblBank, acct)
		if err != nil {
			return err
		}
		banks = append(banks, bank{e.ID.String(), list[h%uint32(len(list))], bankacct.CodeFor(list[h%uint32(len(list))]), e.First + " " + e.Last, acctE, last4(acct), e.Currency}) // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
	}
	pj, _ := json.Marshal(profs)
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_profiles (tenant_id, employee_id, date_of_birth_enc, national_id_enc, national_id_last4, tax_id_enc, tax_id_last4, pension_pin_enc, pension_pin_last4, address, emergency_contact_name, emergency_contact_phone, emergency_contact_relationship)
		SELECT $1, x.emp::uuid, x.dob, x.nid, x.nidl4, x.tax, x.taxl4, x.pin, x.pinl4, x.address, x.ecname, x.ecphone, x.ecrel
		FROM jsonb_to_recordset($2::jsonb) AS x(emp text, dob text, nid text, nidl4 text, tax text, taxl4 text, pin text, pinl4 text, address text, ecname text, ecphone text, ecrel text)
		ON CONFLICT (tenant_id, employee_id) DO NOTHING`, sc.TenantID, string(pj)); err != nil {
		return fmt.Errorf("seed profiles: %w", err)
	}
	// JSON keys are the Go field names lower-cased by the recordset mapping, so remap explicitly
	return seedBankRows(ctx, db, sc, banks)
}

func seedBankRows(ctx context.Context, db core.DBTX, sc core.SeedCtx, banks any) error {
	bj, _ := json.Marshal(banks)
	_, err := db.ExecContext(ctx, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, status, source)
		SELECT $1, x."Emp"::uuid, x."Code", x."Bank", x."Name", x."Enc", x."L4", x."Ccy", 'active', 'seed'
		FROM jsonb_to_recordset($2::jsonb) AS x("Emp" text, "Bank" text, "Code" text, "Name" text, "Enc" text, "L4" text, "Ccy" text)
		ON CONFLICT DO NOTHING`, sc.TenantID, string(bj))
	if err != nil {
		return fmt.Errorf("seed bank accounts: %w", err)
	}
	return nil
}

func seedDocuments(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	sum := sha256.Sum256(seedPDF)
	sha := hex.EncodeToString(sum[:])
	size := len(seedPDF)
	// contracts: everyone, verified on the start date
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_documents (tenant_id, employee_id, doc_type, name, original_filename, content_type, size_bytes, storage_key, sha256, status, verified_at, created_at)
		SELECT e.tenant_id, e.id, 'contract', 'Employment contract', 'employment-contract.pdf', 'application/pdf', $2, 'tenants/' || e.tenant_id || '/people/documents/seed-contract-' || e.employee_number, $3, 'verified', e.start_date::timestamptz, e.start_date::timestamptz
		FROM employees e WHERE e.tenant_id = $1
		ON CONFLICT (tenant_id, storage_key) DO NOTHING`, sc.TenantID, size, sha); err != nil {
		return fmt.Errorf("seed contracts: %w", err)
	}
	// government ids for about 80 percent: most verified, some pending, expiry spread so a few are due or expired
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_documents (tenant_id, employee_id, doc_type, name, original_filename, content_type, size_bytes, storage_key, sha256, status, expires_at, verified_at, created_at)
		SELECT e.tenant_id, e.id, 'government_id', 'Government ID', 'government-id.pdf', 'application/pdf', $2, 'tenants/' || e.tenant_id || '/people/documents/seed-id-' || e.employee_number, $3,
		  CASE WHEN abs(hashtext(e.employee_number)) % 10 < 7 THEN 'verified' ELSE 'pending' END,
		  current_date + ((abs(hashtext(e.employee_number || 'x')) % 900) - 40),
		  CASE WHEN abs(hashtext(e.employee_number)) % 10 < 7 THEN e.start_date::timestamptz END, e.start_date::timestamptz + interval '1 day'
		FROM employees e WHERE e.tenant_id = $1 AND abs(hashtext(e.employee_number || 'id')) % 10 < 8
		ON CONFLICT (tenant_id, storage_key) DO NOTHING`, sc.TenantID, size, sha); err != nil {
		return fmt.Errorf("seed ids: %w", err)
	}
	// professional certificates for about a quarter
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_documents (tenant_id, employee_id, doc_type, name, original_filename, content_type, size_bytes, storage_key, sha256, status, expires_at, verified_at, created_at)
		SELECT e.tenant_id, e.id, 'certificate', 'Professional certificate', 'certificate.pdf', 'application/pdf', $2, 'tenants/' || e.tenant_id || '/people/documents/seed-cert-' || e.employee_number, $3,
		  'verified', current_date + ((abs(hashtext(e.employee_number || 'c')) % 1200) + 30), now(), e.start_date::timestamptz + interval '30 days'
		FROM employees e WHERE e.tenant_id = $1 AND abs(hashtext(e.employee_number || 'cert')) % 4 = 0
		ON CONFLICT (tenant_id, storage_key) DO NOTHING`, sc.TenantID, size, sha); err != nil {
		return fmt.Errorf("seed certificates: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_document_blobs (tenant_id, document_id, data)
		SELECT d.tenant_id, d.id, $2 FROM employee_documents d WHERE d.tenant_id = $1 AND d.storage_key LIKE '%/seed-%'
		ON CONFLICT DO NOTHING`, sc.TenantID, seedPDF); err != nil {
		return fmt.Errorf("seed blobs: %w", err)
	}
	return nil
}

// seedHistory writes a hire row for everyone and promotions, transfers and manager changes over three years.
func seedHistory(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employment_history WHERE tenant_id = $1`, sc.TenantID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	steps := []string{
		// hired
		`INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, actor_name, applied_at, created_at)
		 SELECT e.tenant_id, e.id, 'hired', 'applied', e.start_date, 'Employee created: joined as ' || e.job_title,
		   jsonb_build_object('job_title', e.job_title, 'source', 'seed'), 'System (seed)', e.start_date::timestamptz, e.start_date::timestamptz
		 FROM employees e WHERE e.tenant_id = $1`,
		// promotions one to two years after joining, for about a third of the people who have been here long enough
		`INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, actor_name, applied_at, created_at)
		 SELECT e.tenant_id, e.id, 'promotion', 'applied', (e.start_date + (365 + abs(hashtext(e.employee_number)) % 300))::date,
		   'Promoted to ' || e.job_title,
		   jsonb_build_object('job_title', jsonb_build_object('from', 'Associate ' || e.job_title, 'to', e.job_title, 'from_label', 'Associate ' || e.job_title, 'to_label', e.job_title)),
		   'Amina Okafor', (e.start_date + (365 + abs(hashtext(e.employee_number)) % 300))::timestamptz, (e.start_date + (365 + abs(hashtext(e.employee_number)) % 300))::timestamptz
		 FROM employees e WHERE e.tenant_id = $1 AND abs(hashtext(e.employee_number || 'p')) % 3 = 0 AND e.start_date + 700 < current_date`,
		// transfers between departments for about one in twelve
		`INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, actor_name, applied_at, created_at)
		 SELECT e.tenant_id, e.id, 'transfer', 'applied', (e.start_date + (180 + abs(hashtext(e.employee_number || 't')) % 200))::date,
		   'Transfer: Department changed from Operations to ' || coalesce(d.name, 'Operations'),
		   jsonb_build_object('department_id', jsonb_build_object('from_label', 'Operations', 'to_label', coalesce(d.name, 'Operations'))),
		   'Amina Okafor', (e.start_date + (180 + abs(hashtext(e.employee_number || 't')) % 200))::timestamptz, (e.start_date + (180 + abs(hashtext(e.employee_number || 't')) % 200))::timestamptz
		 FROM employees e LEFT JOIN departments d ON d.tenant_id = e.tenant_id AND d.id = e.department_id
		 WHERE e.tenant_id = $1 AND abs(hashtext(e.employee_number || 'tr')) % 12 = 0 AND e.start_date + 400 < current_date`,
		// manager changes for about one in fifteen
		`INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, actor_name, applied_at, created_at)
		 SELECT e.tenant_id, e.id, 'manager_change', 'applied', (e.start_date + (90 + abs(hashtext(e.employee_number || 'm')) % 400))::date,
		   'Manager changed to ' || coalesce(m.first_name || ' ' || m.last_name, 'a new manager'),
		   jsonb_build_object('manager_id', jsonb_build_object('to_label', coalesce(m.first_name || ' ' || m.last_name, ''))),
		   'Amina Okafor', (e.start_date + (90 + abs(hashtext(e.employee_number || 'm')) % 400))::timestamptz, (e.start_date + (90 + abs(hashtext(e.employee_number || 'm')) % 400))::timestamptz
		 FROM employees e JOIN employees m ON m.tenant_id = e.tenant_id AND m.id = e.manager_id
		 WHERE e.tenant_id = $1 AND abs(hashtext(e.employee_number || 'mg')) % 15 = 0 AND e.start_date + 200 < current_date`,
	}
	for i, q := range steps {
		if _, err := db.ExecContext(ctx, q, sc.TenantID); err != nil {
			return fmt.Errorf("seed history step %d: %w", i, err)
		}
	}
	return nil
}

func seedChangeRequests(ctx context.Context, db core.DBTX, sc core.SeedCtx, emps []seedEmp) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM change_requests WHERE tenant_id = $1`, sc.TenantID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	byNo := map[string]seedEmp{}
	for _, e := range emps {
		byNo[e.Number] = e
	}
	hr := sc.Users["amina.okafor@cray.test"]
	if sc.TenantSlug == "acme" {
		hr = sc.Users["admin@acme.test"]
	}
	type cr struct {
		no, field, plain, current, status, reason string
		secret                                    bool
		details                                   map[string]any
	}
	var list []cr
	if sc.TenantSlug == "cray" {
		list = []cr{
			{"CRY-0020", "emergency_contact_name", "Folasade Okonkwo", "Ruth Adeyemi", "pending", "", false, nil},
			{"CRY-0033", "address", "17 Bourdillon Road, Ikoyi, Lagos", "5 Awolowo Road, Ikoyi", "pending", "", false, nil},
			{"CRY-0041", "bank_account", "0123456789", "****4321", "pending", "", true, map[string]any{"bank_name": "Zenith Bank", "account_name": "", "currency": "NGN"}},
			{"CRY-0055", "phone", "+2348031234567", "+2348000000055", "pending", "", false, nil},
			{"CRY-0062", "legal_name", "Chiamaka Adaeze Eze", "Chiamaka Eze", "approved", "", false, nil},
			{"CRY-0071", "address", "3 Ngong Road, Nairobi", "9 Ngong Road, Nairobi", "approved", "", false, nil},
			{"CRY-0084", "emergency_contact_phone", "+254712345678", "+254711111111", "rejected", "The number could not be reached; please resubmit.", false, nil},
		}
	} else {
		list = []cr{{"ACM-0003", "address", "22 Baker Street, London", "10 Downing Street, London", "pending", "", false, nil}}
	}
	for _, c := range list {
		e, ok := byNo[c.no]
		if !ok {
			continue
		}
		var plain, enc any
		det := c.details
		if det == nil {
			det = map[string]any{}
		}
		if c.field == "bank_account" {
			det["account_name"] = e.First + " " + e.Last
			s, err := sc.Crypto.EncryptString(sc.TenantID, lblCRValue, c.plain)
			if err != nil {
				return err
			}
			enc = s
		} else {
			plain = c.plain
		}
		dj, _ := json.Marshal(det)
		var decided, decidedBy any
		if c.status != "pending" {
			decided, decidedBy = time.Now().UTC().AddDate(0, 0, -14), hr
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO change_requests (tenant_id, employee_id, field, current_display, new_value, new_value_enc, details, status, reason, decided_by, decided_at, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11, now() - interval '3 days')
			ON CONFLICT DO NOTHING`, sc.TenantID, e.ID, c.field, c.current, plain, enc, dj, c.status, nilIfEmpty(c.reason), decidedBy, decided); err != nil {
			return fmt.Errorf("seed change request %s: %w", c.no, err)
		}
	}
	return nil
}

type seedPlace struct{ State, LGA, City string }

var seedPlaces = map[string][]seedPlace{
	"NG": {{"Lagos", "Ikeja", "Lagos"}, {"Ogun", "Abeokuta South", "Abeokuta"}, {"Oyo", "Ibadan North", "Ibadan"}, {"Kano", "Nassarawa", "Kano"}, {"Rivers", "Port Harcourt", "Port Harcourt"}, {"Kwara", "Ilorin West", "Ilorin"}},
	"KE": {{"Nairobi", "Westlands", "Nairobi"}, {"Mombasa", "Mvita", "Mombasa"}},
	"GH": {{"Greater Accra", "Accra Metropolitan", "Accra"}, {"Ashanti", "Kumasi Metropolitan", "Kumasi"}},
	"CA": {{"Ontario", "Toronto", "Toronto"}},
}

// seedBioData fills the bio fields of seeded profiles that have none yet (idempotent: rows that already have a
// gender are left alone, so HR edits and imports survive a reseed). Demo data only.
func seedBioData(ctx context.Context, db core.DBTX, sc core.SeedCtx, emps []seedEmp) error {
	type bio struct {
		Emp, Gender, Marital, Nat, SoO, LGA, Blood, Geno, Alt, City, State, Res, NokN, NokR, NokP, NokA string
	}
	genders := []string{"male", "female", "female", "male", "other"}
	marital := []string{"single", "married", "married", "single", "divorced", "widowed"}
	blood := []string{"O+", "A+", "B+", "O+", "AB+", "A-", "O-", "B-"}
	geno := []string{"AA", "AA", "AS", "AA", "AS", "AC", "SS"}
	rels := []string{"Spouse", "Parent", "Sibling", "Friend"}
	var out []bio
	for _, e := range emps {
		h := h32(e.Number)
		country := e.Country
		places := seedPlaces[country]
		if len(places) == 0 {
			country, places = "NG", seedPlaces["NG"]
		}
		pl := places[h%uint32(len(places))]
		nok := firstNames[(h/5)%uint32(len(firstNames))] + " " + e.Last
		out = append(out, bio{e.ID.String(), genders[h%uint32(len(genders))], marital[(h/3)%uint32(len(marital))], country, pl.State, pl.LGA,
			blood[(h/7)%uint32(len(blood))], geno[(h/11)%uint32(len(geno))], fmt.Sprintf("+234809%07d", h%10000000), pl.City, pl.State, country,
			nok, rels[(h/2)%4], fmt.Sprintf("+234802%07d", (h/3)%10000000), seedStreets[(h/5)%uint32(len(seedStreets))]}) // #nosec G115 -- demo seed data only
	}
	j, _ := json.Marshal(out)
	_, err := db.ExecContext(ctx, `UPDATE employee_profiles p SET gender = x."Gender", marital_status = x."Marital", nationality = x."Nat", state_of_origin = x."SoO", lga = x."LGA",
			blood_group = x."Blood", genotype = x."Geno", alternate_phone = x."Alt", city = x."City", state = x."State", country_of_residence = x."Res",
			next_of_kin_name = x."NokN", next_of_kin_relationship = x."NokR", next_of_kin_phone = x."NokP", next_of_kin_address = x."NokA", updated_at = now()
		FROM jsonb_to_recordset($2::jsonb) AS x("Emp" text, "Gender" text, "Marital" text, "Nat" text, "SoO" text, "LGA" text, "Blood" text, "Geno" text, "Alt" text,
			"City" text, "State" text, "Res" text, "NokN" text, "NokR" text, "NokP" text, "NokA" text)
		WHERE p.tenant_id = $1 AND p.employee_id = x."Emp"::uuid AND p.gender IS NULL`, sc.TenantID, string(j))
	if err != nil {
		return fmt.Errorf("seed bio data: %w", err)
	}
	return nil
}
