// Package modules is the ONLY place that lists feature modules. Adding a module
// means adding one line to All.
package modules

import (
	"crayhr/app/core"
	"crayhr/app/modules/assets"
	"crayhr/app/modules/benefits"
	"crayhr/app/modules/career"
	"crayhr/app/modules/content"
	"crayhr/app/modules/expenses"
	"crayhr/app/modules/integrations"
	"crayhr/app/modules/learning"
	"crayhr/app/modules/lifecycle"
	"crayhr/app/modules/payroll"
	"crayhr/app/modules/people"
	"crayhr/app/modules/performance"
	"crayhr/app/modules/platform"
	"crayhr/app/modules/recruitment"
	"crayhr/app/modules/reports"
	"crayhr/app/modules/surveys"
	"crayhr/app/modules/timeoff"
)

// All returns every module (platform first, then the 15 feature modules).
func All() []core.Module {
	return []core.Module{
		platform.New(),
		people.New(),
		timeoff.New(),
		payroll.New(),
		benefits.New(),
		expenses.New(),
		recruitment.New(),
		performance.New(),
		learning.New(),
		career.New(),
		surveys.New(),
		assets.New(),
		integrations.New(),
		lifecycle.New(),
		content.New(),
		reports.New(),
	}
}

// Install registers All with core (migrations, seeds, permissions).
func Install() {
	core.SetModules(All())
	wire()
}
