package providers

import (
	"context"
	"strings"
)

// ManualTaskProvider covers apps with no usable provisioning API (Notion,
// Figma, Zoom, AWS IAM without a configured role...). Every mutation returns a
// Result carrying a ManualTask for a human to complete.
type ManualTaskProvider struct {
	name  string
	label string
	hint  string
}

// NewManual builds a manual provider with admin console guidance.
func NewManual(name, label, hint string) *ManualTaskProvider {
	return &ManualTaskProvider{name: name, label: label, hint: hint}
}

// ManualProviders are the built-in providers with no API path.
var manualDefs = map[string][2]string{
	"notion":  {"Notion", "Settings > Members (SCIM is Enterprise only)."},
	"figma":   {"Figma", "Admin settings > Members."},
	"zoom":    {"Zoom", "Admin > User Management > Users."},
	"aws_iam": {"AWS IAM Identity Center", "IAM Identity Center > Users. Use least privilege permission sets."},
}

func (m *ManualTaskProvider) Name() string               { return m.name }
func (m *ManualTaskProvider) Capabilities() Capabilities { return Capabilities{} }
func (m *ManualTaskProvider) Test(context.Context) error { return nil }

func (m *ManualTaskProvider) task(kind ActionKind, u UserSpec, g *GroupRef) Result {
	t := manualTaskFor(m.name, kind, u, g)
	if m.label != "" {
		t.Instructions = strings.Replace(t.Instructions, m.name+" admin console", m.label+" admin console", 1)
	}
	if m.hint != "" {
		t.Instructions += " Where: " + m.hint
	}
	return Result{Status: StatusManual, ManualTask: t}
}

func (m *ManualTaskProvider) CreateUser(_ context.Context, u UserSpec) (Result, error) {
	return m.task(ActionCreate, u, nil), nil
}
func (m *ManualTaskProvider) UpdateUser(_ context.Context, u UserSpec) (Result, error) {
	return m.task(ActionUpdate, u, nil), nil
}
func (m *ManualTaskProvider) SuspendUser(_ context.Context, u UserSpec) (Result, error) {
	return m.task(ActionSuspend, u, nil), nil
}
func (m *ManualTaskProvider) ActivateUser(_ context.Context, u UserSpec) (Result, error) {
	return m.task(ActionActivate, u, nil), nil
}
func (m *ManualTaskProvider) DeleteUser(_ context.Context, u UserSpec) (Result, error) {
	return m.task(ActionDelete, u, nil), nil
}
func (m *ManualTaskProvider) AddToGroup(_ context.Context, u UserSpec, g GroupRef) (Result, error) {
	return m.task(ActionAddGroup, u, &g), nil
}
func (m *ManualTaskProvider) RemoveFromGroup(_ context.Context, u UserSpec, g GroupRef) (Result, error) {
	return m.task(ActionRemoveGroup, u, &g), nil
}
func (m *ManualTaskProvider) ListGroups(context.Context) ([]GroupRef, error) { return nil, nil }
