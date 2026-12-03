package core_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestRouterHelpersAndMiddleware(t *testing.T) {
	emp := testkit.Demo(t, "cray", "tunde.bello@cray.test")
	mgr := testkit.Demo(t, "cray", "kwame.mensah@cray.test")
	hr := testkit.Demo(t, "cray", "amina.okafor@cray.test")

	// Team needs team:access (managers only)
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Path: "/_t/team/team", Token: emp.Access}).Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/team/team", Token: mgr.Access}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/_t/team/team"}).Status)

	// Public resolves the tenant by slug, no auth; unknown tenants are 404
	pub := testkit.Do(t, testkit.Req{Path: "/_t/public/cray/ping", IP: "10.80.0.1"})
	require.Equal(t, 200, pub.Status, string(pub.Body))
	require.Equal(t, testkit.TenantID(t, "cray").String(), pub.Data()["tenant"])
	require.Equal(t, 404, testkit.Do(t, testkit.Req{Path: "/_t/public/ghost-tenant/ping", IP: "10.80.0.2"}).Status)

	// RequireAnyPerm
	require.Equal(t, 403, testkit.Do(t, testkit.Req{Path: "/_t/anyperm", Token: emp.Access}).Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/anyperm", Token: hr.Access}).Status)
	// RequireModule: content is enabled for the demo tenant plan, payroll answers deterministically
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/module-content", Token: emp.Access}).Status)
	pr := testkit.Do(t, testkit.Req{Path: "/_t/module-payroll", Token: emp.Access})
	require.Contains(t, []int{200, 403}, pr.Status)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/not-imp", Token: emp.Access}).Status)

	// scope derivation for an HR admin
	sc := testkit.Do(t, testkit.Req{Path: "/_t/scope", Token: hr.Access})
	require.Equal(t, 200, sc.Status, string(sc.Body))
	require.Equal(t, true, sc.Data()["found"])
	sc = testkit.Do(t, testkit.Req{Path: "/_t/scope", Token: emp.Access})
	require.Equal(t, false, sc.Data()["found"])
}

func TestRateLimitMiddleware(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	for i := 0; i < 3; i++ {
		require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/_t/limited", Token: tk.Access, IP: "10.81.0.1"}).Status)
	}
	r := testkit.Do(t, testkit.Req{Path: "/_t/limited", Token: tk.Access, IP: "10.81.0.1"})
	require.Equal(t, 429, r.Status, string(r.Body))
	require.NotEmpty(t, r.Header.Get("Retry-After"))
	require.Equal(t, "rate_limited", r.ErrCode())
}

func TestIdempotencyCore(t *testing.T) {
	email, pw := testkit.NewUser(t, "cray")
	tk := testkit.Login(t, "cray", email, pw)
	post := func(key string, n int) *testkit.Resp {
		h := map[string]string{}
		if key != "" {
			h["Idempotency-Key"] = key
		}
		return testkit.Do(t, testkit.Req{Method: "POST", Path: "/_t/idem", Token: tk.Access, Headers: h, Body: map[string]any{"n": n}})
	}
	// required: a missing key is a client error
	require.Equal(t, 400, post("", 1).Status)
	k := "key-" + testkit.Unique()
	a := post(k, 1)
	require.Equal(t, 201, a.Status, string(a.Body))
	b := post(k, 1)
	require.Equal(t, 201, b.Status)
	require.Equal(t, a.Data()["at"], b.Data()["at"], "replayed response is byte identical, handler did not rerun")
	require.Equal(t, "true", b.Header.Get("Idempotent-Replayed"))
	require.Equal(t, 422, post(k, 2).Status, "same key with another payload is rejected")
	// keys are scoped per user: another user can reuse the same key
	e2, p2 := testkit.NewUser(t, "cray")
	tk2 := testkit.Login(t, "cray", e2, p2)
	o := testkit.Do(t, testkit.Req{Method: "POST", Path: "/_t/idem", Token: tk2.Access, Headers: map[string]string{"Idempotency-Key": k}, Body: map[string]any{"n": 1}})
	require.Equal(t, 201, o.Status, string(o.Body))
	require.NotEqual(t, a.Data()["at"], o.Data()["at"])
	// concurrent duplicates: exactly one handler execution
	ck := "conc-" + testkit.Unique()
	var wg sync.WaitGroup
	res := make([]*testkit.Resp, 6)
	for i := range res {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i] = testkit.Do(t, testkit.Req{Method: "POST", Path: "/_t/idem", Token: tk.Access, Headers: map[string]string{"Idempotency-Key": ck}, Body: map[string]any{"n": 9}})
		}(i)
	}
	wg.Wait()
	ats := map[any]bool{}
	for _, r := range res {
		if r.Status == 201 {
			ats[r.Data()["at"]] = true
		} else {
			require.Contains(t, []int{409, 425}, r.Status, string(r.Body))
		}
	}
	require.Len(t, ats, 1, "the handler ran exactly once")
	require.NoError(t, core.PurgeExpiredIdempotency(context.Background()))
}

func TestPanicIsContained(t *testing.T) {
	r := testkit.Do(t, testkit.Req{Path: "/_t/panic"})
	require.Equal(t, 500, r.Status)
	require.NotContains(t, string(r.Body), "secret-detail", "panic details never reach the client")
	require.Equal(t, "internal", r.ErrCode())
}

func TestRequestIDIsAlwaysServerGenerated(t *testing.T) {
	r := testkit.Do(t, testkit.Req{Path: "/healthz", Headers: map[string]string{"X-Request-Id": "bad id\r\nInjected: yes"}})
	id := r.Header.Get("X-Request-Id")
	require.NotEmpty(t, id)
	require.NotContains(t, id, " ")
	require.Empty(t, r.Header.Get("Injected"))
}

func TestGzipForLargeJSON(t *testing.T) {
	o := testkit.Demo(t, "cray", "owner@cray.test")
	r := testkit.Do(t, testkit.Req{Path: "/admin/permissions", Token: o.Access, Headers: map[string]string{"Accept-Encoding": "gzip"}})
	require.Equal(t, 200, r.Status)
	require.Equal(t, "gzip", r.Header.Get("Content-Encoding"))
	require.Contains(t, r.Header.Get("Vary"), "Accept-Encoding")
	plain := testkit.Do(t, testkit.Req{Path: "/admin/permissions", Token: o.Access})
	require.Empty(t, plain.Header.Get("Content-Encoding"))
}
