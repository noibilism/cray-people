package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.255.255.254", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254", "169.254.0.1",
		"100.64.0.1", "100.100.100.200", "0.0.0.0", "0.1.2.3", "224.0.0.1", "255.255.255.255", "240.0.0.1", "198.18.0.1", "192.0.2.5",
		"::1", "::", "fe80::1", "fc00::1", "fd00:ec2::254", "ff02::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:10.0.0.1",
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", "2002:7f00:1::1", "2002:a9fe:a9fe::1", "2001:db8::1",
	}
	for _, s := range blocked {
		if !isBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{"8.8.8.8", "140.82.112.5", "172.32.0.1", "11.0.0.1", "2606:4700:4700::1111", "2a00:1450:4001:81b::200e", "64:ff9b::808:808"}
	for _, s := range allowed {
		if isBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
	if !isBlockedIP(netip.Addr{}) {
		t.Error("invalid addr must be blocked")
	}
}

func TestLooksNumericHost(t *testing.T) {
	yes := []string{"2130706433", "0177.0.0.1", "0x7f.0.0.1", "127.1", "0x7f000001", "017700000001", "1.2.3.4", "0x"}
	no := []string{"api.github.com", "", "1a.example.com", "127.0.0.a", "a.1", "0xzz", "github.com."}
	for _, s := range yes {
		if !looksNumericHost(s) {
			t.Errorf("%q should look numeric", s)
		}
	}
	for _, s := range no {
		if looksNumericHost(s) {
			t.Errorf("%q should not look numeric", s)
		}
	}
}

func TestValidateURL(t *testing.T) {
	allow := newHostAllow("api.github.com", "*.zohoapis.com", " ")
	cases := []struct {
		u  string
		ok bool
	}{
		{"https://api.github.com/orgs/x", true},
		{"https://API.GitHub.com./orgs/x", true},
		{"https://eu.zohoapis.com/books", true},
		{"https://zohoapis.com/books", false}, // suffix only matches subdomains
		{"http://api.github.com/", false},
		{"https://user:pw@api.github.com/", false},
		{"https://evil.example.com/", false},
		{"https://api.github.com.evil.com/", false},
		{"https://127.0.0.1/", false},
		{"https://169.254.169.254/latest/meta-data", false},
		{"https://[::1]/", false},
		{"https://[::ffff:127.0.0.1]/", false},
		{"https://2130706433/", false},
		{"https://0177.0.0.1/", false},
		{"https://0x7f.1/", false},
		{"https://127.1/", false},
		{"ftp://api.github.com/", false},
		{"https:///path", false},
		{"file:///etc/passwd", false},
	}
	for _, c := range cases {
		u, err := url.Parse(c.u)
		if err != nil {
			t.Fatalf("%s: %v", c.u, err)
		}
		err = validateURL(u, allow, false)
		if (err == nil) != c.ok {
			t.Errorf("%s: ok=%v err=%v", c.u, c.ok, err)
		}
		if err != nil && !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: want ErrBlocked, got %v", c.u, err)
		}
	}
	// even when the operator allowlists a private IP literal, it is still refused
	u, _ := url.Parse("https://127.0.0.1/")
	if err := validateURL(u, newHostAllow("127.0.0.1"), false); !errors.Is(err, ErrBlocked) {
		t.Fatalf("allowlisted loopback must still be blocked: %v", err)
	}
	// ... unless the test hook relaxes IP filtering
	if err := validateURL(u, newHostAllow("127.0.0.1"), true); err != nil {
		t.Fatal(err)
	}
}

func TestDialerBlocksPrivateResolution(t *testing.T) {
	var dials int32
	d := &ssrfDialer{
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
		},
		dial: func(context.Context, string, string) (net.Conn, error) {
			atomic.AddInt32(&dials, 1)
			return nil, errors.New("must not dial")
		},
	}
	for _, addr := range []string{"api.github.com:443", "127.0.0.1:443", "[::1]:443", "169.254.169.254:80", "2130706433:443", "0x7f.0.0.1:443", "[::ffff:127.0.0.1]:443"} {
		_, err := d.DialContext(context.Background(), "tcp", addr)
		if !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: want ErrBlocked, got %v", addr, err)
		}
	}
	if dials != 0 {
		t.Fatalf("dialed %d times", dials)
	}
	if _, err := d.DialContext(context.Background(), "tcp", "noport"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("bad addr: %v", err)
	}
}

