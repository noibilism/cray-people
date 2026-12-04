package core

import (
	"github.com/goravel/framework/contracts/route"
)

// RegisterRoutes mounts the core endpoints on api (rooted at /api/v1).
func RegisterRoutes(api route.Router) {
	// --- public auth (no token) ---
	auth := api.Prefix("/auth")
	auth.Post("/login", Login)
	auth.Post("/refresh", Refresh)
	auth.Post("/logout", Logout)
	auth.Post("/password/forgot", PasswordForgot)
	auth.Post("/password/reset", PasswordReset)
	auth.Post("/mfa/verify", MFAVerify)

	// --- MFA enrolment: an authenticated session OR an enrol-step token ---
	mfa := api.Prefix("/auth/mfa").Middleware(OptionalAuth())
	mfa.Post("/enroll", MFAEnrol)
	mfa.Post("/confirm", MFAConfirm)

	// --- authenticated account endpoints ---
	acct := api.Prefix("/auth").Middleware(RequireAuth())
	acct.Get("/me", AuthMe)
	acct.Post("/password/change", PasswordChange)
	acct.Get("/sessions", Sessions)
	acct.Delete("/sessions/{id}", RevokeSession)

	// --- notifications ---
	me := Me(api)
	me.Get("/notifications", ListNotifications)
	me.Post("/notifications/read-all", MarkAllNotificationsRead)
	me.Post("/notifications/{id}/read", MarkNotificationRead)

	// --- tenant admin core ---
	admin := Admin(api)
	settings := WithPerm(admin, "settings")
	settings.Get("/tenant", GetAdminTenant)
	settings.Patch("/tenant", PatchAdminTenant)
	for _, p := range []struct{ path, key string }{
		{"entities", "entities"}, {"grades", "grades"}, {"locations", "locations"}, {"cost-centres", "cost-centres"},
	} {
		// Reference data is readable by every admin (forms in other modules need it); writes need "settings".
		admin.Get("/"+p.path, RefList(p.key))
		settings.Post("/"+p.path, RefCreate(p.key))
		settings.Patch("/"+p.path+"/{id}", RefUpdate(p.key))
	}
	// Departments are a hierarchy with their own handlers (cycle, depth and delete rules). /tree is registered before /{id}.
	admin.Get("/departments", DeptList)
	admin.Get("/departments/tree", DeptTree)
	admin.Get("/departments/{id}", DeptGet)
	settings.Post("/departments", DeptCreate)
	settings.Patch("/departments/{id}", DeptUpdate)
	settings.Delete("/departments/{id}", DeptDelete)
	settings.Get("/roles", ListRoles)
	settings.Post("/roles", CreateRole)
	settings.Patch("/roles/{id}", UpdateRole)
	settings.Get("/permissions", ListPermissions)
	settings.Get("/users", ListUsers)
	settings.Post("/users", CreateUser)
	settings.Patch("/users/{id}", PatchUser)
	settings.Post("/users/{id}/roles", SetUserRoles)
	settings.Post("/users/{id}/reset-mfa", UserAction("reset-mfa"))
	settings.Post("/users/{id}/lock", UserAction("lock"))
	settings.Post("/users/{id}/unlock", UserAction("unlock"))
	settings.Post("/users/{id}/resend-invite", UserAction("resend-invite"))

	// --- audit viewer (reports module may extend, core owns list + verify) ---
	audit := WithPerm(admin, "audit:read")
	audit.Get("/audit", AuditList)
	audit.Get("/audit/verify", AuditVerify)
}
