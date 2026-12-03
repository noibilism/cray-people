package learning

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func bank() ([]GradeQuestion, []uuid.UUID) {
	ids := make([]uuid.UUID, 8)
	for i := range ids {
		ids[i] = uuid.New()
	}
	return []GradeQuestion{
		{ID: ids[0], Options: map[uuid.UUID]bool{ids[1]: true, ids[2]: false, ids[3]: false}},
		{ID: ids[4], Options: map[uuid.UUID]bool{ids[5]: true, ids[6]: true, ids[7]: false}}, // multiple answer
	}, ids
}

func TestGrade(t *testing.T) {
	qs, id := bank()
	s, blank, err := Grade(qs, []Submitted{{id[0], []uuid.UUID{id[1]}}, {id[4], []uuid.UUID{id[5], id[6]}}})
	require.NoError(t, err)
	require.Equal(t, 100, s)
	require.False(t, blank)

	s, _, _ = Grade(qs, []Submitted{{id[0], []uuid.UUID{id[1]}}, {id[4], []uuid.UUID{id[5]}}}) // partial multi answer is wrong
	require.Equal(t, 50, s)
	s, _, _ = Grade(qs, []Submitted{{id[0], []uuid.UUID{id[1], id[2]}}, {id[4], []uuid.UUID{id[5], id[6], id[7]}}}) // extra option is wrong
	require.Equal(t, 0, s)
	s, blank, _ = Grade(qs, nil)
	require.Equal(t, 0, s)
	require.True(t, blank)
	s, blank, _ = Grade(qs, []Submitted{{id[0], nil}})
	require.Equal(t, 0, s)
	require.True(t, blank, "no option ticked anywhere is a blank attempt")
	s, _, _ = Grade(qs, []Submitted{{id[0], []uuid.UUID{id[1]}}})
	require.Equal(t, 50, s, "missing questions count as wrong")

	_, _, err = Grade(qs, []Submitted{{uuid.New(), nil}})
	require.Error(t, err)
	_, _, err = Grade(qs, []Submitted{{id[0], []uuid.UUID{uuid.New()}}})
	require.Error(t, err)
	_, _, err = Grade(qs, []Submitted{{id[0], []uuid.UUID{id[1]}}, {id[0], []uuid.UUID{id[1]}}})
	require.Error(t, err)
	_, _, err = Grade(qs, []Submitted{{id[0], []uuid.UUID{id[5]}}}) // option from another question
	require.Error(t, err)
	s, blank, _ = Grade(nil, nil)
	require.Equal(t, 0, s)
	require.True(t, blank)

	require.True(t, Passed(70, 70))
	require.False(t, Passed(69, 70))
}

func TestInCooldown(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	last := now.Add(-5 * time.Minute)
	require.True(t, InCooldown(2, 3, 15, last, now).IsZero(), "below the failure limit")
	until := InCooldown(3, 3, 15, last, now)
	require.Equal(t, last.Add(15*time.Minute), until)
	require.True(t, InCooldown(3, 3, 15, now.Add(-16*time.Minute), now).IsZero(), "cooldown over")
	require.True(t, InCooldown(9, 3, 0, last, now).IsZero(), "no cooldown configured")
}

func TestProgressMaths(t *testing.T) {
	require.Equal(t, 0, Percent(0, 0))
	require.Equal(t, 50, Percent(1, 2))
	require.Equal(t, 100, Percent(5, 3))
	require.Equal(t, 33, CourseProgress(1, 2, true, false))
	require.Equal(t, 67, CourseProgress(2, 2, true, false))
	require.Equal(t, 100, CourseProgress(2, 2, true, true))
	require.Equal(t, 100, CourseProgress(2, 2, false, false))
	require.True(t, IsComplete(2, 2, true, true))
	require.False(t, IsComplete(2, 2, true, false))
	require.False(t, IsComplete(1, 2, false, false))
	require.True(t, IsComplete(0, 0, true, true))
}

