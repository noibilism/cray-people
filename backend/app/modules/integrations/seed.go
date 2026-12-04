package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

// SeedOrder places integration seeds after the people foundation (100) and before lifecycle (950).
func (*Module) SeedOrder() int { return 750 }

type seedPackApp struct {
	provider string
	kind     string
	ref      string
	name     string
	approval bool
}

type seedPack struct {
	name, desc, dept string
	baseline         bool
	apps             []seedPackApp
}

var crayPacks = []seedPack{
	{name: "Everyone (baseline)", desc: "Accounts every employee receives on day one", baseline: true, apps: []seedPackApp{
		{"slack", "channel", "general", "#general", false}, {"google_workspace", "group", "all-staff@crayfinance.com", "all-staff", false}}},
	{name: "Engineering", desc: "Source control, issue tracking and read-only cloud access", dept: "Engineering", apps: []seedPackApp{
		{"github", "team", "engineering", "Engineering team", false}, {"jira", "group", "jira-software-users", "Jira Software users", false},
		{"gitlab", "group", "cray/internal", "cray/internal", false}, {"aws_iam", "role", "ReadOnly", "ReadOnly access", true}}},
	{name: "Product and Design", desc: "Design files, wiki and product backlog", dept: "Product", apps: []seedPackApp{
		{"figma", "team", "product-design", "Product design", false}, {"notion", "group", "product-wiki", "Product wiki", false}, {"jira", "group", "product", "Product backlog", false}}},
	{name: "Finance", desc: "Books and finance sites", dept: "Finance", apps: []seedPackApp{
		{"zoho_books", "role", "Accountant", "Accountant role", false}, {"microsoft_365", "group", "finance-sharepoint", "Finance SharePoint", false}}},
	{name: "Customer Success", desc: "Meetings licence and escalation channel", dept: "Customer Success", apps: []seedPackApp{
		{"zoom", "license", "pro", "Zoom Pro", false}, {"slack", "channel", "support-escalations", "#support-escalations", false}}},
	{name: "Compliance and Risk", desc: "Read-only compliance libraries", dept: "Compliance", apps: []seedPackApp{
		{"microsoft_365", "group", "compliance-readonly", "Compliance read-only", false}, {"notion", "group", "compliance-playbook", "Compliance playbook", false}}},
}

var acmePacks = []seedPack{
	{name: "Everyone (baseline)", desc: "Accounts every employee receives on day one", baseline: true, apps: []seedPackApp{
		{"slack", "channel", "general", "#general", false}, {"google_workspace", "group", "all-staff@acme.test", "all-staff", false}}},
	{name: "Finance", desc: "Books access", dept: "Finance", apps: []seedPackApp{{"zoho_books", "role", "Accountant", "Accountant role", false}}},
}

var seedSettings = map[string]map[string]string{
	"google_workspace": {"domain": "crayfinance.com"},
	"github":           {"org": "cray-finance"},
	"gitlab":           {"group": "cray/internal"},
	"zoho_books":       {"organization_id": "60012345678"},
	"microsoft_365":    {"tenant_id": "6f2f0b0e-4c5d-4b52-9a56-6a1f1cb1c001"},
	"figma":            {"team_id": "1100234567"},
	"zoom":             {"account_id": "cray-main"},
	"aws_iam":          {"region": "eu-west-1"},
}

// Seed loads demo connectors (simulated), access packs, accounts and provisioning history for a tenant.
func (*Module) Seed(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	packs := crayPacks
	if sc.TenantSlug != "cray" {
		packs = acmePacks
	}
	if err := seedConnectors(ctx, tx, sc); err != nil {
		return err
	}
	if err := seedPacks(ctx, tx, sc.TenantID, packs); err != nil {
		return err
	}
	if err := seedAccounts(ctx, tx, sc.TenantID); err != nil {
		return err
	}
	if err := seedHistory(ctx, tx, sc); err != nil {
		return err
	}
	return seedUpcoming(ctx, tx, sc.TenantID)
}

