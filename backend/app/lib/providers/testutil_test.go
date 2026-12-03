package providers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	keyOnce sync.Once
	testKey *rsa.PrivateKey
)

func rsaKey(t testing.TB) *rsa.PrivateKey {
	keyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		testKey = k
	})
	return testKey
}

func saJSON(t testing.TB) string {
	der, _ := x509.MarshalPKCS8PrivateKey(rsaKey(t))
	pk := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	b, _ := json.Marshal(map[string]string{"client_email": "svc@proj.iam.gserviceaccount.com", "private_key": pk, "private_key_id": "kid1", "token_uri": "https://oauth2.googleapis.com/token"})
	return string(b)
}

// testOpts points an adapter at a local TLS test server with the SSRF IP
// filter relaxed (hostnames/scheme/allowlist/redirect rules stay enforced).
func testOpts(srv *httptest.Server) Options {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	u, _ := url.Parse(srv.URL)
	return Options{
		BaseURL: srv.URL, ExtraAllowedHosts: []string{u.Hostname()}, allowPrivate: true,
		tlsConfig: &tls.Config{RootCAs: pool}, Timeout: 2 * time.Second, MaxRetries: 3, BaseBackoff: time.Millisecond,
		sleep: func(ctx context.Context, d time.Duration) error { return ctx.Err() },
	}
}

const tenantGUID = "11111111-2222-3333-4444-555555555555"

type harness struct {
	name    string
	secrets []string
	token   string // path suffix of the token endpoint, if any
	build   func(t *testing.T, o Options) Provider
}

func mustP(p Provider, err error) Provider {
	if err != nil {
		panic(err)
	}
	return p
}

func harnesses() []harness {
	return []harness{
		{"google", nil, "/token", func(t *testing.T, o Options) Provider {
			return mustP(NewGoogle(GoogleConfig{ServiceAccountJSON: saJSON(t), AdminEmail: "admin@acme.com", Options: o}))
		}},
		{"slack", []string{"xoxp-test-secret-token"}, "", func(t *testing.T, o Options) Provider {
			return mustP(NewSlack(SlackConfig{Token: "xoxp-test-secret-token", Options: o}))
		}},
		{"jira", []string{"scim-secret-token", "admin-secret-token"}, "", func(t *testing.T, o Options) Provider {
			return mustP(NewAtlassian(AtlassianConfig{OrgID: "org1", DirectoryID: "dir1", SCIMToken: "scim-secret-token", AdminToken: "admin-secret-token", Options: o}))
		}},
		{"github", []string{"ghp_secrettokenvalue1234"}, "", func(t *testing.T, o Options) Provider {
			return mustP(NewGitHub(GitHubConfig{Token: "ghp_secrettokenvalue1234", Org: "acme", Options: o}))
		}},
		{"gitlab", []string{"glpat-secrettoken12345"}, "", func(t *testing.T, o Options) Provider {
			return mustP(NewGitLab(GitLabConfig{Token: "glpat-secrettoken12345", Options: o}))
		}},
		{"zoho", []string{"csecret-value", "rtoken-value"}, "/oauth/v2/token", func(t *testing.T, o Options) Provider {
			return mustP(NewZoho(ZohoConfig{ClientID: "cid", ClientSecret: "csecret-value", RefreshToken: "rtoken-value", OrganizationID: "999", Options: o}))
		}},
		{"microsoft", []string{"ms-secret-value"}, "/oauth2/v2.0/token", func(t *testing.T, o Options) Provider {
			return mustP(NewMicrosoft(MicrosoftConfig{TenantID: tenantGUID, ClientID: "cid", ClientSecret: "ms-secret-value", Options: o}))
		}},
	}
}

// tokenJSON is returned by fake token endpoints.
const tokenJSON = `{"access_token":"tok-abc-123456","expires_in":3600,"token_type":"Bearer"}`

type recorder struct {
	mu   sync.Mutex
	reqs []string
	n    int32
}

func (r *recorder) add(req *http.Request) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Method+" "+req.URL.RequestURI())
	r.mu.Unlock()
	atomic.AddInt32(&r.n, 1)
}

func (r *recorder) count() int { return int(atomic.LoadInt32(&r.n)) }

func (r *recorder) has(s string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.reqs {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}

// statusHandler answers token requests with a token and everything else with
// the scripted behaviour.
func statusHandler(h harness, rec *recorder, api func(w http.ResponseWriter, r *http.Request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.token != "" && strings.HasSuffix(r.URL.Path, h.token) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(tokenJSON))
			return
		}
		rec.add(r)
		api(w, r)
	})
}

func newSrv(t *testing.T, h http.Handler) *httptest.Server {
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func jsonOut(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func readBody(r *http.Request) map[string]any {
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m)
	return m
}

func ctx5(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

var testUser = UserSpec{Email: "ada.obi@acme.com", FirstName: "Ada", LastName: "Obi", Title: "Engineer", Department: "Eng", Entity: "Cray NG"}

func contextWithCancel() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

func pkcs1PEM(k *rsa.PrivateKey) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

func ed25519PEM() string {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