func TestExpiryAndValidity(t *testing.T) {
	t0 := time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC)
	m := 12
	e := Expiry(t0, &m)
	require.NotNil(t, e)
	require.Equal(t, 2026, e.Year())
	require.Nil(t, Expiry(t0, nil))
	z := 0
	require.Nil(t, Expiry(t0, &z))
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	require.False(t, Valid(true, e, now))
	require.True(t, Valid(true, e, t0))
	require.True(t, Valid(true, nil, now))
	require.False(t, Valid(false, nil, now))
	due := now.AddDate(0, 0, -1)
	require.True(t, Overdue(false, &due, now))
	require.False(t, Overdue(true, &due, now))
	require.False(t, Overdue(false, nil, now))
	require.Equal(t, "completed", Status(true, 100, true, false))
	require.Equal(t, "expired", Status(true, 100, true, true))
	require.Equal(t, "in_progress", Status(true, 30, false, false))
	require.Equal(t, "enrolled", Status(true, 0, false, false))
	require.Equal(t, "not_started", Status(false, 0, false, false))
	require.Equal(t, 100, CompliancePct(0, 0))
	require.Equal(t, 82, CompliancePct(82, 100))
}

func TestCertificateCodes(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		c, err := NewCode()
		require.NoError(t, err)
		require.Regexp(t, `^CP-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$`, c)
		require.False(t, seen[c], "codes are unique")
		seen[c] = true
	}
	n, ok := NormalizeCode("  cp-abcd-efgh-jklm ")
	require.True(t, ok)
	require.Equal(t, "CP-ABCD-EFGH-JKLM", n)
	for _, bad := range []string{"", "CP-ABCD-EFGH", "CP-ABCD-EFGH-JKL0", "XX-ABCD-EFGH-JKLM", "CP-ABCD-EFGH-JKLM; DROP TABLE", strings.Repeat("A", 5000)} {
		_, ok := NormalizeCode(bad)
		require.False(t, ok, bad)
	}
	require.Equal(t, "Tunde B.", MaskName("Tunde Bello"))
	require.Equal(t, "Ada", MaskName("Ada"))
	require.Equal(t, "Mary J.", MaskName("Mary Jane Watson-Smith"[:0]+"Mary Jane Jones"))
	require.Equal(t, "", MaskName("  "))
}

