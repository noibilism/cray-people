package people

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSafeFilename(t *testing.T) {
	cases := []struct {
		in, out string
		bad     bool
	}{
		{"passport.pdf", "passport.pdf", false},
		{"../../etc/passwd.pdf", "passwd.pdf", false},
		{`C:\Users\me\id card.PNG`, "id card.PNG", false},
		{"a\x00.pdf", "", true},
		{"", "", true},
		{"...", "", true},
		{"<script>.pdf", "_script_.pdf", false},
		{"résumé.pdf", "r_sum_.pdf", false},
		{strings.Repeat("a", 300) + ".pdf", strings.Repeat("a", 116) + ".pdf", false},
	}
	for _, c := range cases {
		got, err := safeFilename(c.in)
		if c.bad {
			require.Error(t, err, c.in)
			continue
		}
		require.NoError(t, err, c.in)
		require.Equal(t, c.out, got, c.in)
	}
}

func docx(t *testing.T, names ...string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, n := range names {
		w, err := zw.Create(n)
		require.NoError(t, err)
		_, _ = w.Write([]byte("x"))
	}
	require.NoError(t, zw.Close())
	return b.Bytes()
}

func TestSniffDocument(t *testing.T) {
	ok := []struct {
		ext  string
		data []byte
	}{
		{"pdf", []byte("%PDF-1.7 stuff")},
		{"png", append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, 1, 2)},
		{"jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0}},
		{"jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0}},
		{"doc", append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, 9)},
		{"docx", docx(t, "[Content_Types].xml", "word/document.xml")},
	}
	for _, c := range ok {
		ct, err := sniffDocument(c.data, c.ext)
		require.NoError(t, err, c.ext)
		require.NotEmpty(t, ct)
	}
	bad := []struct {
		ext  string
		data []byte
	}{
		{"pdf", []byte("<html>")}, {"pdf", []byte("MZ")}, {"png", []byte("%PDF-")}, {"jpg", []byte("GIF89a")}, {"doc", []byte("plain")},
		{"docx", []byte("PK not really")}, {"docx", docx(t, "other.xml")}, {"exe", []byte("MZ")}, {"svg", []byte("<svg/>")}, {"pdf", nil},
		{"pdf", []byte("%PDF-1.4 <script>alert(1)</script>")}, {"pdf", []byte("%PDF-1.4 <?php echo 1;")},
	}
	for _, c := range bad {
		_, err := sniffDocument(c.data, c.ext)
		require.Error(t, err, c.ext+" "+string(c.data))
	}
}

func TestOptDistinguishesAbsentNullAndValue(t *testing.T) {
	var r struct {
		A opt `json:"a"`
		B opt `json:"b"`
		C opt `json:"c"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"a":"  x ","b":null}`), &r))
	require.True(t, r.A.Set)
	require.Equal(t, "x", r.A.str())
	require.True(t, r.B.Set)
	require.True(t, r.B.clear())
	require.False(t, r.C.Set)
	require.False(t, r.C.clear())
	require.Error(t, json.Unmarshal([]byte(`{"a":5}`), &r))
	b, err := json.Marshal(opt{})
	require.NoError(t, err)
	require.Equal(t, "null", string(b))
	s := "v"
	b, _ = json.Marshal(opt{Set: true, Val: &s})
	require.Equal(t, `"v"`, string(b))
}

func TestTextHelpers(t *testing.T) {
	require.Equal(t, "a b", cleanText(" a\tb\x07 ", 10))
	require.Equal(t, "abc", cleanText("abcdef", 3))
	require.Equal(t, "héé", cleanText("héééé", 3))
	require.Equal(t, "senior_engineer", slugify("Senior  Engineer!"))
	require.Equal(t, "", slugify("***"))
	require.True(t, validEmail("a.b@cray.test"))
	require.False(t, validEmail("a@b"))
	require.False(t, validEmail("a b@c.test"))
	require.False(t, validEmail(strings.Repeat("a", 250)+"@c.test"))
	require.True(t, validPhone("+2348012345678"))
	require.False(t, validPhone("call me"))
	require.Equal(t, "6789", last4("0123456789"))
	require.Equal(t, "12", last4("12"))
	require.Equal(t, "****6789", maskLast4("6789"))
	require.Equal(t, "", maskLast4(""))
	require.Equal(t, "'=1+1", csvSafe("=1+1"))
	require.Equal(t, "'@x", csvSafe("@x"))
	require.Equal(t, "'-1", csvSafe("-1"))
	require.Equal(t, "plain", csvSafe("plain"))
	require.Equal(t, "", csvSafe(""))
}

func TestDatesAndExpiry(t *testing.T) {
	d, err := parseDate("f", "2026-02-03")
	require.NoError(t, err)
	require.Equal(t, "2026-02-03", dateStr(d))
	for _, bad := range []string{"", "2026-13-01", "03/02/2026", "2026-02-30", "x"} {
		_, err := parseDate("f", bad)
		require.Error(t, err, bad)
	}
	n := today()
	past, soon, far := n.AddDate(0, 0, -1), n.AddDate(0, 0, 10), n.AddDate(1, 0, 0)
	require.Equal(t, "none", expiryStatus(nil))
	require.Equal(t, "expired", expiryStatus(&past))
	require.Equal(t, "expiring", expiryStatus(&soon))
	require.Equal(t, "valid", expiryStatus(&far))
	_ = time.Now
}

func TestAPIStatusMapping(t *testing.T) {
	for in, want := range map[string]string{"onboarding": "pre_hire", "notice": "leaving", "active": "active", "on_leave": "on_leave", "terminated": "terminated"} {
		require.Equal(t, want, apiStatus(in))
	}
}

func TestParseCSV(t *testing.T) {
	rows, err := parseCSV([]byte("\xef\xbb\xbfFirst Name,Last_Name,Work_Email\nA,B,a@b.test\n\nC,D,c@d.test\n"))
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "a@b.test", rows[0].v["email"])
	require.Equal(t, 2, rows[0].line)
	require.Equal(t, 4, rows[1].line)
	for _, bad := range []string{"", "first_name\n", "bogus\nx\n", "email,email\na,b\n", "first_name\n\xff\n"} {
		_, err := parseCSV([]byte(bad))
		require.Error(t, err, bad)
	}
}

func TestCRNormalisation(t *testing.T) {
	_, ok := crFields["salary"]
	require.False(t, ok, "salary is never a change request field")
	for _, f := range []string{"legal_name", "date_of_birth", "address", "bank_account", "phone"} {
		_, ok := crFields[f]
		require.True(t, ok, f)
	}
}
