package people_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

var recent = time.Now().AddDate(0, 0, -3).Format("2006-01-02")

func newPerson(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	u := testkit.Unique()
	body := map[string]any{"first_name": "Zed", "last_name": "Test" + u, "email": "zed." + strings.ToLower(u) + "@cray.test", "job_title": "Tester", "start_date": "2026-01-05"}
	for k, v := range extra {
		body[k] = v
	}
	r := send(t, "POST", hrTok(t), "/admin/people", body)
	require.Equal(t, 201, r.Status, string(r.Body))
	return r.Data()
}

func TestAdminListFiltersSortAndCursor(t *testing.T) {
	hr := hrTok(t)
	l := get(t, hr, "/admin/people?limit=25")
	require.Equal(t, 200, l.Status, string(l.Body))
	require.Len(t, l.List(), 25)
	pg := l.JSON()["page"].(map[string]any)
	total := int(pg["total"].(float64))
	require.GreaterOrEqual(t, total, 268, "first page reports the total")
	// every sort walks all rows exactly once
	for _, sort := range []string{"name", "-name", "start_date", "-start_date", "number"} {
		seen, cur, n := map[string]bool{}, "", 0
		for i := 0; i < 20; i++ {
			r := get(t, hr, "/admin/people?limit=100&sort="+sort+"&cursor="+cur)
			require.Equal(t, 200, r.Status, sort+" "+string(r.Body))
			for _, x := range r.List() {
				id := str(x.(map[string]any), "id")
				require.False(t, seen[id], sort+" duplicate")
				seen[id] = true
				n++
			}
			cur, _ = r.JSON()["page"].(map[string]any)["next_cursor"].(string)
			if cur == "" {
				break
			}
		}
		require.Equal(t, total, n, sort)
	}
	// sort order is honoured
	asc := get(t, hr, "/admin/people?limit=5&sort=name").List()
	desc := get(t, hr, "/admin/people?limit=5&sort=-name").List()
	require.LessOrEqual(t, strings.ToLower(str(asc[0].(map[string]any), "last_name")), strings.ToLower(str(asc[4].(map[string]any), "last_name")))
	require.GreaterOrEqual(t, strings.ToLower(str(desc[0].(map[string]any), "last_name")), strings.ToLower(str(desc[4].(map[string]any), "last_name")))
	// filters
	f := get(t, hr, "/admin/people?limit=100&country=NG&status=active")
	require.Equal(t, 200, f.Status)
	require.NotEmpty(t, f.List())
	for _, x := range f.List() {
		m := x.(map[string]any)
		require.Equal(t, "NG", m["country"])
		require.Equal(t, "active", m["status"])
	}
	d := get(t, hr, "/admin/people?limit=100&department=Engineering&include_descendants=false")
	for _, x := range d.List() {
		require.Equal(t, "Engineering", x.(map[string]any)["department"])
	}
	require.NotEmpty(t, d.List())
	m := get(t, hr, "/admin/people?ids="+str(l.List()[0].(map[string]any), "id")+","+str(l.List()[1].(map[string]any), "id"))
	require.Len(t, m.List(), 2)
	// bad inputs
	for _, q := range []string{"sort=salary", "status=weird", "manager_id=x", "ids=a,b", "cursor=zzz", "limit=abc"} {
		require.Equal(t, 422, get(t, hr, "/admin/people?"+q).Status, q)
	}
	require.LessOrEqual(t, len(get(t, hr, "/admin/people?limit=1000").List()), 100)
	// no sensitive field in list rows
	for _, k := range []string{"salary", "date_of_birth", "national_id", "bank", "address"} {
		require.NotContains(t, string(l.Body), k)
	}
}

func TestAdminDetailTabsAndSalaryNeverPresent(t *testing.T) {
	hr := hrTok(t)
	p := findPerson(t, "tunde.bello")
	r := get(t, hr, "/admin/people/"+str(p, "id"))
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	for _, k := range []string{"overview", "job", "documents", "history"} {
		require.Contains(t, d, k)
	}
	// HR holds no payroll grant: no pay block
	require.Nil(t, d["pay"])
	body := strings.ToLower(string(r.Body))
	for _, k := range []string{"salary", "base_pay", "gross", "ctc"} {
		require.NotContains(t, body, k)
	}
	ov := d["overview"].(map[string]any)
	require.Nil(t, ov["date_of_birth"], "the date of birth is masked, never inline")
	require.NotEmpty(t, ov["date_of_birth_masked"])
	require.Regexp(t, `\*+\d{4}$`, ov["national_id_masked"])
	// owner holds payroll:read: pay is a pointer and masked identifiers only
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	o := get(t, owner, "/admin/people/"+str(p, "id"))
	require.Equal(t, 200, o.Status, string(o.Body))
	pay := o.Data()["pay"].(map[string]any)
	require.NotEmpty(t, pay["payroll_link"])
	ob := strings.ToLower(string(o.Body))
	for _, k := range []string{"salary", "base_pay", "gross"} {
		require.NotContains(t, ob, k)
	}
	require.NotRegexp(t, `"\d{10}"`, string(o.Body), "no raw account or tax number")
}