func seedConnectors(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	for i, d := range catalogue {
		settings := map[string]string{}
		for k, v := range seedSettings[d.ID] {
			settings[k] = v
		}
		if sc.TenantSlug != "cray" && d.ID == "google_workspace" {
			settings["domain"] = "acme.test"
		}
		sj, _ := json.Marshal(settings)
		if _, err := tx.ExecContext(ctx, `INSERT INTO integration_connectors (tenant_id, provider, status, mode, settings, connected_at, last_test_at, last_test_ok, last_test_message, last_sync_at)
			VALUES ($1,$2,'connected','simulated',$3, now() - interval '90 days', now() - ($4 || ' hours')::interval, true, 'Simulated adapter reachable', now() - ($5 || ' minutes')::interval)
			ON CONFLICT (tenant_id, provider) DO NOTHING`, sc.TenantID, d.ID, sj, fmt.Sprint(6+i*3), fmt.Sprint(20+i*45)); err != nil {
			return err
		}
	}
	return nil
}

func seedPacks(ctx context.Context, tx core.DBTX, tenantID uuid.UUID, packs []seedPack) error {
	for _, p := range packs {
		var id uuid.UUID
		err := tx.QueryRowContext(ctx, `WITH ins AS (
				INSERT INTO integration_access_packs (tenant_id, name, description, department, baseline) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (tenant_id, lower(name)) DO NOTHING RETURNING id)
			SELECT id FROM ins UNION ALL SELECT id FROM integration_access_packs WHERE tenant_id=$1 AND lower(name)=lower($2) LIMIT 1`, tenantID, p.name, p.desc, p.dept, p.baseline).Scan(&id)
		if err != nil {
			return err
		}
		byProv := map[string][]providers.AccessItem{}
		appr := map[string]bool{}
		var order []string
		for _, a := range p.apps {
			if _, ok := byProv[a.provider]; !ok {
				order = append(order, a.provider)
			}
			byProv[a.provider] = append(byProv[a.provider], providers.AccessItem{Kind: a.kind, Ref: a.ref, Name: a.name})
			appr[a.provider] = appr[a.provider] || a.approval
		}
		for _, prov := range order {
			raw, _ := json.Marshal(byProv[prov])
			if _, err := tx.ExecContext(ctx, `INSERT INTO integration_pack_apps (tenant_id, pack_id, provider, items, approval_required) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (tenant_id, pack_id, provider) DO NOTHING`, tenantID, id, prov, raw, appr[prov]); err != nil {
				return err
			}
		}
	}
	return nil
}

