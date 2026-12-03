package content_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func newPost(t testing.TB, token string, body map[string]any) string {
	t.Helper()
	b := map[string]any{"kind": "post", "body": "Hello " + testkit.Unique()}
	for k, v := range body {
		b[k] = v
	}
	r := api(t, "POST", "/feed/posts", token, b)
	require.Equal(t, 201, r.Status, string(r.Body))
	return idOf(r)
}

// findItem returns the feed item with the given id (newest 100 of the kind).
func findItem(t testing.TB, token, kind, id string) map[string]any {
	t.Helper()
	for _, x := range api(t, "GET", "/feed?kind="+kind+"&limit=100", token, nil).List() {
		if m := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	t.Fatalf("feed item %s not found", id)
	return nil
}

func TestFeedShapeFiltersAndPaging(t *testing.T) {
	a := login(t)
	r := api(t, "GET", "/feed?limit=10", a.emp.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Len(t, r.List(), 10)
	kinds := map[string]bool{}
	for _, x := range r.List() {
		m := x.(map[string]any)
		kinds[m["kind"].(string)] = true
		for _, k := range []string{"id", "kind", "author", "reaction_count", "reacted", "comment_count", "comments", "published_at"} {
			require.Contains(t, m, k, "feed item is missing %s", k)
		}
	}
	require.NotEmpty(t, r.JSON()["page"].(map[string]any)["next_cursor"])
	require.Equal(t, true, r.JSON()["meta"].(map[string]any)["can_post"])

	// cursor paging walks the whole feed without repeats
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		path := "/feed?limit=20"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		p := api(t, "GET", path, a.emp.Access, nil)
		require.Equal(t, 200, p.Status, string(p.Body))
		for _, id := range ids(p.List()) {
			require.False(t, seen[id], "repeated %s", id)
			seen[id] = true
		}
		pages++
		cursor, _ = p.JSON()["page"].(map[string]any)["next_cursor"].(string)
		if cursor == "" || pages > 30 {
			break
		}
	}
	require.Greater(t, len(seen), 60, "30 news posts and 45 colleague posts are seeded")

	for _, k := range []string{"news", "post", "kudos", "question", "poll"} {
		f := api(t, "GET", "/feed?kind="+k+"&limit=50", a.emp.Access, nil)
		require.Equal(t, 200, f.Status, string(f.Body))
		require.NotEmpty(t, f.List(), k)
		for _, x := range f.List() {
			require.Equal(t, k, x.(map[string]any)["kind"])
		}
	}
	require.Equal(t, 422, api(t, "GET", "/feed?kind=weird", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/feed?cursor=nope", a.emp.Access, nil).Status)
	require.Equal(t, 401, api(t, "GET", "/feed", "", nil).Status)
	capped := api(t, "GET", "/feed?limit=500", a.emp.Access, nil)
	require.LessOrEqual(t, len(capped.List()), 100)
	// a poll carries its options and tallies
	for _, x := range api(t, "GET", "/feed?kind=poll&limit=50", a.emp.Access, nil).List() {
		poll := x.(map[string]any)["poll"].(map[string]any)
		require.GreaterOrEqual(t, len(poll["options"].([]any)), 2)
		require.Contains(t, poll, "closes_at")
		require.Contains(t, poll, "my_vote")
	}
}

func TestPostReactCommentFlow(t *testing.T) {
	a := login(t)
	pid := newPost(t, a.it.Access, map[string]any{"body": "Launch day!"})
	require.Equal(t, false, findItem(t, a.emp.Access, "post", pid)["mine"])
	require.Equal(t, true, findItem(t, a.it.Access, "post", pid)["mine"])

	// react toggles
	r1 := api(t, "POST", "/feed/posts/"+pid+"/react", a.emp.Access, map[string]any{})
	require.Equal(t, 200, r1.Status, string(r1.Body))
	require.Equal(t, true, r1.Data()["reacted"])
	require.EqualValues(t, 1, r1.Data()["reaction_count"])
	r2 := api(t, "POST", "/feed/posts/"+pid+"/react", a.hr.Access, map[string]any{"kind": "celebrate"})
	require.EqualValues(t, 2, r2.Data()["reaction_count"])
	r3 := api(t, "POST", "/feed/posts/"+pid+"/react", a.emp.Access, map[string]any{})
	require.Equal(t, false, r3.Data()["reacted"])
	require.EqualValues(t, 1, r3.Data()["reaction_count"])
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/react", a.emp.Access, map[string]any{"kind": "boo"}).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/react", a.emp.Access, map[string]any{"extra": 1}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+uuid.NewString()+"/react", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/nope/react", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 401, api(t, "POST", "/feed/posts/"+pid+"/react", "", map[string]any{}).Status)

	// comments
	c := api(t, "POST", "/feed/posts/"+pid+"/comment", a.emp.Access, map[string]any{"body": "Congrats team"})
	require.Equal(t, 201, c.Status, string(c.Body))
	cid := c.Data()["id"].(string)
	require.EqualValues(t, 1, c.JSON()["comment_count"])
	require.Equal(t, true, c.Data()["mine"])
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/comment", a.emp.Access, map[string]any{"body": "  "}).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/comment", a.emp.Access, map[string]any{"body": string(make([]byte, 1001))}).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/comment", a.emp.Access, map[string]any{"body": "x", "author_employee_id": uuid.NewString()}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+uuid.NewString()+"/comment", a.emp.Access, map[string]any{"body": "x"}).Status)
	// the author is told, and the feed item now lists the comment
	require.Positive(t, notificationCount(t, "feed.comment", "%commented on your post"))
	item := findItem(t, a.emp.Access, "post", pid)
	require.EqualValues(t, 1, item["comment_count"])
	require.Contains(t, item["comments"].([]any)[0].(map[string]any)["body"], "Congrats")
	list := api(t, "GET", "/feed/posts/"+pid+"/comments?limit=1", a.hr.Access, nil)
	require.Equal(t, 200, list.Status, string(list.Body))
	require.Len(t, list.List(), 1)
	require.Equal(t, false, list.List()[0].(map[string]any)["mine"])

	// IDOR: somebody else's comment or post can not be deleted by an employee
	require.Equal(t, 404, api(t, "DELETE", "/feed/comments/"+cid, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/feed/posts/"+pid, a.emp.Access, nil).Status)
	require.Equal(t, 204, api(t, "DELETE", "/feed/comments/"+cid, a.emp.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/feed/comments/"+cid, a.emp.Access, nil).Status)
	require.Empty(t, api(t, "GET", "/feed/posts/"+pid+"/comments", a.hr.Access, nil).List())
	require.Equal(t, 204, api(t, "DELETE", "/feed/posts/"+pid, a.it.Access, nil).Status)
	require.False(t, contains(api(t, "GET", "/feed?limit=100", a.emp.Access, nil).List(), pid))
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+pid+"/react", a.emp.Access, map[string]any{}).Status, "removed posts are gone")

	// cross tenant: Acme can neither see nor touch Cray's posts
	pid2 := newPost(t, a.it.Access, nil)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+pid2+"/react", a.acmeEmp.Access, map[string]any{}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+pid2+"/comment", a.acmeEmp.Access, map[string]any{"body": "x"}).Status)
	require.Equal(t, 404, api(t, "GET", "/feed/posts/"+pid2+"/comments", a.acmeEmp.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/feed/posts/"+pid2, a.acmeEmp.Access, nil).Status)
	require.False(t, contains(api(t, "GET", "/feed?limit=100", a.acmeEmp.Access, nil).List(), pid2))
}

func TestCreatePostValidationKudosAndPolls(t *testing.T) {
	a := login(t)
	bad := func(body map[string]any) {
		t.Helper()
		r := api(t, "POST", "/feed/posts", a.emp.Access, body)
		require.Equal(t, 422, r.Status, "%v -> %s", body, r.Body)
	}
	bad(map[string]any{"kind": "post"})
	bad(map[string]any{"kind": "post", "body": "  "})
	bad(map[string]any{"kind": "banner", "body": "x"})
	bad(map[string]any{"kind": "post", "body": string(make([]byte, 2001))})
	bad(map[string]any{"kind": "post", "body": "nul\x00"})
	bad(map[string]any{"kind": "post", "body": "x", "tenant_id": uuid.NewString()})
	bad(map[string]any{"kind": "post", "body": "x", "options": []string{"a", "b"}})
	bad(map[string]any{"kind": "post", "body": "x", "to_employee_id": uuid.NewString()})
	bad(map[string]any{"kind": "poll", "body": "x"})
	bad(map[string]any{"kind": "poll", "body": "x", "options": []string{"only"}})
	bad(map[string]any{"kind": "poll", "body": "x", "options": []string{"a", "a"}})
	bad(map[string]any{"kind": "poll", "body": "x", "options": []string{"1", "2", "3", "4", "5", "6", "7"}})
	bad(map[string]any{"kind": "poll", "body": "x", "options": []string{"a", "b"}, "closes_at": "yesterday"})
	bad(map[string]any{"kind": "poll", "body": "x", "options": []string{"a", "b"}, "closes_at": time.Now().Add(-time.Hour).Format(time.RFC3339)})
	bad(map[string]any{"kind": "kudos", "body": "x", "to_employee_id": "nope"})
	require.Equal(t, 422, api(t, "POST", "/feed/posts", a.emp.Access, map[string]any{"kind": "kudos", "body": "x", "to_employee_id": uuid.NewString()}).Status, "unknown colleague")

	// kudos to a colleague notifies them
	hrEmp := employeeOf(t, tenant, "amina.okafor@cray.test")
	k := api(t, "POST", "/feed/posts", a.emp.Access, map[string]any{"kind": "kudos", "body": "Thanks for the help " + testkit.Unique(), "to_employee_id": hrEmp.String()})
	require.Equal(t, 201, k.Status, string(k.Body))
	require.Positive(t, notificationCount(t, "feed.kudos", "%sent you kudos"))
	kf := findItem(t, a.hr.Access, "kudos", idOf(k))
	require.NotNil(t, kf["to"])

	// polls: options, one vote each, no changing, closing
	closes := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	pr := api(t, "POST", "/feed/posts", a.hr.Access, map[string]any{"kind": "poll", "body": "Lunch? " + testkit.Unique(), "options": []string{"Pizza", "Salad", "Soup"}, "closes_at": closes})
	require.Equal(t, 201, pr.Status, string(pr.Body))
	pid := idOf(pr)
	item := findItem(t, a.emp.Access, "poll", pid)
	opts := item["poll"].(map[string]any)["options"].([]any)
	require.Len(t, opts, 3)
	o1, o2 := opts[0].(map[string]any)["id"].(string), opts[1].(map[string]any)["id"].(string)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{}).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": "nope"}).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": uuid.NewString()}).Status, "not an option of this poll")
	v := api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": o1})
	require.Equal(t, 200, v.Status, string(v.Body))
	poll := v.Data()["poll"].(map[string]any)
	require.EqualValues(t, 1, poll["total_votes"])
	require.Equal(t, o1, poll["my_vote"])
	again := api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": o1})
	require.Equal(t, 200, again.Status, "repeating the same vote is harmless")
	require.EqualValues(t, 1, again.Data()["poll"].(map[string]any)["total_votes"])
	require.Equal(t, 409, api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": o2}).Status, "a vote cannot be changed")
	require.Equal(t, 200, api(t, "POST", "/feed/posts/"+pid+"/vote", a.hr.Access, map[string]any{"option_id": o2}).Status)
	// voting on something that is not a poll
	plain := newPost(t, a.emp.Access, nil)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+plain+"/vote", a.emp.Access, map[string]any{"option_id": o1}).Status)
	// another tenant's poll
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+pid+"/vote", a.acmeEmp.Access, map[string]any{"option_id": o1}).Status)
	// a closed poll rejects votes
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, `UPDATE feed_posts SET poll_closes_at = now() - interval '1 minute' WHERE id=$1`, pid)
		return err
	})
	require.Equal(t, 409, api(t, "POST", "/feed/posts/"+pid+"/vote", a.it.Access, map[string]any{"option_id": o1}).Status)
}