func TestCreatePatchLifecycleAndHistory(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, map[string]any{"department": "Engineering", "location": "Lagos HQ", "employment_type": "full_time"})
	id := str(e, "id")
	require.NotEmpty(t, e["employee_no"])
	require.Equal(t, "Engineering", e["department"])

	// duplicate email, bad email, missing names, unknown fields
	dup := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": "A", "last_name": "B", "email": e["email"]})
	require.Equal(t, 409, dup.Status, string(dup.Body))
	for _, b := range []map[string]any{
		{"first_name": "A", "last_name": "B", "email": "nope"},
		{"first_name": "", "last_name": "B", "email": "a@b.test"},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "employment_type": "slave"},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "start_date": "31/12/2026"},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "tenant_id": "x"},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "manager_id": zeroID},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "entity_id": zeroID},
		{"first_name": "A", "last_name": "B", "email": "a@b.test", "phone": "not a phone"},
	} {
		code := send(t, "POST", hr, "/admin/people", b).Status
		require.Contains(t, []int{404, 422}, code, fmt.Sprint(b))
	}

	// patch: partial update writes history
	pr := send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"job_title": "Senior Tester", "phone": "+2348055550000"})
	require.Equal(t, 200, pr.Status, string(pr.Body))
	require.Equal(t, "Senior Tester", pr.Data()["job_title"])
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"email": "bad"}).Status)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"status": "banana"}).Status)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"manager_id": id}).Status, "no self-management")
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"id": zeroID}).Status, "id is immutable")

	// manager loop is refused
	boss := newPerson(t, nil)
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"manager_id": str(boss, "id")}).Status)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+str(boss, "id"), map[string]any{"manager_id": id}).Status, "cycle")

	// promote and transfer with effective dates
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "", "effective": "2026-06-01"}).Status)
	pm := send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "Lead Tester", "effective": "2026-06-01", "reason": "Great work"})
	require.Equal(t, 200, pm.Status, string(pm.Body))
	require.Equal(t, "Lead Tester", get(t, hr, "/admin/people/"+id).Data()["job_title"])
	tr := send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"department": "Finance", "effective": "2026-07-01"})
	require.Equal(t, 200, tr.Status, string(tr.Body))
	require.Equal(t, "Finance", get(t, hr, "/admin/people/"+id).Data()["department"])
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"effective": "bad"}).Status)

	// a future dated promotion is scheduled, visible in history and can be cancelled
	future := time.Now().AddDate(0, 3, 0).Format("2006-01-02")
	fp := send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "Principal Tester", "effective": future})
	require.Equal(t, 200, fp.Status, string(fp.Body))
	require.Equal(t, "Lead Tester", get(t, hr, "/admin/people/"+id).Data()["job_title"], "not applied yet")
	h := get(t, hr, "/admin/people/"+id+"/history")
	require.Equal(t, 200, h.Status)
	var hid string
	for _, x := range h.List() {
		m := x.(map[string]any)
		if m["state"] == "scheduled" {
			hid = str(m, "id")
		}
	}
	require.NotEmpty(t, hid, string(h.Body))
	require.Equal(t, 204, send(t, "POST", hr, "/admin/people/"+id+"/history/"+hid+"/cancel", nil).Status)
	require.Equal(t, 409, send(t, "POST", hr, "/admin/people/"+id+"/history/"+hid+"/cancel", nil).Status)
	kinds := ""
	for _, x := range get(t, hr, "/admin/people/"+id+"/history").List() {
		kinds += str(x.(map[string]any), "kind") + ","
	}
	for _, k := range []string{"hired", "promotion", "transfer"} {
		require.Contains(t, kinds, k)
	}

	// terminate: validation, state change, repeat is a conflict, reports are counted
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/terminate", map[string]any{"last_day": recent, "reason": "nonsense"}).Status)
	tm := send(t, "POST", hr, "/admin/people/"+str(boss, "id")+"/terminate", map[string]any{"last_day": recent, "reason": "resignation"})
	require.Equal(t, 200, tm.Status, string(tm.Body))
	require.Equal(t, "terminated", get(t, hr, "/admin/people/"+str(boss, "id")).Data()["status_raw"])
	require.Equal(t, 409, send(t, "POST", hr, "/admin/people/"+str(boss, "id")+"/terminate", map[string]any{"last_day": recent, "reason": "resignation"}).Status)
	// terminated people leave the directory but remain in the admin list
	require.NotContains(t, string(get(t, empTok(t), "/directory?limit=100&q=Test"+strings.TrimPrefix(str(boss, "last_name"), "Test")).Body), str(boss, "id"))
	require.Equal(t, 404, get(t, empTok(t), "/directory/"+str(boss, "id")).Status)
	// a future last day puts the person on notice (API: leaving)
	nt := send(t, "POST", hr, "/admin/people/"+id+"/terminate", map[string]any{"last_day": time.Now().AddDate(0, 1, 0).Format("2006-01-02"), "reason": "resignation"})
	require.Equal(t, 200, nt.Status, string(nt.Body))
	require.Equal(t, "leaving", get(t, hr, "/admin/people/"+id).Data()["status"])
}