func TestDialerMixedAnswersBlocked(t *testing.T) {
	d := &ssrfDialer{
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("140.82.112.5"), netip.MustParseAddr("127.0.0.1")}, nil
		},
		dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("must not dial") },
	}
	if _, err := d.DialContext(context.Background(), "tcp", "api.github.com:443"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v", err)
	}
}

// DNS rebinding: the resolver answers with a public address on the first
// lookup and a private one on any later lookup. The dialer must resolve once
// and connect to the vetted literal, never re-resolving.
func TestDialerDNSRebindingSimulation(t *testing.T) {
	var lookups int32
	var dialed []string
	d := &ssrfDialer{
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			if atomic.AddInt32(&lookups, 1) == 1 {
				return []netip.Addr{netip.MustParseAddr("140.82.112.5")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
		dial: func(_ context.Context, _, addr string) (net.Conn, error) {
			dialed = append(dialed, addr)
			c, _ := net.Pipe()
			return c, nil
		},
	}
	c, err := d.DialContext(context.Background(), "tcp", "rebind.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if lookups != 1 || len(dialed) != 1 || dialed[0] != "140.82.112.5:443" {
		t.Fatalf("lookups=%d dialed=%v", lookups, dialed)
	}
	// the second resolution (attacker flipped the record) is refused
	if _, err := d.DialContext(context.Background(), "tcp", "rebind.example.com:443"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v", err)
	}
}

func TestDialerErrorsAndFallback(t *testing.T) {
	d := &ssrfDialer{lookup: func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("nxdomain") }}
	if _, err := d.DialContext(context.Background(), "tcp", "x.example.com:443"); err == nil {
		t.Fatal("want dns error")
	}
	d.lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, nil }
	if _, err := d.DialContext(context.Background(), "tcp", "x.example.com:443"); err == nil {
		t.Fatal("want empty error")
	}
	n := 0
	d.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("8.8.4.4")}, nil
	}
	d.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		n++
		if n == 1 {
			return nil, errors.New("first fails")
		}
		c, _ := net.Pipe()
		return c, nil
	}
	c, err := d.DialContext(context.Background(), "tcp", "x.example.com:443")
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	c.Close()
	d.dial = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("down") }
	if _, err := d.DialContext(context.Background(), "tcp", "x.example.com:443"); err == nil {
		t.Fatal("want last error")
	}
}

// The net.Dialer Control hook is a second line of defence at connect time.
func TestRealDialerControlRefusesLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback")
	}
	defer ln.Close()
	d := newSSRFDialer(false)
	if _, err := d.dial(context.Background(), "tcp", ln.Addr().String()); err == nil {
		t.Fatal("control hook must refuse loopback")
	}
	if _, err := d.DialContext(context.Background(), "tcp", ln.Addr().String()); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v", err)
	}
	// with the test relaxation the connection goes through
	d2 := newSSRFDialer(true)
	c, err := d2.DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// End to end: a real adapter pointed at loopback without the test relaxation is refused.
func TestAdapterRefusesLoopbackServer(t *testing.T) {
	srv := newSrv(t, statusHandler(harness{}, &recorder{}, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, `{}`) }))
	o := testOpts(srv)
	o.allowPrivate = false
	if _, err := NewGitHub(GitHubConfig{Token: "ghp_secrettokenvalue1234", Org: "acme", Options: o}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("operator-supplied loopback base url must be refused: %v", err)
	}
	// default host that resolves to a private address
	var dials int32
	o2 := Options{
		MaxRetries: -1,
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		},
		dial: func(context.Context, string, string) (net.Conn, error) {
			atomic.AddInt32(&dials, 1)
			return nil, errors.New("no")
		},
	}
	p, err := NewGitHub(GitHubConfig{Token: "ghp_secrettokenvalue1234", Org: "acme", Options: o2})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Test(context.Background()); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v", err)
	}
	if dials != 0 {
		t.Fatal("dialed a blocked address")
	}
}

func TestClientRejectsDisallowedURLs(t *testing.T) {
	c, _ := newClient("x", []string{"api.example.com"}, Options{})
	for _, u := range []string{"http://api.example.com/", "https://evil.com/", "https://169.254.169.254/", "https://[::1]/", "https://2130706433/", "https://api.example.com@evil.com/", "://bad"} {
		_, err := c.do(context.Background(), request{op: "t", method: "GET", url: u})
		if err == nil || (!errors.Is(err, ErrBlocked) && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%s: got %v", u, err)
		}
	}
	if _, err := c.origin("not a url \x7f"); err == nil {
		t.Error("bad origin")
	}
}