func TestConcurrentVotesCountOncePerEmployee(t *testing.T) {
	a := login(t)
	pr := api(t, "POST", "/feed/posts", a.hr.Access, map[string]any{"kind": "poll", "body": "Race " + testkit.Unique(), "options": []string{"A", "B"}})
	require.Equal(t, 201, pr.Status, string(pr.Body))
	pid := idOf(pr)
	item := findItem(t, a.emp.Access, "poll", pid)
	opts := item["poll"].(map[string]any)["options"].([]any)
	oa, ob := opts[0].(map[string]any)["id"].(string), opts[1].(map[string]any)["id"].(string)
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o := oa
			if i%2 == 1 {
				o = ob
			}
			codes[i] = api(t, "POST", "/feed/posts/"+pid+"/vote", a.emp.Access, map[string]any{"option_id": o}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		require.Contains(t, []int{200, 409}, c)
		if c == 200 {
			ok++
		}
	}
	require.GreaterOrEqual(t, ok, 1)
	var votes int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM feed_poll_votes WHERE post_id=$1`, pid).Scan(&votes)
	})
	require.Equal(t, 1, votes, "one employee, one vote, whatever the interleaving")
}

func TestPostCreationIsIdempotentAndWritesNeedAnEmployeeRecord(t *testing.T) {
	a := login(t)
	key := "post-" + testkit.Unique()
	body := map[string]any{"kind": "post", "body": "Once " + testkit.Unique()}
	p1 := api(t, "POST", "/feed/posts", a.emp.Access, body, "Idempotency-Key", key)
	p2 := api(t, "POST", "/feed/posts", a.emp.Access, body, "Idempotency-Key", key)
	require.Equal(t, 201, p1.Status, string(p1.Body))
	require.Equal(t, idOf(p1), idOf(p2))
	require.Equal(t, "true", p2.Header.Get("Idempotent-Replayed"))

	// a login without an employee record can read but not write
	email, pw := testkit.NewUser(t, tenant, "employee")
	tk := testkit.Login(t, tenant, email, pw)
	require.Equal(t, 200, api(t, "GET", "/feed?limit=3", tk.Access, nil).Status)
	require.Equal(t, 403, api(t, "POST", "/feed/posts", tk.Access, map[string]any{"kind": "post", "body": "hi"}).Status)
	require.Equal(t, 403, api(t, "POST", "/feed/posts/"+idOf(p1)+"/react", tk.Access, map[string]any{}).Status)
	require.Equal(t, 403, api(t, "POST", "/feed/posts/"+idOf(p1)+"/comment", tk.Access, map[string]any{"body": "x"}).Status)
	require.Equal(t, 403, api(t, "POST", "/feed/posts/"+idOf(p1)+"/report", tk.Access, map[string]any{}).Status)
	w := api(t, "GET", "/feed/widgets", tk.Access, nil)
	require.Equal(t, 200, w.Status, string(w.Body))
}

func TestModerationReportsRemovalAndPinning(t *testing.T) {
	a := login(t)
	pid := newPost(t, a.it.Access, map[string]any{"body": "Spammy " + testkit.Unique()})
	cm := api(t, "POST", "/feed/posts/"+pid+"/comment", a.hr.Access, map[string]any{"body": "buy now"})
	cid := cm.Data()["id"].(string)

	// reporting: validation, duplicates, anonymous, unknown
	require.Equal(t, 202, api(t, "POST", "/feed/posts/"+pid+"/report", a.emp.Access, map[string]any{"reason": "spam"}).Status)
	require.Equal(t, 202, api(t, "POST", "/feed/posts/"+pid+"/report", a.emp.Access, map[string]any{"reason": "spam again"}).Status, "reporting twice is harmless")
	require.Equal(t, 202, api(t, "POST", "/feed/comments/"+cid+"/report", a.emp.Access, nil).Status)
	require.Equal(t, 422, api(t, "POST", "/feed/posts/"+pid+"/report", a.hr.Access, map[string]any{"reason": string(make([]byte, 501))}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+uuid.NewString()+"/report", a.hr.Access, map[string]any{}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/comments/"+pid+"/report", a.hr.Access, map[string]any{}).Status, "a post id is not a comment id")
	require.Equal(t, 401, api(t, "POST", "/feed/posts/"+pid+"/report", "", map[string]any{}).Status)
	require.Equal(t, 404, api(t, "POST", "/feed/posts/"+pid+"/report", a.acmeEmp.Access, map[string]any{}).Status)

	// only managers see the queue
	require.Equal(t, 403, api(t, "GET", "/admin/feed/reports", a.emp.Access, nil).Status)
	require.Equal(t, 401, api(t, "GET", "/admin/feed/reports", "", nil).Status)
	q := api(t, "GET", "/admin/feed/reports?status=open&limit=100", a.hr.Access, nil)
	require.Equal(t, 200, q.Status, string(q.Body))
	var postReport, commentReport string
	for _, x := range q.List() {
		m := x.(map[string]any)
		if m["target_id"] == pid {
			postReport = m["id"].(string)
			require.Contains(t, m["excerpt"], "Spammy")
		}
		if m["target_id"] == cid {
			commentReport = m["id"].(string)
		}
	}
	require.NotEmpty(t, postReport)
	require.NotEmpty(t, commentReport)
	require.Equal(t, 422, api(t, "GET", "/admin/feed/reports?status=bogus", a.hr.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/feed/reports?cursor=!!", a.hr.Access, nil).Status)

	// pin, then dismiss one report and remove the post through the other
	pin := api(t, "PATCH", "/admin/feed/posts/"+pid, a.hr.Access, map[string]any{"pinned": true})
	require.Equal(t, 200, pin.Status, string(pin.Body))
	require.Equal(t, pid, ids(api(t, "GET", "/feed?limit=3", a.emp.Access, nil).List())[0], "pinned posts lead the feed")
	require.Equal(t, 200, api(t, "PATCH", "/admin/feed/posts/"+pid, a.hr.Access, map[string]any{"pinned": false}).Status)
	require.Equal(t, 422, api(t, "POST", "/admin/feed/reports/"+commentReport+"/resolve", a.hr.Access, map[string]any{"action": "ignore"}).Status)
	d := api(t, "POST", "/admin/feed/reports/"+commentReport+"/resolve", a.hr.Access, map[string]any{"action": "dismiss", "note": "fine"})
	require.Equal(t, 200, d.Status, string(d.Body))
	require.Equal(t, "dismissed", d.Data()["status"])
	require.Equal(t, 409, api(t, "POST", "/admin/feed/reports/"+commentReport+"/resolve", a.hr.Access, map[string]any{"action": "remove"}).Status, "already resolved")
	require.Len(t, api(t, "GET", "/feed/posts/"+pid+"/comments", a.emp.Access, nil).List(), 1)
	rm := api(t, "POST", "/admin/feed/reports/"+postReport+"/resolve", a.hr.Access, map[string]any{"action": "remove"})
	require.Equal(t, 200, rm.Status, string(rm.Body))
	require.Equal(t, "removed", rm.Data()["status"])
	require.False(t, contains(api(t, "GET", "/feed?limit=100", a.emp.Access, nil).List(), pid))
	require.True(t, auditHas(t, "content.moderation.resolve", pid))

	// moderators can list, restore and remove directly
	ap := api(t, "GET", "/admin/feed/posts?status=removed&limit=100", a.hr.Access, nil)
	require.Equal(t, 200, ap.Status, string(ap.Body))
	require.True(t, contains(ap.List(), pid))
	require.Equal(t, 422, api(t, "GET", "/admin/feed/posts?status=weird", a.hr.Access, nil).Status)
	require.Equal(t, 422, api(t, "GET", "/admin/feed/posts?kind=weird", a.hr.Access, nil).Status)
	require.NotEmpty(t, api(t, "GET", "/admin/feed/posts?q=Spammy&kind=post", a.hr.Access, nil).List())
	require.Equal(t, 204, api(t, "POST", "/admin/feed/posts/"+pid+"/restore", a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/feed/posts/"+pid+"/restore", a.hr.Access, nil).Status, "already published")
	require.True(t, contains(api(t, "GET", "/feed?limit=100", a.emp.Access, nil).List(), pid))
	require.Equal(t, 204, api(t, "DELETE", "/admin/feed/comments/"+cid, a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "DELETE", "/admin/feed/comments/"+cid, a.hr.Access, nil).Status)
	require.Equal(t, 204, api(t, "POST", "/admin/feed/posts/"+pid+"/remove", a.hr.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/feed/posts/"+pid+"/remove", a.hr.Access, nil).Status)
	require.Equal(t, 403, api(t, "POST", "/admin/feed/posts/"+pid+"/remove", a.emp.Access, nil).Status)
	require.Equal(t, 404, api(t, "POST", "/admin/feed/posts/"+pid+"/restore", a.acme.Access, nil).Status)
	require.Equal(t, 404, api(t, "PATCH", "/admin/feed/posts/"+uuid.NewString(), a.hr.Access, map[string]any{"pinned": true}).Status)
	require.True(t, auditHas(t, "content.moderation.remove_post", pid))
}