func TestCreateIsIdempotentAndEmployeeNumbersUnique(t *testing.T) {
	hr := hrTok(t)
	u := strings.ToLower(testkit.Unique())
	body := map[string]any{"first_name": "Idem", "last_name": "Potent", "email": "idem." + u + "@cray.test"}
	key := "idem-" + u
	a := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	b := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people", Token: hr, Body: body, Headers: map[string]string{"Idempotency-Key": key}})
	require.Equal(t, 201, a.Status, string(a.Body))
	require.Equal(t, 201, b.Status, string(b.Body))
	require.Equal(t, str(a.Data(), "id"), str(b.Data(), "id"))
	// same key, different payload is refused
	c := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people", Token: hr, Body: map[string]any{"first_name": "Other", "last_name": "Potent", "email": "o." + u + "@cray.test"}, Headers: map[string]string{"Idempotency-Key": key}})
	require.GreaterOrEqual(t, c.Status, 400)

	// parallel creates never share an employee number
	nums := make(chan string, 8)
	for i := 0; i < 8; i++ {
		i := i
		go func() {
			r := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": "Par", "last_name": "Allel", "email": fmt.Sprintf("par%d.%s@cray.test", i, u)})
			if r.Status != 201 {
				nums <- fmt.Sprintf("ERR %d %s", r.Status, r.Body)
				return
			}
			nums <- str(r.Data(), "employee_no")
		}()
	}
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		n := <-nums
		require.False(t, strings.HasPrefix(n, "ERR"), n)
		require.False(t, seen[n], "duplicate employee number "+n)
		seen[n] = true
	}
}

func TestTerminateRaceHasOneWinner(t *testing.T) {
	hr := hrTok(t)
	id := str(newPerson(t, nil), "id")
	codes := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func() {
			codes <- send(t, "POST", hr, "/admin/people/"+id+"/terminate", map[string]any{"last_day": recent, "reason": "dismissal"}).Status
		}()
	}
	ok := 0
	for i := 0; i < 4; i++ {
		if <-codes == 200 {
			ok++
		}
	}
	require.Equal(t, 1, ok)
}

func TestAdminMutationsAreAudited(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	send(t, "PATCH", hr, "/admin/people/"+str(e, "id"), map[string]any{"job_title": "Audited"})
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	for _, action := range []string{"people.employee.create", "people.employee.update"} {
		r := get(t, owner, "/admin/audit?limit=20&action="+action)
		require.Equal(t, 200, r.Status, string(r.Body))
		require.Contains(t, string(r.Body), str(e, "id"), action)
	}
}

func TestSavedViews(t *testing.T) {
	hr := hrTok(t)
	r := send(t, "POST", hr, "/admin/people/views", map[string]any{"name": "NG engineers " + testkit.Unique(), "sort": "-start_date", "filters": map[string]any{"country": "NG", "dept": "Engineering"}})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := str(r.Data(), "id")
	require.Contains(t, string(get(t, hr, "/admin/people/views").Body), id)
	// views are private to the person who saved them
	require.NotContains(t, string(get(t, testkit.Demo(t, "cray", "owner@cray.test").Access, "/admin/people/views").Body), id)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/views", map[string]any{"name": " ", "sort": "name"}).Status)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/views", map[string]any{"name": "x", "sort": "salary"}).Status)
	require.Equal(t, 404, send(t, "DELETE", testkit.Demo(t, "cray", "owner@cray.test").Access, "/admin/people/views/"+id, nil).Status)
	require.Equal(t, 204, send(t, "DELETE", hr, "/admin/people/views/"+id, nil).Status)
	require.Equal(t, 404, send(t, "DELETE", hr, "/admin/people/views/"+id, nil).Status)
}

func TestAdminProfileAndBankWrites(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	pp := send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{"address": "7 Admin Close, Lekki", "emergency_contact_name": "Mum"})
	require.Equal(t, 200, pp.Status, string(pp.Body))
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{"national_id": "abc"}).Status)
	bk := send(t, "PUT", hr, "/admin/people/"+id+"/bank", map[string]any{"bank_name": "Zenith Bank", "account_name": "Zed " + str(e, "last_name"), "account_number": "0011223344", "currency": "NGN"})
	require.Equal(t, 200, bk.Status, string(bk.Body))
	require.NotContains(t, string(bk.Body), "0011223344")
	require.Equal(t, 422, send(t, "PUT", hr, "/admin/people/"+id+"/bank", map[string]any{"bank_name": "Z", "account_name": "Z", "account_number": "12", "currency": "NGN"}).Status)
	d := get(t, testkit.Demo(t, "cray", "owner@cray.test").Access, "/admin/people/"+id)
	require.NotContains(t, string(d.Body), "0011223344")
	require.Contains(t, string(d.Body), "3344")
}