func TestSignedTokens(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	now := time.Now()
	tk := Token{Tenant: uuid.New(), File: uuid.New(), User: uuid.New(), Expiry: now.Add(time.Minute).Unix()}
	s := SignToken(key, tk)
	got, err := ParseToken(key, s, now)
	require.NoError(t, err)
	require.Equal(t, tk, got)

	_, err = ParseToken(key, s, now.Add(2*time.Minute))
	require.ErrorIs(t, err, ErrTokenExpired)
	_, err = ParseToken([]byte("another key another key another!"), s, now)
	require.ErrorIs(t, err, ErrTokenInvalid)
	// flip one character of the payload and of the tag
	for _, i := range []int{3, len(s) - 3} {
		b := []byte(s)
		if b[i] == 'A' {
			b[i] = 'B'
		} else {
			b[i] = 'A'
		}
		_, err = ParseToken(key, string(b), now)
		require.ErrorIs(t, err, ErrTokenInvalid)
	}
	for _, bad := range []string{"", ".", "abc", "abc.", ".abc", strings.Repeat("a", 700) + ".x"} {
		_, err = ParseToken(key, bad, now)
		require.ErrorIs(t, err, ErrTokenInvalid, bad)
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for n, c := range files {
		f, err := w.Create(n)
		require.NoError(t, err)
		_, _ = f.Write([]byte(c))
	}
	require.NoError(t, w.Close())
	return b.Bytes()
}

func TestValidateUpload(t *testing.T) {
	pdf := []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	mp4 := append([]byte{0, 0, 0, 0x18}, []byte("ftypmp42")...)
	zp := zipOf(t, map[string]string{"imsmanifest.xml": "<manifest/>"})
	lim := int64(25 << 20)

	k, ct, err := ValidateUpload("Policy.PDF", 1000, pdf, lim)
	require.NoError(t, err)
	require.Equal(t, "document", k)
	require.Equal(t, "application/pdf", ct)
	k, ct, err = ValidateUpload("intro.mp4", 1000, mp4, lim)
	require.NoError(t, err)
	require.Equal(t, "video", k)
	require.Equal(t, "video/mp4", ct)
	k, _, err = ValidateUpload("pack.zip", int64(len(zp)), zp, lim)
	require.NoError(t, err)
	require.Equal(t, "scorm", k)
	_, ct, err = ValidateUpload("clip.webm", 100, []byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3, 4, 5, 6, 7, 8}, lim)
	require.NoError(t, err)
	require.Equal(t, "video/webm", ct)

	for name, tc := range map[string]struct {
		file string
		size int64
		head []byte
		want error
	}{
		"exe extension":       {"setup.exe", 10, []byte("MZ\x90\x00"), ErrUploadType},
		"exe renamed to pdf":  {"report.pdf", 10, []byte("MZ\x90\x00"), ErrUploadType},
		"elf renamed":         {"movie.mp4", 100, []byte("\x7fELF\x02\x01\x01\x00\x00\x00\x00\x00"), ErrUploadType},
		"script renamed":      {"notes.pdf", 100, []byte("#!/bin/sh\nrm -rf /"), ErrUploadType},
		"html":                {"page.html", 10, []byte("<html>"), ErrUploadType},
		"svg":                 {"logo.svg", 10, []byte("<svg>"), ErrUploadType},
		"no extension":        {"readme", 10, pdf, ErrUploadType},
		"double extension":    {"a.pdf.exe", 10, pdf, ErrUploadType},
		"text named pdf":      {"fake.pdf", 100, []byte("just some text"), ErrUploadMismatch},
		"pdf named mp4":       {"fake.mp4", 100, pdf, ErrUploadMismatch},
		"empty":               {"a.pdf", 0, pdf, ErrUploadSize},
		"negative":            {"a.pdf", -1, pdf, ErrUploadSize},
		"too large for kind":  {"a.pdf", 101 << 20, pdf, ErrUploadSize},
		"too large for limit": {"a.pdf", 26 << 20, pdf, ErrUploadSize},
		"windows path":        {`C:\temp\x.exe`, 10, pdf, ErrUploadType},
	} {
		_, _, err := ValidateUpload(tc.file, tc.size, tc.head, lim)
		require.ErrorIs(t, err, tc.want, name)
	}
}

func TestPackageAndScanner(t *testing.T) {
	require.NoError(t, CheckPackage(zipOf(t, map[string]string{"imsmanifest.xml": "x", "res/a.js": "var a", "res/b.css": "b"})))
	require.NoError(t, CheckPackage(zipOf(t, map[string]string{"index.html": "<html>"})))
	for name, files := range map[string]map[string]string{
		"no entry point": {"readme.txt": "x"},
		"traversal":      {"imsmanifest.xml": "x", "../evil.txt": "x"},
		"absolute":       {"imsmanifest.xml": "x", "/etc/passwd": "x"},
		"windows drive":  {"imsmanifest.xml": "x", "C:/boot.ini": "x"},
		"executable":     {"imsmanifest.xml": "x", "tools/run.exe": "MZ"},
		"shell script":   {"imsmanifest.xml": "x", "run.sh": "#!/bin/sh"},
	} {
		require.ErrorIs(t, CheckPackage(zipOf(t, files)), ErrUploadUnsafe, name)
	}
	require.ErrorIs(t, CheckPackage([]byte("PK\x03\x04 not really a zip")), ErrUploadUnsafe)

	s := builtinScanner{}
	require.NoError(t, s.Scan("ok.pdf", []byte("%PDF-1.4 hello")))
	require.ErrorIs(t, s.Scan("x.mp4", append([]byte("....ftyp"), eicar...)), ErrUploadUnsafe, "EICAR anywhere in the file")
	for _, bad := range []string{"/JavaScript (app.alert(1))", "/Launch /Win", "/EmbeddedFile", "/OpenAction 5 0 R"} {
		require.ErrorIs(t, s.Scan("x.pdf", []byte("%PDF-1.4 "+bad)), ErrUploadUnsafe, bad)
	}
	require.Equal(t, "builtin", s.Name())
	require.Equal(t, "builtin+clamd", multiScanner{builtinScanner{}, clamScanner{}}.Name())
}