// seedAccounts creates the managed accounts people already hold: the baseline pack for everyone who has started
// plus the department packs. One set based insert, deterministic ids.
func seedAccounts(ctx context.Context, tx core.DBTX, tenantID uuid.UUID) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items, last_action_at, updated_at)
		SELECT e.tenant_id, e.id, m.provider,
		  CASE m.provider WHEN 'slack' THEN 'U' || upper(substr(md5(e.id::text || m.provider), 1, 10))
		       ELSE (10000000 + (('x' || substr(md5(e.id::text || m.provider), 1, 7))::bit(28)::int % 80000000))::text END,
		  'active', coalesce(m.items, '[]'::jsonb), e.start_date::timestamptz + interval '8 hours', e.start_date::timestamptz + interval '8 hours'
		FROM employees e
		LEFT JOIN (SELECT dp.tenant_id, dp.id, dp.names[1] AS name FROM department_paths dp) d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		JOIN LATERAL (
		  SELECT 'slack'::text AS provider, '[{"kind":"channel","ref":"general","name":"#general"}]'::jsonb AS items
		  UNION ALL SELECT 'google_workspace', '[{"kind":"group","ref":"all-staff@crayfinance.com","name":"all-staff"}]'::jsonb
		  UNION ALL SELECT p, NULL FROM unnest(CASE d.name
		      WHEN 'Engineering' THEN ARRAY['github','jira','gitlab']
		      WHEN 'Product' THEN ARRAY['figma','notion','jira']
		      WHEN 'Finance' THEN ARRAY['zoho_books','microsoft_365']
		      WHEN 'Customer Success' THEN ARRAY['zoom']
		      WHEN 'Compliance' THEN ARRAY['microsoft_365','notion']
		      ELSE ARRAY[]::text[] END) AS p
		) m ON true
		WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND e.start_date <= current_date
		ON CONFLICT (tenant_id, employee_id, provider) DO NOTHING`, tenantID)
	return err
}

// seedHistory writes ~600 completed joiner actions for the most recent starters, plus the demo story:
// two failed Jira syncs, three manual tasks, two grants awaiting approval and a trail of recent grants.
func seedHistory(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	tid := sc.TenantID
	n := 120
	if sc.TenantSlug != "cray" {
		n = 4
	}
	// 5 completed actions per starter: slack create, grant, activate; google create, activate.
	_, err := tx.ExecContext(ctx, `
	WITH emps AS (
	  SELECT e.id, e.first_name, e.last_name, e.work_email, e.start_date, e.job_title, en.code AS entity, coalesce(d.name,'') AS dept,
	         row_number() OVER (ORDER BY e.start_date DESC, e.employee_number) AS rn
	  FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
	  LEFT JOIN (SELECT dp.tenant_id, dp.id, dp.names[1] AS name FROM department_paths dp) d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
	  WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND e.start_date <= current_date),
	steps(seq, provider, kind, title, hrs) AS (VALUES
	  (1,'slack','create','Create account in Slack', -72),
	  (2,'slack','add_group','Add to #general in Slack', -72),
	  (3,'slack','activate','Activate account in Slack', 0),
	  (4,'google_workspace','create','Create account in Google Workspace', -72),
	  (5,'google_workspace','activate','Activate account in Google Workspace', 0))
	INSERT INTO integration_actions (tenant_id, idempotency_key, employee_id, person_name, person_email, provider, kind, event_kind, anchor_date, title, status,
	    user_spec, group_ref, depends_on, run_at, next_attempt_at, attempts, external_id, simulated, reason, started_at, finished_at, created_at, updated_at)
	SELECT $1, 'seed-' || md5(e.id::text || s.provider || s.kind), e.id, e.first_name || ' ' || e.last_name, e.work_email, s.provider, s.kind, 'joiner', e.start_date, s.title, 'done',
	    jsonb_build_object('email', e.work_email, 'first_name', e.first_name, 'last_name', e.last_name, 'display_name', e.first_name || ' ' || e.last_name, 'entity', e.entity, 'department', e.dept, 'role', e.job_title),
	    CASE s.kind WHEN 'add_group' THEN '{"id":"general","name":"#general","kind":"channel"}'::jsonb END,
	    '{}'::text[],
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval,
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval,
	    1, md5(e.id::text || s.provider), true, 'joiner: provisioned by access pack',
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval,
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval + interval '2 minutes',
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval - interval '1 minute',
	    (e.start_date::timestamptz + interval '8 hours') + (s.hrs || ' hours')::interval + interval '2 minutes'
	FROM emps e CROSS JOIN steps s WHERE e.rn <= $2
	ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`, tid, n)
	if err != nil {
		return err
	}
	if sc.TenantSlug != "cray" {
		return nil
	}
	// Recent grants for engineers and others over the last 4 weeks (movers and ad hoc requests).
	_, err = tx.ExecContext(ctx, `
	WITH pick AS (
	  SELECT e.id, e.first_name, e.last_name, e.work_email, e.job_title, en.code AS entity, coalesce(d.name,'') AS dept,
	         row_number() OVER (ORDER BY e.employee_number) AS rn
	  FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
	  JOIN (SELECT dp.tenant_id, dp.id, dp.names[1] AS name FROM department_paths dp) d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
	  WHERE e.tenant_id=$1 AND e.status='active' AND d.name IN ('Engineering','Product','Finance','Compliance') AND e.start_date < current_date - 120),
	steps(seq, provider, ref, gname, kind) AS (VALUES
	  (1,'github','engineering','Engineering team','add_group'),
	  (2,'jira','jira-software-users','Jira Software users','add_group'),
	  (3,'gitlab','cray/internal','cray/internal','add_group'),
	  (4,'microsoft_365','finance-sharepoint','Finance SharePoint','add_group'))
	INSERT INTO integration_actions (tenant_id, idempotency_key, employee_id, person_name, person_email, provider, kind, event_kind, anchor_date, title, status,
	    user_spec, group_ref, depends_on, run_at, next_attempt_at, attempts, external_id, simulated, reason, started_at, finished_at, created_at, updated_at)
	SELECT $1, 'seed-recent-' || md5(p.id::text || s.provider || s.ref), p.id, p.first_name || ' ' || p.last_name, p.work_email, s.provider, s.kind, 'mover', (current_date - (((p.rn * 3) % 28)::int)),
	    'Add to ' || s.gname || ' in ' || CASE s.provider WHEN 'github' THEN 'GitHub' WHEN 'jira' THEN 'Jira and Confluence' WHEN 'gitlab' THEN 'GitLab' ELSE 'Microsoft 365' END, 'done',
	    jsonb_build_object('email', p.work_email, 'first_name', p.first_name, 'last_name', p.last_name, 'display_name', p.first_name || ' ' || p.last_name, 'entity', p.entity, 'department', p.dept, 'role', p.job_title),
	    jsonb_build_object('id', s.ref, 'name', s.gname, 'kind', CASE s.provider WHEN 'github' THEN 'team' ELSE 'group' END),
	    '{}'::text[],
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval,
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval,
	    1, md5(p.id::text || s.provider), true, 'mover: new pack access',
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval,
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval + interval '90 seconds',
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval - interval '1 minute',
	    now() - ((p.rn * 3) % 28 || ' days')::interval - (p.rn % 9 || ' hours')::interval + interval '90 seconds'
	FROM pick p JOIN steps s ON (s.provider='github' AND p.dept='Engineering' AND p.rn % 2 = 0)
	   OR (s.provider='jira' AND p.dept IN ('Engineering','Product') AND p.rn % 2 = 1)
	   OR (s.provider='gitlab' AND p.dept='Engineering' AND p.rn % 3 = 0)
	   OR (s.provider='microsoft_365' AND p.dept='Finance')
	WHERE p.rn <= 60
	ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`, tid)
	if err != nil {
		return err
	}
	return seedStory(ctx, tx, tid)
}

// seedStory adds the dashboard story: 2 failed Jira syncs, 3 manual tasks, 2 grants awaiting approval.
func seedStory(ctx context.Context, tx core.DBTX, tid uuid.UUID) error {
	type story struct {
		key, provider, kind, event, title, status, errText string
		offset                                             int // which engineer (row number among engineers)
		daysAgo                                            float64
		attempts                                           int
	}
	stories := []story{
		{"jira-sync-1", "jira", "add_group", "mover", "Add to Jira Software users in Jira and Confluence", "failed", "jira add_group: transient failure (http 503): upstream timed out after 3 retries", 1, 2, 5},
		{"jira-sync-2", "jira", "add_group", "mover", "Add to Product backlog in Jira and Confluence", "failed", "jira add_group: auth failed (http 401): SCIM token was rejected", 2, 1, 1},
		{"manual-zoom", "zoom", "create", "mover", "Create account in Zoom", "manual", "", 3, 3, 1},
		{"manual-notion", "notion", "create", "mover", "Create account in Notion", "manual", "", 4, 2, 1},
		{"manual-aws", "aws_iam", "add_group", "mover", "Grant access in AWS IAM Identity Center", "manual", "", 5, 1, 1},
		{"approval-aws-1", "aws_iam", "add_group", "mover", "Add to ReadOnly access in AWS IAM Identity Center", "awaiting_approval", "", 6, 0.2, 0},
		{"approval-aws-2", "aws_iam", "add_group", "mover", "Add to ReadOnly access in AWS IAM Identity Center", "awaiting_approval", "", 7, 0.1, 0},
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id, e.first_name, e.last_name, e.work_email, e.job_title, en.code, d.name
		FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id JOIN (SELECT dp.tenant_id, dp.id, dp.names[1] AS name FROM department_paths dp) d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE e.tenant_id=$1 AND e.status='active' AND d.name='Engineering' AND e.start_date < current_date - 120 ORDER BY e.employee_number LIMIT 12`, tid)
	if err != nil {
		return err
	}
	type eng struct {
		id                                      uuid.UUID
		first, last, email, title, entity, dept string
	}
	var engs []eng
	for rows.Next() {
		var e eng
		if err := rows.Scan(&e.id, &e.first, &e.last, &e.email, &e.title, &e.entity, &e.dept); err != nil {
			rows.Close()
			return err
		}
		engs = append(engs, e)
	}
	rows.Close()
	if len(engs) < 8 {
		return nil
	}
	for _, s := range stories {
		e := engs[s.offset]
		spec, _ := json.Marshal(providers.UserSpec{Email: e.email, FirstName: e.first, LastName: e.last, DisplayName: e.first + " " + e.last, Entity: e.entity, Department: e.dept, Role: e.title})
		var grp any
		if s.kind == "add_group" {
			g, _ := json.Marshal(providers.GroupRef{ID: "seed-" + s.key, Name: "Access", Kind: "group"})
			grp = g
		}
		at := time.Now().UTC().Add(-time.Duration(s.daysAgo * 24 * float64(time.Hour)))
		var fin any
		if s.status == "failed" || s.status == "manual" {
			fin = at.Add(2 * time.Minute)
		}
		var actionID uuid.UUID
		err := tx.QueryRowContext(ctx, `INSERT INTO integration_actions (tenant_id, idempotency_key, employee_id, person_name, person_email, provider, kind, event_kind, anchor_date, title, status, manual,
				user_spec, group_ref, depends_on, run_at, next_attempt_at, attempts, last_error, reason, started_at, finished_at, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'{}',$15,$15,$16,$17,'seeded story',$15,$18,$15,$15)
			ON CONFLICT (tenant_id, idempotency_key) DO UPDATE SET updated_at=integration_actions.updated_at RETURNING id`,
			tid, "seed-story-"+s.key, e.id, e.first+" "+e.last, e.email, s.provider, s.kind, s.event, at.Format("2006-01-02"), s.title, s.status, s.status == "manual",
			spec, grp, at, s.attempts, s.errText, fin).Scan(&actionID)
		if err != nil {
			return err
		}
		if s.status == "manual" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO integration_manual_tasks (tenant_id, provider, title, instructions, employee_id, person_name, person_email, action_id, due_date)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8, current_date + $9::int) ON CONFLICT (tenant_id, action_id) WHERE action_id IS NOT NULL DO NOTHING`,
				tid, s.provider, s.title+" for "+e.email,
				"No provisioning API is configured for this app. Sign in to its admin console and complete the request for "+e.first+" "+e.last+" ("+e.email+"). Mark the task done once complete.",
				e.id, e.first+" "+e.last, e.email, actionID, 3+s.offset%3); err != nil {
				return err
			}
		}
	}
	return nil
}

// seedUpcoming plans real joiner provisioning for everyone whose start date is still ahead, using the planner
// and the packs above (so the onboarding screens show scheduled create and activate actions).
func seedUpcoming(ctx context.Context, tx core.DBTX, tenantID uuid.UUID) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, start_date FROM employees WHERE tenant_id=$1 AND status='onboarding' ORDER BY employee_number`, tenantID)
	if err != nil {
		return err
	}
	type emp struct {
		id uuid.UUID
		sd time.Time
	}
	var list []emp
	for rows.Next() {
		var e emp
		if err := rows.Scan(&e.id, &e.sd); err != nil {
			rows.Close()
			return err
		}
		list = append(list, e)
	}
	rows.Close()
	for _, e := range list {
		if _, err := Plan(ctx, tx, tenantID, PlanRequest{EmployeeID: e.id, Kind: providers.EventJoiner, Date: e.sd}); err != nil {
			return err
		}
	}
	return nil
}
