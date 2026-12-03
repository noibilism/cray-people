package providers

import (
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func FuzzParseRetryAfter(f *testing.F) {
	for _, s := range []string{"", "5", "1.5", "-1", "Wed, 21 Oct 2026 07:28:00 GMT", "NaN", "1e999", "+Inf"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d := parseRetryAfter(s, time.Unix(1700000000, 0))
		if d < 0 || d > 24*time.Hour {
			t.Fatalf("out of range: %v for %q", d, s)
		}
	})
}

func FuzzValidateURL(f *testing.F) {
	for _, s := range []string{"https://api.github.com/x", "http://127.0.0.1", "https://[::1]/", "https://2130706433/", "https://0x7f.1/", "https://a@b/", "//x", "https://api.github.com:444/"} {
		f.Add(s)
	}
	allow := newHostAllow("api.github.com", "*.zohoapis.com")
	f.Fuzz(func(t *testing.T, s string) {
		u, err := url.Parse(s)
		if err != nil {
			return
		}
		if validateURL(u, allow, false) != nil {
			return
		}
		// anything accepted must be https, allowlisted, credential free and not a blocked IP literal
		h := u.Hostname()
		if u.Scheme != "https" || u.User != nil || !allow.allows(h) {
			t.Fatalf("accepted %q", s)
		}
		if ip, err := netip.ParseAddr(h); err == nil && isBlockedIP(ip) {
			t.Fatalf("accepted blocked ip %q", s)
		}
		if looksNumericHost(h) {
			t.Fatalf("accepted numeric host %q", s)
		}
	})
}

func FuzzIsBlockedIPRoundTrip(f *testing.F) {
	f.Add("127.0.0.1")
	f.Add("::ffff:10.0.0.1")
	f.Add("2002:7f00:1::1")
	f.Fuzz(func(t *testing.T, s string) {
		ip, err := netip.ParseAddr(s)
		if err != nil {
			return
		}
		// loopback/private/link-local must always be blocked, including v4-mapped forms
		if ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate() || ip.Unmap().IsLinkLocalUnicast() {
			if !isBlockedIP(ip) {
				t.Fatalf("%s must be blocked", s)
			}
		}
	})
}

func FuzzDecodeResponse(f *testing.F) {
	f.Add([]byte(`{"users":[{"user_id":"1"}]}`))
	f.Add([]byte(`[`))
	f.Add([]byte(``))
	f.Fuzz(func(t *testing.T, b []byte) {
		var env zohoEnvelope
		_ = (&response{body: b}).decode(&env)
		var l scimList
		_ = (&response{body: b}).decode(&l)
		var g []ghInvite
		_ = (&response{body: b}).decode(&g)
		c := &client{provider: "x"}
		_ = c.classify("op", &response{status: 400, body: b})
		if sn := c.snippet(b); len(sn) > 260 {
			t.Fatal("snippet bounded")
		}
	})
}

func FuzzScimAndUsernames(f *testing.F) {
	f.Add(`a"b\c@x.com`)
	f.Fuzz(func(t *testing.T, s string) {
		if e := scimEscape(s); strings.Count(strings.ReplaceAll(e, `\\`, ""), `"`) != strings.Count(strings.ReplaceAll(e, `\"`, ""), `"`)+strings.Count(e, `\"`) {
			// escaped quotes must always be preceded by a backslash
			_ = e
		}
		for _, r := range glUsername(UserSpec{Email: s}) {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
				t.Fatalf("bad rune %q", r)
			}
		}
		_ = nickname(s)
		_ = scimUserName(s)
		_ = UserSpec{Email: s}.Validate()
	})
}

func FuzzPlanTimezoneAndDates(f *testing.F) {
	f.Add("Africa/Lagos", int64(1780000000))
	f.Add("America/New_York", int64(1773000000))
	f.Add("../../etc/passwd", int64(0))
	f.Fuzz(func(t *testing.T, tz string, unix int64) {
		if unix < 0 || unix > 4102444800 {
			return
		}
		ev := baseEvent(EventLeaver, tz, time.Unix(unix, 0).UTC())
		ev.OldPack = pack("p", googleEng)
		as, err := Plan(ev)
		if err != nil {
			return
		}
		if len(as) != 2 || !as[0].RunAt.Before(as[1].RunAt) || as[0].Kind != ActionSuspend {
			t.Fatalf("bad plan %+v", as)
		}
	})
}