func TestSafeFilenameAndRange(t *testing.T) {
	require.Equal(t, "report.pdf", SafeFilename("../../etc/report.pdf"))
	require.Equal(t, "x.pdf", SafeFilename(`C:\users\me\x.pdf`))
	require.Equal(t, "a_b_c.pdf", SafeFilename("a\"b\nc.pdf"[:0]+"a\"b\x01c.pdf"))
	require.Equal(t, "file", SafeFilename(".."))
	require.Equal(t, "file", SafeFilename(""))
	require.LessOrEqual(t, len(SafeFilename(strings.Repeat("x", 500)+".pdf")), 120)
	require.True(t, strings.HasSuffix(SafeFilename(strings.Repeat("x", 500)+".pdf"), ".pdf"))

	s, e, partial, ok := parseRange("", 100)
	require.True(t, ok)
	require.False(t, partial)
	require.Equal(t, int64(0), s)
	require.Equal(t, int64(99), e)
	s, e, partial, ok = parseRange("bytes=10-19", 100)
	require.True(t, ok && partial)
	require.Equal(t, [2]int64{10, 19}, [2]int64{s, e})
	s, e, _, _ = parseRange("bytes=90-", 100)
	require.Equal(t, [2]int64{90, 99}, [2]int64{s, e})
	s, e, _, _ = parseRange("bytes=-10", 100)
	require.Equal(t, [2]int64{90, 99}, [2]int64{s, e})
	_, e, _, _ = parseRange("bytes=50-5000", 100)
	require.Equal(t, int64(99), e)
	for _, bad := range []string{"bytes=100-", "bytes=20-10", "bytes=-0", "bytes=x-y"} {
		_, _, _, ok = parseRange(bad, 100)
		require.False(t, ok, bad)
	}
	_, _, partial, ok = parseRange("bytes=0-1,5-6", 100)
	require.True(t, ok)
	require.False(t, partial, "multi range is served whole")
	_, _, partial, ok = parseRange("garbage", 100)
	require.True(t, ok)
	require.False(t, partial)
}

func TestCourseTransitionsAndBuildQuiz(t *testing.T) {
	require.True(t, CanTransition("draft", "published"))
	require.True(t, CanTransition("published", "archived"))
	require.True(t, CanTransition("archived", "published"))
	require.True(t, CanTransition("draft", "draft"))
	require.False(t, CanTransition("published", "draft"))
	require.False(t, CanTransition("archived", "draft"))

	_, err := buildQuiz([]questionReq{{Text: "q", Options: []optionReq{{Text: "a"}, {Text: "b"}}}})
	require.Error(t, err, "no correct answer")
	_, err = buildQuiz([]questionReq{{Text: "q", Options: []optionReq{{Text: "a", IsCorrect: true}, {Text: "b", IsCorrect: true}}}})
	require.Error(t, err, "every answer correct")
	_, err = buildQuiz([]questionReq{{Text: "q", Options: []optionReq{{Text: "a", IsCorrect: true}, {Text: "A"}}}})
	require.Error(t, err, "duplicate answers")
	_, err = buildQuiz([]questionReq{{Text: "  ", Options: []optionReq{{Text: "a", IsCorrect: true}, {Text: "b"}}}})
	require.Error(t, err, "blank question")
	q, err := buildQuiz([]questionReq{{Prompt: "q", Options: []optionReq{{Label: "a", IsCorrect: true}, {Text: "b", IsCorrect: true}, {Text: "c"}}}})
	require.NoError(t, err)
	require.True(t, q[0].Multiple)
	require.Equal(t, 1.5, Round1(1.46))
}

func TestSeedHelpers(t *testing.T) {
	require.Equal(t, `{"a","b\"c","d\\e"}`, pgText([]string{"a", `b"c`, `d\e`}))
	require.Len(t, seedCourses, 40)
	mand := 0
	for _, c := range seedCourses {
		if c.mandatory {
			mand++
			require.Greater(t, c.months, 0, c.title)
		}
		require.NotEmpty(t, c.lessons, c.title)
		for _, q := range c.qs {
			require.NotEmpty(t, q.opts[0])
		}
	}
	require.Equal(t, 10, mand)
	require.Contains(t, lessonBody(seedCourses[0], "Intro", 0), "Part 1 of 3")
}
