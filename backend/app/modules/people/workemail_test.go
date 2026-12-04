package people_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

type fakeMail struct {
	domain    string
	connected bool
	taken     map[string]bool
}

func (f fakeMail) Domain(context.Context, core.DBTX, uuid.UUID) (string, bool, error) {
	return f.domain, f.connected, nil
}
func (f fakeMail) Exists(_ context.Context, _ core.DBTX, _ uuid.UUID, e string) (bool, error) {
	return f.taken[strings.ToLower(e)], nil
}

func TestCreateWorkEmail(t *testing.T) {
	prev := core.WorkEmails
	t.Cleanup(func() { core.WorkEmails = prev })
	hr := hrTok(t)
	first, last := "Zainab", "Quill"+strings.ToUpper(uuid.NewString()[:6])
	lastKey := strings.ToLower(last)

	// names with accents or hyphens become plain letters
	core.WorkEmails = fakeMail{connected: true, domain: "cray.test"}
	acc := send(t, "POST", hr, "/admin/people/work-email/suggest", map[string]any{"first_name": "José", "last_name": "Núñez-Smith"})
	require.Equal(t, 200, acc.Status, string(acc.Body))
	require.Contains(t, string(acc.Body), "jose.nunezsmith@cray.test")
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/work-email/suggest", map[string]any{"first_name": "李", "last_name": "王"}).Status)

	// not connected: asking for a created mailbox is refused with a clear reason
	core.WorkEmails = fakeMail{connected: false}
	r := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last, "create_work_email": true})
	require.Equal(t, 409, r.Status, string(r.Body))
	require.Contains(t, string(r.Body), "Connect Google Workspace")

	// connected: first.last is offered; taken in Google moves on to f.last
	core.WorkEmails = fakeMail{connected: true, domain: "cray.test", taken: map[string]bool{"zainab." + lastKey + "@cray.test": true}}
	s := send(t, "POST", hr, "/admin/people/work-email/suggest", map[string]any{"first_name": first, "last_name": last})
	require.Equal(t, 200, s.Status, string(s.Body))
	opts := s.Data()["options"].([]any)
	require.Equal(t, false, opts[0].(map[string]any)["available"])
	require.Equal(t, "in_google", opts[0].(map[string]any)["reason"])
	require.Equal(t, true, opts[1].(map[string]any)["available"])

	// the system picks the first free address and the person is created with it
	c := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last, "create_work_email": true})
	require.Equal(t, 201, c.Status, string(c.Body))
	require.Equal(t, "z."+lastKey+"@cray.test", c.Data()["email"])

	// the same address again is now taken in HR
	c2 := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last, "create_work_email": true})
	require.Equal(t, 201, c2.Status, string(c2.Body))
	require.Equal(t, "zainab."+lastKey+"2@cray.test", c2.Data()["email"])

	// a typed address must be on the company domain and must not already exist in Google
	bad := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last, "email": "x@other.test", "create_work_email": true})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	clash := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last, "email": "zainab." + lastKey + "@cray.test", "create_work_email": true})
	require.Equal(t, 409, clash.Status, string(clash.Body))

	// neither an email nor the create option: still a validation error
	none := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": first, "last_name": last})
	require.Equal(t, 422, none.Status, string(none.Body))

	// employees cannot ask
	require.Equal(t, 403, send(t, "POST", empTok(t), "/admin/people/work-email/suggest", map[string]any{"first_name": first, "last_name": last}).Status)
}
