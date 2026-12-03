package payengine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDefaultRulesLoadAndAreMock(t *testing.T) {
	rb, err := DefaultRules()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rb.Countries(), ","); got != "CA,GH,KE,NG" {
		t.Fatalf("countries %s", got)
	}
	vs := rb.Versions()
	if len(vs) != 5 {
		t.Fatalf("versions %d", len(vs))
	}
	for _, rs := range vs {
		if !rs.Mock || !strings.Contains(rs.Label, "MOCK") {
			t.Errorf("%s not labelled MOCK", rs.Version)
		}
		if rs.From().IsZero() {
			t.Errorf("%s: from not parsed", rs.Version)
		}
	}
	rb2, _ := DefaultRules()
	if rb != rb2 {
		t.Fatal("default rules should be cached")
	}
}

func TestRuleSelectionByEffectiveDate(t *testing.T) {
	rb, _ := DefaultRules()
	cases := []struct {
		country string
		on      string
		want    string
		err     bool
	}{
		{"NG", "2019-12-31", "", true},
		{"NG", "2020-01-01", "ng-2020-mock", false},
		{"NG", "2025-12-31", "ng-2020-mock", false},
		{"NG", "2026-01-01", "ng-2026-mock", false},
		{"ng", "2027-06-30", "ng-2026-mock", false},
		{"GH", "2024-06-15", "gh-2024-mock", false},
		{"KE", "2025-01-31", "ke-2025-mock", false},
		{"CA", "2025-12-31", "ca-2025-mock", false},
		{"ZA", "2025-12-31", "", true},
	}
	for _, c := range cases {
		on := mustDate(t, c.on)
		rs, err := rb.Select(c.country, on)
		if c.err {
			if !errors.Is(err, ErrNoRules) {
				t.Errorf("%s %s: want ErrNoRules, got %v", c.country, c.on, err)
			}
			continue
		}
		if err != nil || rs.Version != c.want {
			t.Errorf("%s %s: got %v %v want %s", c.country, c.on, rs, err, c.want)
		}
	}
}

func TestRuleValidationFailures(t *testing.T) {
	base := func() RuleSet {
		return RuleSet{Country: "NG", Currency: "NGN", Version: "v1", EffectiveFrom: "2026-01-01", Mock: true, Label: "MOCK x",
			Tax:           TaxRules{Bands: []Band{{UpToAnnual: 100, RateBp: 0}, {RateBp: 1000}}},
			Contributions: []ContributionRule{{Code: "A", Party: PartyEmployee, Base: BaseBasic, RateBp: 100}}}
	}
	if _, err := NewRuleBook([]RuleSet{base()}); err != nil {
		t.Fatalf("base should be valid: %v", err)
	}
	muts := map[string]func(*RuleSet){
		"country":         func(r *RuleSet) { r.Country = "nigeria" },
		"currency":        func(r *RuleSet) { r.Currency = "ngn" },
		"version":         func(r *RuleSet) { r.Version = "" },
		"date":            func(r *RuleSet) { r.EffectiveFrom = "01/01/2026" },
		"mock label":      func(r *RuleSet) { r.Label = "official" },
		"no bands":        func(r *RuleSet) { r.Tax.Bands = nil },
		"band rate":       func(r *RuleSet) { r.Tax.Bands[0].RateBp = 10001 },
		"last bounded":    func(r *RuleSet) { r.Tax.Bands[1].UpToAnnual = 5 },
		"not ascending":   func(r *RuleSet) { r.Tax.Bands = []Band{{UpToAnnual: 100}, {UpToAnnual: 100}, {RateBp: 1}} },
		"dup code":        func(r *RuleSet) { r.Contributions = append(r.Contributions, r.Contributions[0]) },
		"empty code":      func(r *RuleSet) { r.Contributions[0].Code = "" },
		"party":           func(r *RuleSet) { r.Contributions[0].Party = "boss" },
		"base":            func(r *RuleSet) { r.Contributions[0].Base = "net" },
		"rate":            func(r *RuleSet) { r.Contributions[0].RateBp = -1 },
		"cap<=floor":      func(r *RuleSet) { r.Contributions[0].BaseFloorAnnual = 10; r.Contributions[0].BaseCapAnnual = 10 },
		"employer deduct": func(r *RuleSet) { r.Contributions[0].Party = PartyEmployer; r.Contributions[0].Deductible = true },
		"credit kind":     func(r *RuleSet) { r.Tax.Credits = []TaxCredit{{Code: "X", Kind: "magic"}} },
		"credit unknown cd": func(r *RuleSet) {
			r.Tax.Credits = []TaxCredit{{Code: "X", Kind: CreditContribAtRate, Codes: []string{"NOPE"}}}
		},
	}
	for name, mut := range muts {
		r := base()
		mut(&r)
		if _, err := NewRuleBook([]RuleSet{r}); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
	if _, err := NewRuleBook([]RuleSet{base(), base()}); err == nil {
		t.Fatal("duplicate effective date should fail")
	}
}

func TestLoadRuleBookFromFS(t *testing.T) {
	rs := RuleSet{Country: "NG", Currency: "NGN", Version: "custom", EffectiveFrom: "2030-01-01",
		Tax: TaxRules{Bands: []Band{{RateBp: 500}}}}
	raw, _ := json.Marshal(rs)
	fsys := fstest.MapFS{"r/a.json": {Data: raw}, "r/readme.txt": {Data: []byte("ignored")}}
	rb, err := LoadRuleBook(fsys, "r")
	if err != nil {
		t.Fatal(err)
	}
	got, err := rb.Select("NG", mustDate(t, "2031-01-01"))
	if err != nil || got.Version != "custom" || got.Mock {
		t.Fatalf("%v %v", got, err)
	}
	// unknown field rejected
	fsys = fstest.MapFS{"r/a.json": {Data: []byte(`{"country":"NG","bogus":1}`)}}
	if _, err := LoadRuleBook(fsys, "r"); err == nil {
		t.Fatal("unknown field accepted")
	}
	fsys = fstest.MapFS{"r/a.json": {Data: []byte(`{not json`)}}
	if _, err := LoadRuleBook(fsys, "r"); err == nil {
		t.Fatal("bad json accepted")
	}
	if _, err := LoadRuleBook(fsys, "missing"); err == nil {
		t.Fatal("missing dir accepted")
	}
}

func TestEmbeddedTablesStructure(t *testing.T) {
	rb, _ := DefaultRules()
	for _, rs := range rb.Versions() {
		// bands strictly ascending with last unbounded is checked by Validate;
		// also assert marginal rates never decrease (progressive tables).
		var prev int64 = -1
		for _, b := range rs.Tax.Bands {
			if b.RateBp < prev {
				t.Errorf("%s: band rates must not decrease", rs.Version)
			}
			prev = b.RateBp
		}
		if len(rs.Contributions) == 0 {
			t.Errorf("%s: no contributions", rs.Version)
		}
	}
}
