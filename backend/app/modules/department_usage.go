package modules

import "crayhr/app/core"

// registerDepartmentUsages tells core which records point at a department and are not simply moved by the delete flow.
// Deleting a department that any of them still references is refused with 409 (the admin deactivates it instead):
// audiences would otherwise silently widen to everyone, and claims, reviews and survey answers are history.
// Employees and child departments are handled by core itself (reassign_to). Every statement takes $1 tenant, $2 department.
func registerDepartmentUsages() {
	for _, u := range []core.DepartmentUsage{
		{Key: "vacancies", Label: "vacancies", CountSQL: `SELECT count(*)::int FROM vacancies WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "news_audience", Label: "news audience rules", CountSQL: `SELECT count(*)::int FROM news_audience WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "policy_audience", Label: "policy audience rules", CountSQL: `SELECT count(*)::int FROM policy_audience WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "expense_claims", Label: "expense claims", CountSQL: `SELECT count(*)::int FROM expense_claims WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "perf_reviews", Label: "performance reviews", CountSQL: `SELECT count(*)::int FROM perf_reviews WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "survey_responses", Label: "survey responses", CountSQL: `SELECT count(*)::int FROM survey_responses WHERE tenant_id=$1 AND department_id=$2`},
		{Key: "surveys", Label: "surveys that target it", CountSQL: `SELECT count(*)::int FROM surveys WHERE tenant_id=$1 AND target_type='department' AND $2::uuid = ANY(target_ids)`},
		{Key: "learn_assignments", Label: "training assignments", CountSQL: `SELECT count(*)::int FROM learn_assignments WHERE tenant_id=$1 AND target_type='department' AND target_id=$2`},
	} {
		core.RegisterDepartmentUsage(u)
	}
}
