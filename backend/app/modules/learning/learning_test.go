package learning_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/learning"
	"crayhr/app/testkit"
)

const (
	hrEmail  = "amina.okafor@cray.test"
	mgrEmail = "kwame.mensah@cray.test"
	empEmail = "tunde.bello@cray.test"
)

func tok(t *testing.T, tenant, email string) string { return testkit.Demo(t, tenant, email).Access }

func do(t *testing.T, method, path, token string, body any) *testkit.Resp {
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body})
}

func must(t *testing.T, r *testkit.Resp, status int) *testkit.Resp {
	t.Helper()
	require.Equal(t, status, r.Status, string(r.Body))
	return r
}

func sqlRow(t *testing.T, tenant, q string, args []any, dest ...any) {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, q, args...).Scan(dest...)
	}))
}

func sqlExec(t *testing.T, tenant, q string, args ...any) error {
	t.Helper()
	tid := testkit.TenantID(t, tenant)
	return core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	})
}

func pdfBytes() []byte {
	return []byte("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
}

// upload posts a multipart file to a course and returns the response.
func upload(t *testing.T, token, course, filename string, data []byte, fields map[string]string) *testkit.Resp {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		require.NoError(t, w.WriteField(k, v))
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
	h.Set("Content-Type", "application/octet-stream")
	part, err := w.CreatePart(h)
	require.NoError(t, err)
	_, _ = part.Write(data)
	require.NoError(t, w.Close())
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/learning/courses/" + course + "/content", Token: token, Raw: b.Bytes(),
		Headers: map[string]string{"Content-Type": w.FormDataContentType()}})
}

// quizBody is a course payload with two text lessons and two questions (the first option is correct).
func courseBody(title string, extra map[string]any) map[string]any {
	b := map[string]any{
		"title": title, "description": "QA course", "category": "QA", "pass_mark": 70, "certificate_months": 12,
		"lessons": []map[string]any{{"title": "Lesson one", "body": "Read this."}, {"title": "Lesson two", "body": "And this."}},
		"questions": []map[string]any{
			{"text": "Is 2+2=4?", "options": []map[string]any{{"text": "Yes", "is_correct": true}, {"text": "No"}}},
			{"text": "Pick the primes", "options": []map[string]any{{"text": "2", "is_correct": true}, {"text": "3", "is_correct": true}, {"text": "4"}}},
		},
	}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// newCourse creates and publishes a course as HR and returns its id.
func newCourse(t *testing.T, extra map[string]any) string {
	t.Helper()
	hr := tok(t, "cray", hrEmail)
	id := must(t, do(t, "POST", "/admin/learning/courses", hr, courseBody("QA "+testkit.Unique(), extra)), 201).Data()["id"].(string)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "published"}), 200)
	t.Cleanup(func() { do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "archived"}) })
	return id
}

type quizInfo struct {
	id        string
	questions []struct {
		id      string
		options []string
	}
}

func courseDetail(t *testing.T, token, id string) map[string]any {
	return must(t, do(t, "GET", "/learning/courses/"+id, token, nil), 200).Data()
}

func quizOf(t *testing.T, d map[string]any) quizInfo {
	var q quizInfo
	m, _ := d["quiz"].(map[string]any)
	require.NotNil(t, m, "course has a quiz")
	q.id = m["id"].(string)
	for _, x := range m["questions"].([]any) {
		qq := x.(map[string]any)
		var item struct {
			id      string
			options []string
		}
		item.id = qq["id"].(string)
		for _, o := range qq["options"].([]any) {
			item.options = append(item.options, o.(map[string]any)["id"].(string))
		}
		q.questions = append(q.questions, item)
	}
	return q
}

func answersFor(q quizInfo, picks [][]int) map[string]any {
	var a []map[string]any
	for i, qq := range q.questions {
		if i >= len(picks) {
			break
		}
		var ids []string
		for _, p := range picks[i] {
			ids = append(ids, qq.options[p])
		}
		a = append(a, map[string]any{"question_id": qq.id, "option_ids": ids})
	}
	return map[string]any{"answers": a}
}

func TestSeededCatalogueAndCompliance(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)

	courses := must(t, do(t, "GET", "/admin/learning/courses", hr, nil), 200).List()
	require.GreaterOrEqual(t, len(courses), 40)
	mandatory := 0
	for _, c := range courses {
		if c.(map[string]any)["mandatory"] == true {
			mandatory++
		}
	}
	require.GreaterOrEqual(t, mandatory, 10)

	comp := must(t, do(t, "GET", "/admin/learning/compliance", hr, nil), 200).Data()
	pct := comp["overall_pct"].(float64)
	t.Logf("seeded mandatory compliance: %.0f%%", pct)
	require.GreaterOrEqual(t, pct, 78.0, "seeded mandatory compliance is realistic")
	require.LessOrEqual(t, pct, 86.0)
	hm := comp["heatmap"].(map[string]any)
	rows, cols, vals := hm["rows"].([]any), hm["cols"].([]any), hm["values"].([]any)
	require.GreaterOrEqual(t, len(rows), 4)
	require.GreaterOrEqual(t, len(cols), 10)
	require.Len(t, vals, len(rows))
	for _, r := range vals {
		require.Len(t, r.([]any), len(cols))
	}
	require.NotEmpty(t, comp["courses"])
	require.NotEmpty(t, comp["expiring"])

	// the demo employee has mandatory courses still to do, none completed
	var done, total int
	sqlRow(t, "cray", `SELECT count(*) FILTER (WHERE x.status='completed'), count(*) FROM learn_enrolments x JOIN employees e ON e.id=x.employee_id WHERE x.mandatory AND lower(e.work_email)=$1`, []any{empEmail}, &done, &total)
	require.Equal(t, 0, done)
	require.GreaterOrEqual(t, total, 10)
	ml := must(t, do(t, "GET", "/me/learning", emp, nil), 200).Data()
	require.NotEmpty(t, ml["assigned"])
	st := ml["stats"].(map[string]any)
	require.Equal(t, float64(0), st["mandatory_done"])
	require.GreaterOrEqual(t, st["mandatory_total"].(float64), 10.0)

	// catalogue: first cards are the mandatory courses still open for me; every course has a quiz
	cat := must(t, do(t, "GET", "/learning/catalogue", emp, nil), 200).List()
	require.GreaterOrEqual(t, len(cat), 40)
	first := cat[0].(map[string]any)
	require.Equal(t, true, first["mandatory"])
	require.Equal(t, true, first["has_quiz"])
	require.NotNil(t, first["due_date"])

	// seeded quizzes: the first option is correct (the QA suite relies on it) and answers are not exposed
	d := courseDetail(t, emp, first["id"].(string))
	require.NotContains(t, string(must(t, do(t, "GET", "/learning/courses/"+first["id"].(string), emp, nil), 200).Body), "is_correct")
	q := quizOf(t, d)
	require.GreaterOrEqual(t, len(q.questions), 3)
	var wrong int
	sqlRow(t, "cray", `SELECT count(*) FROM learn_questions q WHERE NOT EXISTS (SELECT 1 FROM learn_options o WHERE o.question_id=q.id AND o.position=1 AND o.is_correct)`, nil, &wrong)
	require.Equal(t, 0, wrong)

	// history: three years of completions, certificates with unique codes
	var oldest time.Time
	var certs, uniq int
	sqlRow(t, "cray", `SELECT min(completed_at), (SELECT count(*) FROM learn_certificates), (SELECT count(DISTINCT code) FROM learn_certificates) FROM learn_enrolments WHERE status='completed'`, nil, &oldest, &certs, &uniq)
	require.Greater(t, certs, 1000)
	require.Equal(t, certs, uniq)
	require.True(t, oldest.Before(time.Now().AddDate(-2, -6, 0)), "completions reach back about three years, got %s", oldest)
}

func TestCourseAdminLifecycleAndAuth(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")

	must(t, do(t, "GET", "/admin/learning/courses", "", nil), 401)
	must(t, do(t, "GET", "/admin/learning/courses", emp, nil), 403)
	must(t, do(t, "POST", "/admin/learning/courses", emp, courseBody("Nope", nil)), 403)
	must(t, do(t, "GET", "/admin/learning/compliance", emp, nil), 403)
	must(t, do(t, "POST", "/admin/learning/assignments", emp, map[string]any{}), 403)
	must(t, do(t, "GET", "/learning/catalogue", "", nil), 401)
	must(t, do(t, "GET", "/me/learning", "", nil), 401)

	bad := map[string]map[string]any{
		"no title":      {"description": "x"},
		"blank title":   {"title": "   "},
		"mass assign":   courseBody("Valid title", map[string]any{"status": "published"}),
		"mass assign 2": courseBody("Valid title", map[string]any{"id": "00000000-0000-0000-0000-000000000001"}),
		"bad level":     courseBody("Valid title", map[string]any{"level": "wizard"}),
		"pass mark 0":   courseBody("Valid title", map[string]any{"pass_mark": 101}),
		"months":        courseBody("Valid title", map[string]any{"certificate_months": 500}),
		"no correct":    courseBody("Valid title", map[string]any{"questions": []map[string]any{{"text": "q", "options": []map[string]any{{"text": "a"}, {"text": "b"}}}}}),
		"all correct":   courseBody("Valid title", map[string]any{"questions": []map[string]any{{"text": "q", "options": []map[string]any{{"text": "a", "is_correct": true}, {"text": "b", "is_correct": true}}}}}),
		"one option":    courseBody("Valid title", map[string]any{"questions": []map[string]any{{"text": "q", "options": []map[string]any{{"text": "a", "is_correct": true}}}}}),
		"bad lesson":    courseBody("Valid title", map[string]any{"lessons": []map[string]any{{"title": "", "body": "x"}}}),
		"video lesson":  courseBody("Valid title", map[string]any{"lessons": []map[string]any{{"title": "v", "kind": "video"}}}),
	}
	for name, body := range bad {
		r := do(t, "POST", "/admin/learning/courses", hr, body)
		require.Equal(t, 422, r.Status, "%s: %s", name, string(r.Body))
	}

	// a draft: invisible to employees, cannot be assigned, cannot be published empty
	title := "Draft course " + testkit.Unique()
	c := must(t, do(t, "POST", "/admin/learning/courses", hr, courseBody(title, map[string]any{"mandatory": true})), 201).Data()
	id := c["id"].(string)
	require.Equal(t, "draft", c["status"])
	require.Equal(t, float64(2), c["lessons_count"])
	require.Equal(t, float64(2), c["questions_count"])
	must(t, do(t, "GET", "/learning/courses/"+id, emp, nil), 404)
	must(t, do(t, "POST", "/learning/courses/"+id+"/enrol", emp, nil), 404)
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": id, "target_type": "person", "target_name": "Tunde Bello", "mandatory": true}), 409)
	for _, x := range must(t, do(t, "GET", "/learning/catalogue", emp, nil), 200).List() {
		require.NotEqual(t, id, x.(map[string]any)["id"])
	}
	empty := must(t, do(t, "POST", "/admin/learning/courses", hr, map[string]any{"title": "Empty course " + testkit.Unique()}), 201).Data()["id"].(string)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+empty, hr, map[string]any{"status": "published"}), 422)

	// the editor sees correct answers, nobody else does
	d := must(t, do(t, "GET", "/admin/learning/courses/"+id, hr, nil), 200).Data()
	require.Contains(t, string(must(t, do(t, "GET", "/admin/learning/courses/"+id, hr, nil), 200).Body), "is_correct")
	require.Len(t, d["lessons"], 2)

	// edits and the status machine
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"title": "Renamed " + testkit.Unique(), "pass_mark": 80}), 200)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "nonsense"}), 422)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"id": "x"}), 422)
	p := must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "published"}), 200).Data()
	require.Equal(t, "published", p["status"])
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "draft"}), 409)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"lessons": []map[string]any{{"title": "x", "body": "y"}}}), 409)
	must(t, do(t, "GET", "/learning/courses/"+id, emp, nil), 200)
	// archiving hides it from the catalogue; an archived course can only be republished
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "archived"}), 200)
	must(t, do(t, "GET", "/learning/courses/"+id, emp, nil), 404)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"title": "Edit while archived"}), 409)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "published"}), 200)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+id, hr, map[string]any{"status": "archived"}), 200)

	// newest first, filters, pagination
	list := must(t, do(t, "GET", "/admin/learning/courses", hr, nil), 200).List()
	require.Equal(t, empty, list[0].(map[string]any)["id"], "the course created last is first")
	one := must(t, do(t, "GET", "/admin/learning/courses?limit=1", hr, nil), 200)
	require.Len(t, one.List(), 1)
	require.NotEmpty(t, one.JSON()["page"].(map[string]any)["next_cursor"])
	for _, x := range must(t, do(t, "GET", "/admin/learning/courses?status=archived&limit=100", hr, nil), 200).List() {
		require.Equal(t, "archived", x.(map[string]any)["status"])
	}
	must(t, do(t, "GET", "/admin/learning/courses?status=nope", hr, nil), 422)
	must(t, do(t, "GET", "/admin/learning/courses?cursor=garbage", hr, nil), 422)
	found := must(t, do(t, "GET", "/admin/learning/courses?q=Empty%20course", hr, nil), 200).List()
	require.NotEmpty(t, found)
	require.Empty(t, must(t, do(t, "GET", "/admin/learning/courses?q=%25", hr, nil), 200).List(), "wildcards in the search are literal")

	// another tenant sees nothing of this
	for _, c := range []struct{ m, p string }{{"GET", ""}, {"PATCH", ""}, {"GET", "/stats"}, {"POST", "/content"}} {
		var body any
		if c.m == "PATCH" {
			body = map[string]any{"title": "hijack"}
		}
		r := do(t, c.m, "/admin/learning/courses/"+id+c.p, acme, body)
		require.Equal(t, 404, r.Status, "%s %s: %s", c.m, c.p, string(r.Body))
	}
	must(t, do(t, "GET", "/admin/learning/courses/not-a-uuid", hr, nil), 404)
	for _, x := range must(t, do(t, "GET", "/admin/learning/courses", acme, nil), 200).List() {
		require.NotEqual(t, id, x.(map[string]any)["id"])
	}
	must(t, do(t, "POST", "/learning/courses/"+id+"/enrol", acme, nil), 404)
}

func TestUploadValidationStorageAndSignedURLs(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")
	course := must(t, do(t, "POST", "/admin/learning/courses", hr, map[string]any{"title": "Upload course " + testkit.Unique()}), 201).Data()["id"].(string)
	must(t, upload(t, "", course, "a.pdf", pdfBytes(), nil), 401)
	must(t, upload(t, emp, course, "a.pdf", pdfBytes(), nil), 403)
	must(t, upload(t, acme, course, "a.pdf", pdfBytes(), nil), 404)
	must(t, upload(t, hr, "00000000-0000-0000-0000-0000000000aa", "a.pdf", pdfBytes(), nil), 404)

	// rejected uploads store nothing
	var before int
	sqlRow(t, "cray", `SELECT count(*) FROM learn_files WHERE course_id=$1`, []any{course}, &before)
	eicar := []byte(`X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*`)
	zipBad := func() []byte {
		var b bytes.Buffer
		w := newZip(&b, map[string]string{"readme.txt": "no entry point"})
		_ = w
		return b.Bytes()
	}()
	for name, tc := range map[string]struct {
		file   string
		data   []byte
		status int
	}{
		"executable":         {"x.exe", []byte("MZ\x90\x00\x03"), 415},
		"exe renamed pdf":    {"x.pdf", []byte("MZ\x90\x00\x03\x00\x00\x00"), 415},
		"script":             {"x.mp4", []byte("#!/bin/sh\nrm -rf /\n#########"), 415},
		"html":               {"x.html", []byte("<script>alert(1)</script>"), 415},
		"text named pdf":     {"x.pdf", []byte("hello hello hello"), 415},
		"pdf with eicar":     {"x.pdf", append(pdfBytes(), eicar...), 422},
		"pdf with js":        {"x.pdf", append(pdfBytes(), []byte("/JavaScript (app.alert(1))")...), 422},
		"scorm no entry":     {"x.zip", zipBad, 422},
		"not a zip":          {"x.zip", []byte("PK\x03\x04garbage"), 422},
		"empty":              {"x.pdf", []byte{}, 422},
		"double ext exe":     {"x.pdf.exe", pdfBytes(), 415},
		"traversal filename": {"../../x.exe", pdfBytes(), 415},
	} {
		r := upload(t, hr, course, tc.file, tc.data, nil)
		require.Equal(t, tc.status, r.Status, "%s: %s", name, string(r.Body))
	}
	must(t, upload(t, hr, course, "x.pdf", pdfBytes(), map[string]string{"lesson_id": "not-a-uuid"}), 422)
	must(t, upload(t, hr, course, "x.pdf", pdfBytes(), map[string]string{"lesson_id": "00000000-0000-0000-0000-0000000000aa"}), 404)
	var after int
	sqlRow(t, "cray", `SELECT count(*) FROM learn_files WHERE course_id=$1`, []any{course}, &after)
	require.Equal(t, before, after)
	// no file part
	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/learning/courses/" + course + "/content", Token: hr, Raw: []byte("--x--\r\n"), Headers: map[string]string{"Content-Type": "multipart/form-data; boundary=x"}})
	require.Equal(t, 422, r.Status, string(r.Body))
	// too large for the global limit
	big := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("a"), 27<<20)...)
	require.Equal(t, 413, upload(t, hr, course, "big.pdf", big, nil).Status)

	// a good PDF becomes a lesson, stored under the tenant folder
	up := must(t, upload(t, hr, course, "Policy Handbook.pdf", pdfBytes(), map[string]string{"title": "Handbook"}), 201).Data()
	require.Equal(t, "document", up["kind"])
	require.Equal(t, "application/pdf", up["content_type"])
	var key, name, scanner string
	var tenantID string
	sqlRow(t, "cray", `SELECT storage_key, original_name, scanner, tenant_id::text FROM learn_files WHERE id=$1`, []any{up["file_id"]}, &key, &name, &scanner, &tenantID)
	require.True(t, strings.HasPrefix(key, "tenants/"+tenantID+"/learning/"), key)
	require.NotContains(t, key, "Handbook", "the stored name is random")
	require.Equal(t, "Policy Handbook.pdf", name)
	require.NotEmpty(t, scanner)
	// replacing the content of an existing lesson keeps the lesson
	up2 := must(t, upload(t, hr, course, "Second.pdf", pdfBytes(), map[string]string{"lesson_id": up["lesson_id"].(string)}), 201).Data()
	require.Equal(t, up["lesson_id"], up2["lesson_id"])
	// a SCORM package is accepted as a zip with a manifest
	var zb bytes.Buffer
	newZip(&zb, map[string]string{"imsmanifest.xml": "<manifest/>", "sco/index.html": "<html></html>"})
	sc := must(t, upload(t, hr, course, "pack.zip", zb.Bytes(), map[string]string{"title": "SCORM"}), 201).Data()
	require.Equal(t, "scorm", sc["kind"])
	var mp4 = append([]byte{0, 0, 0, 0x18}, []byte("ftypmp42\x00\x00\x00\x00mp42isom")...)
	vd := must(t, upload(t, hr, course, "intro.mp4", append(mp4, bytes.Repeat([]byte{1}, 4000)...), map[string]string{"title": "Intro video"}), 201).Data()
	require.Equal(t, "video", vd["kind"])

	// publish, then the employee gets signed URLs
	must(t, do(t, "PATCH", "/admin/learning/courses/"+course, hr, map[string]any{"status": "published"}), 200)
	t.Cleanup(func() { do(t, "PATCH", "/admin/learning/courses/"+course, hr, map[string]any{"status": "archived"}) })
	d := courseDetail(t, emp, course)
	var urls = map[string]string{}
	for _, l := range d["lessons"].([]any) {
		m := l.(map[string]any)
		require.NotNil(t, m["content_url"])
		urls[m["type"].(string)] = m["content_url"].(string)
	}
	require.Len(t, urls, 3, "document, scorm and video lessons")
	pdfURL := urls["document"]
	require.True(t, strings.HasPrefix(pdfURL, "/api/v1/public/cray/learning/files/"))
	path := strings.TrimPrefix(pdfURL, "/api/v1")

	// the URL is the credential: no sign in needed, correct type, nosniff, no sniffable disposition
	g := must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: path}), 200)
	require.Equal(t, "application/pdf", g.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", g.Header.Get("X-Content-Type-Options"))
	require.Contains(t, g.Header.Get("Content-Disposition"), "inline")
	require.Contains(t, g.Header.Get("Content-Security-Policy"), "sandbox")
	require.Equal(t, pdfBytes(), g.Body)
	sg := must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: strings.TrimPrefix(urls["scorm"], "/api/v1")}), 200)
	require.Equal(t, "application/zip", sg.Header.Get("Content-Type"))
	require.Contains(t, sg.Header.Get("Content-Disposition"), "attachment")
	// range requests for video seeking
	rg := testkit.Do(t, testkit.Req{Method: "GET", Path: strings.TrimPrefix(urls["video"], "/api/v1"), Headers: map[string]string{"Range": "bytes=0-9"}})
	require.Equal(t, 206, rg.Status)
	require.Len(t, rg.Body, 10)
	require.Equal(t, "video/mp4", rg.Header.Get("Content-Type"))
	require.Contains(t, rg.Header.Get("Content-Range"), "bytes 0-9/")
	require.Equal(t, 416, testkit.Do(t, testkit.Req{Method: "GET", Path: strings.TrimPrefix(urls["video"], "/api/v1"), Headers: map[string]string{"Range": "bytes=999999-"}}).Status)

	// tampering, another tenant's slug, garbage and expiry all look like a missing file
	tokenPart := path[strings.LastIndex(path, "/")+1:]
	flipped := tokenPart[:len(tokenPart)-2] + "AA"
	if strings.HasSuffix(tokenPart, "AA") {
		flipped = tokenPart[:len(tokenPart)-2] + "BB"
	}
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/" + flipped}), 404)
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/acme/learning/files/" + tokenPart}), 404)
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/nobody/learning/files/" + tokenPart}), 404)
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/garbage"}), 404)
	tid := testkit.TenantID(t, "cray")
	c := core.Svc().Crypto
	key2, _ := c.DeriveTenantKey(c.ActiveKeyID(), tid)
	fileID := uuidOf(t, up2["file_id"].(string))
	expired := learning.SignToken(key2, learning.Token{Tenant: tid, File: fileID, Expiry: time.Now().Add(-time.Minute).Unix()})
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/" + expired}), 404)
	valid := learning.SignToken(key2, learning.Token{Tenant: tid, File: fileID, Expiry: time.Now().Add(time.Minute).Unix()})
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/" + valid}), 200)
	// a validly signed token for a file id that does not exist
	ghost := learning.SignToken(key2, learning.Token{Tenant: tid, File: uuidOf(t, "00000000-0000-0000-0000-0000000000aa"), Expiry: time.Now().Add(time.Minute).Unix()})
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/" + ghost}), 404)
	// a token signed for acme's key but pointed at cray's file does not verify
	ak, _ := c.DeriveTenantKey(c.ActiveKeyID(), testkit.TenantID(t, "acme"))
	forged := learning.SignToken(ak, learning.Token{Tenant: tid, File: fileID, Expiry: time.Now().Add(time.Minute).Unix()})
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/files/" + forged}), 404)
}

func uuidOf(t *testing.T, s string) uuid.UUID {
	id, err := uuid.Parse(s)
	require.NoError(t, err)
	return id
}

func newZip(b *bytes.Buffer, files map[string]string) *zip.Writer {
	w := zip.NewWriter(b)
	for n, c := range files {
		f, _ := w.Create(n)
		_, _ = f.Write([]byte(c))
	}
	_ = w.Close()
	return w
}

func TestLearnerJourneyQuizCertificateAndVerify(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	mgr := tok(t, "cray", mgrEmail)
	hr := tok(t, "cray", hrEmail)
	course := newCourse(t, nil)

	// catalogue shows it as not started
	var card map[string]any
	for _, x := range must(t, do(t, "GET", "/learning/catalogue?q=QA&limit=100", emp, nil), 200).List() {
		if x.(map[string]any)["id"] == course {
			card = x.(map[string]any)
		}
	}
	require.NotNil(t, card)
	require.Equal(t, false, card["enrolled"])
	require.Equal(t, "not_started", card["status"])

	d := courseDetail(t, emp, course)
	require.NotContains(t, string(must(t, do(t, "GET", "/learning/courses/"+course, emp, nil), 200).Body), "is_correct", "answers are never sent before submit")
	lessons := d["lessons"].([]any)
	require.Len(t, lessons, 2)
	q := quizOf(t, d)
	l1, l2 := lessons[0].(map[string]any)["id"].(string), lessons[1].(map[string]any)["id"].(string)

	// validation of progress and attempts
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{}), 422)
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "done"}), 422)
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "completed", "extra": 1}), 422)
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"position_seconds": -4}), 422)
	must(t, do(t, "POST", "/learning/lessons/00000000-0000-0000-0000-0000000000aa/progress", emp, map[string]any{"status": "completed"}), 404)
	must(t, do(t, "POST", "/learning/quizzes/00000000-0000-0000-0000-0000000000aa/attempt", emp, map[string]any{"answers": []any{}}), 404)
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, map[string]any{"answers": []map[string]any{{"question_id": "x", "option_ids": []string{}}}}), 422)

	// resume position: progress on lesson one is remembered, and it auto enrols
	p := must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "in_progress", "position_seconds": 95, "spent_seconds": 120}), 200).Data()
	require.Equal(t, false, p["complete"])
	require.Equal(t, float64(95), p["position_seconds"])
	require.Equal(t, "in_progress", p["status"])
	d = courseDetail(t, emp, course)
	require.Equal(t, true, d["enrolled"])
	require.Equal(t, map[string]any{"lesson_id": l1, "position_seconds": float64(95)}, d["resume"])
	// enrolling again is harmless
	must(t, do(t, "POST", "/learning/courses/"+course+"/enrol", emp, nil), 200)

	// a quiz with answers needs the lessons first; a blank submission is allowed and fails
	right := answersFor(q, [][]int{{0}, {0, 1}})
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, right), 409)
	bl := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, map[string]any{"answers": []any{}}), 200).Data()
	require.Equal(t, false, bl["passed"])
	require.Equal(t, float64(0), bl["score"])
	require.Nil(t, bl["certificate_id"])

	// complete lesson one: 1 of 3 steps
	p = must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "completed"}), 200).Data()
	require.Equal(t, true, p["complete"])
	require.Equal(t, float64(33), p["progress"])
	require.Equal(t, float64(95), p["position_seconds"], "position survives completion")
	// a completed lesson stays completed
	p = must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "in_progress", "position_seconds": 5}), 200).Data()
	require.Equal(t, true, p["complete"])
	p = must(t, do(t, "POST", "/learning/lessons/"+l2+"/progress", emp, map[string]any{"status": "completed"}), 200).Data()
	require.Equal(t, float64(67), p["progress"])
	require.Equal(t, false, p["course_completed"])

	// wrong answers fail without revealing the right ones
	wrong := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, answersFor(q, [][]int{{1}, {2}})), 200)
	require.Equal(t, false, wrong.Data()["passed"])
	require.Equal(t, float64(0), wrong.Data()["score"])
	for _, ids := range q.questions {
		for _, o := range ids.options {
			require.NotContains(t, string(wrong.Body), o, "option ids are not echoed back")
		}
	}
	// half right is below the 70 pass mark; extra ticks make a multiple choice answer wrong
	half := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, answersFor(q, [][]int{{0}, {0}})), 200).Data()
	require.Equal(t, float64(50), half["score"])
	require.Equal(t, false, half["passed"])
	require.Equal(t, float64(1), half["attempts_left"], "two real failures; the blank attempt did not count")
	// the third consecutive failure starts the cooldown
	third := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, answersFor(q, [][]int{{1}, {1}})), 200).Data()
	require.Equal(t, float64(0), third["attempts_left"])
	require.Equal(t, float64(15), third["retry_after_minutes"])
	r := do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, right)
	require.Equal(t, 429, r.Status, string(r.Body))
	require.NotEmpty(t, r.Header.Get("Retry-After"))
	// the cooldown passes: age the failed attempts
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_attempts SET created_at = created_at - interval '1 hour' WHERE quiz_id=$1`, q.id))
	// unknown question/option ids and duplicates are rejected
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, map[string]any{"answers": []map[string]any{{"question_id": uuid.NewString(), "option_ids": []string{}}}}), 422)
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, map[string]any{"answers": []map[string]any{{"question_id": q.questions[0].id, "option_ids": []string{uuid.NewString()}}}}), 422)
	dup := map[string]any{"answers": []map[string]any{{"question_id": q.questions[0].id, "option_ids": []string{q.questions[0].options[0]}}, {"question_id": q.questions[0].id, "option_ids": []string{q.questions[0].options[0]}}}}
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, dup), 422)

	// pass: certificate issued, enrolment complete, event emitted once
	ok := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, right), 200).Data()
	require.Equal(t, true, ok["passed"])
	require.Equal(t, float64(100), ok["score"])
	require.Equal(t, true, ok["course_completed"])
	cert := ok["certificate_id"].(string)
	require.NotEmpty(t, cert)
	// passing again does not issue a second certificate or event
	again := must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, right), 200).Data()
	require.Equal(t, cert, again["certificate_id"])
	var certs, events int
	sqlRow(t, "cray", `SELECT (SELECT count(*) FROM learn_certificates c JOIN learn_enrolments x ON x.id=c.enrolment_id WHERE x.course_id=$1),
		(SELECT count(*) FROM domain_events WHERE name='course.completed' AND object_id=$1)`, []any{course}, &certs, &events)
	require.Equal(t, 1, certs)
	require.Equal(t, 1, events)

	d = courseDetail(t, emp, course)
	require.Equal(t, "completed", d["status"])
	require.Equal(t, float64(100), d["progress"])
	require.Equal(t, cert, d["certificate_id"])
	ml := must(t, do(t, "GET", "/me/learning", emp, nil), 200).Data()
	has := func(group string) bool {
		for _, x := range ml[group].([]any) {
			if x.(map[string]any)["id"] == course {
				return true
			}
		}
		return false
	}
	require.True(t, has("completed"))
	require.False(t, has("assigned"))
	require.False(t, has("in_progress"))
	var listed bool
	var code string
	for _, c := range ml["certificates"].([]any) {
		if c.(map[string]any)["id"] == cert {
			listed, code = true, c.(map[string]any)["code"].(string)
		}
	}
	require.True(t, listed)
	require.Greater(t, ml["stats"].(map[string]any)["hours"].(float64), 0.0)

	// the PDF: mine only, proper headers
	pdf := must(t, do(t, "GET", "/me/certificates/"+cert, emp, nil), 200)
	require.Equal(t, "application/pdf", pdf.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", pdf.Header.Get("X-Content-Type-Options"))
	require.Contains(t, pdf.Header.Get("Content-Disposition"), ".pdf")
	require.True(t, bytes.HasPrefix(pdf.Body, []byte("%PDF-")))
	require.Contains(t, string(pdf.Body), code)
	require.Contains(t, string(pdf.Body), "Tunde Bello")
	must(t, do(t, "GET", "/me/certificates/"+cert, mgr, nil), 404)
	must(t, do(t, "GET", "/me/certificates/"+cert, hr, nil), 404)
	must(t, do(t, "GET", "/me/certificates/"+cert, tok(t, "acme", "admin@acme.test"), nil), 404)
	must(t, do(t, "GET", "/me/certificates/"+cert, "", nil), 401)
	must(t, do(t, "GET", "/me/certificates/not-a-uuid", emp, nil), 404)

	// public verification: no sign in, masked name, no ids
	v := must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/certificates/" + strings.ToLower(code)}), 200)
	vd := v.Data()
	require.Equal(t, true, vd["valid"])
	require.Equal(t, "valid", vd["status"])
	require.Equal(t, "Tunde B.", vd["holder"])
	require.NotContains(t, string(v.Body), "Bello")
	require.NotContains(t, string(v.Body), "employee")
	// another tenant's verification page does not know this code
	must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/acme/learning/certificates/" + code}), 404)
	for _, bad := range []string{"CP-AAAA-BBBB-CCCC", "nonsense", "CP-AAAA-BBBB-CCC0", "%27%20OR%201=1--"} {
		must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/certificates/" + bad}), 404)
	}
	// expiry and revocation change the verdict
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_certificates SET expires_at = now() - interval '1 day' WHERE id=$1`, cert))
	require.Equal(t, "expired", must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/certificates/" + code}), 200).Data()["status"])
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_certificates SET revoked_at = now() WHERE id=$1`, cert))
	require.Equal(t, "revoked", must(t, testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/certificates/" + code}), 200).Data()["status"])
	must(t, do(t, "GET", "/me/certificates/"+cert, emp, nil), 404)

	// the verify endpoint is rate limited per address
	limited := 0
	for i := 0; i < 40; i++ {
		r := testkit.Do(t, testkit.Req{Method: "GET", Path: "/public/cray/learning/certificates/CP-AAAA-BBBB-CCCC", IP: "203.0.113.77"})
		if r.Status == 429 {
			limited++
		}
	}
	require.Greater(t, limited, 0, "verify is rate limited")
}

func TestExpiredCompletionRenewsOnReEnrol(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	course := newCourse(t, map[string]any{"questions": []map[string]any{}})
	d := courseDetail(t, emp, course)
	require.Nil(t, d["quiz"])
	l1, l2 := d["lessons"].([]any)[0].(map[string]any)["id"].(string), d["lessons"].([]any)[1].(map[string]any)["id"].(string)
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "completed"}), 200)
	done := must(t, do(t, "POST", "/learning/lessons/"+l2+"/progress", emp, map[string]any{"status": "completed"}), 200).Data()
	require.Equal(t, true, done["course_completed"], "a course without a quiz completes with its last lesson")
	first := done["certificate_id"].(string)
	// the certificate lapses: the course shows as renewal due and a re-enrol starts over
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_enrolments SET expires_at = now() - interval '1 day' WHERE course_id=$1`, course))
	d = courseDetail(t, emp, course)
	require.Equal(t, "expired", d["status"])
	require.Nil(t, d["certificate_id"], "an expired certificate is not offered for download")
	must(t, do(t, "POST", "/learning/courses/"+course+"/enrol", emp, nil), 200)
	d = courseDetail(t, emp, course)
	require.Equal(t, "enrolled", d["status"])
	require.Equal(t, float64(0), d["progress"])
	must(t, do(t, "POST", "/learning/lessons/"+l1+"/progress", emp, map[string]any{"status": "completed"}), 200)
	done = must(t, do(t, "POST", "/learning/lessons/"+l2+"/progress", emp, map[string]any{"status": "completed"}), 200).Data()
	require.Equal(t, true, done["course_completed"])
	require.NotEqual(t, first, done["certificate_id"], "renewal issues a new certificate")
	var events int
	sqlRow(t, "cray", `SELECT count(*) FROM domain_events WHERE name='course.completed' AND object_id=$1`, []any{course}, &events)
	require.Equal(t, 2, events)
}

func TestAssignmentFanOutIsAsyncAndIdempotent(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")
	tid := testkit.TenantID(t, "cray")
	course := newCourse(t, nil)
	due := time.Now().AddDate(0, 0, 30).Format("2006-01-02")

	var deptID, deptName string
	var members int
	sqlRow(t, "cray", `SELECT d.id::text, d.name, (SELECT count(*) FROM employees e WHERE e.department_id IN (WITH RECURSIVE t(id) AS (SELECT d.id UNION ALL SELECT c.id FROM departments c JOIN t ON c.parent_id=t.id) SELECT id FROM t) AND e.status IN ('active','on_leave','notice'))
		FROM departments d WHERE d.id = (SELECT department_id FROM employees WHERE lower(work_email)=$1)`, []any{empEmail}, &deptID, &deptName, &members)
	require.Greater(t, members, 4)

	// validation
	for name, body := range map[string]map[string]any{
		"no course":      {"target_type": "department", "target_id": deptID},
		"bad type":       {"course_id": course, "target_type": "galaxy", "target_id": deptID},
		"bad id":         {"course_id": course, "target_type": "department", "target_id": "xyz"},
		"unknown id":     {"course_id": course, "target_type": "department", "target_id": uuid.NewString()},
		"unknown name":   {"course_id": course, "target_type": "department", "target_name": "No Such Department"},
		"no target":      {"course_id": course, "target_type": "department"},
		"past due":       {"course_id": course, "target_type": "department", "target_id": deptID, "due_date": "2020-01-01"},
		"bad due":        {"course_id": course, "target_type": "department", "target_id": deptID, "due_date": "next week"},
		"extra field":    {"course_id": course, "target_type": "department", "target_id": deptID, "audience": 99999},
		"foreign dept":   {"course_id": course, "target_type": "department", "target_id": foreignDept(t)},
		"unknown person": {"course_id": course, "target_type": "person", "target_name": "Nobody Atall"},
	} {
		r := do(t, "POST", "/admin/learning/assignments", hr, body)
		require.Equal(t, 422, r.Status, "%s: %s", name, string(r.Body))
	}
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": uuid.NewString(), "target_type": "department", "target_id": deptID}), 404)
	must(t, do(t, "POST", "/admin/learning/assignments", acme, map[string]any{"course_id": course, "target_type": "department", "target_id": deptID}), 404)

	// assign by department name (the UI sends a name): accepted and queued, nothing enrolled yet
	r := must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": course, "target_type": "department", "target_name": strings.ToUpper(deptName), "due_date": due, "mandatory": true}), 202)
	a := r.Data()
	require.Equal(t, "pending", a["status"])
	require.Equal(t, float64(members), a["audience"])
	aid := a["id"].(string)
	var n int
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1`, []any{course}, &n)
	require.Equal(t, 0, n, "fan out is asynchronous")
	var ml = must(t, do(t, "GET", "/me/learning", emp, nil), 200).Data()
	for _, x := range ml["assigned"].([]any) {
		require.NotEqual(t, course, x.(map[string]any)["id"])
	}

	// the worker pass creates the enrolments
	require.NoError(t, learning.RunFanOutTenant(context.Background(), tid))
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1 AND mandatory AND due_date=$2 AND assignment_id=$3`, []any{course, due, aid}, &n)
	require.Equal(t, members, n)
	var status string
	var enrolled int
	sqlRow(t, "cray", `SELECT status, enrolled FROM learn_assignments WHERE id=$1`, []any{aid}, &status, &enrolled)
	require.Equal(t, "done", status)
	require.Equal(t, members, enrolled)
	var ev, notes int
	sqlRow(t, "cray", `SELECT count(*) FROM domain_events WHERE name='course.assigned' AND object_id=$1`, []any{course}, &ev)
	require.Equal(t, members, ev)
	sqlRow(t, "cray", `SELECT count(*) FROM notifications WHERE kind='learning.assigned' AND link=$1`, []any{"/learning/" + course}, &notes)
	require.Greater(t, notes, 0)

	// the employee sees it as assigned and mandatory with the due date
	ml = must(t, do(t, "GET", "/me/learning", emp, nil), 200).Data()
	var mine map[string]any
	for _, x := range ml["assigned"].([]any) {
		if x.(map[string]any)["id"] == course {
			mine = x.(map[string]any)
		}
	}
	require.NotNil(t, mine)
	require.Equal(t, true, mine["mandatory"])
	require.Equal(t, due, mine["due_date"])

	// idempotent: running again, and running concurrently, changes nothing
	require.NoError(t, learning.RunFanOutTenant(context.Background(), tid))
	require.NoError(t, learning.FanOut(context.Background(), tid, uuidOf(t, aid)))
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_assignments SET status='pending' WHERE id=$1`, aid))
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { errs <- learning.FanOut(context.Background(), tid, uuidOf(t, aid)) }()
	}
	for i := 0; i < 4; i++ {
		require.NoError(t, <-errs)
	}
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1`, []any{course}, &n)
	require.Equal(t, members, n)
	sqlRow(t, "cray", `SELECT count(*) FROM domain_events WHERE name='course.assigned' AND object_id=$1`, []any{course}, &ev)
	require.Equal(t, members, ev, "one event per person however often the job runs")

	// a second assignment to one person: person lookup by name, earlier due date wins, mandatory sticks
	sooner := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": course, "target_type": "person", "target_name": "Tunde Bello", "due_date": sooner, "mandatory": false}), 202)
	require.NoError(t, learning.RunFanOutTenant(context.Background(), tid))
	var dd time.Time
	var mand bool
	sqlRow(t, "cray", `SELECT x.due_date, x.mandatory FROM learn_enrolments x JOIN employees e ON e.id=x.employee_id WHERE x.course_id=$1 AND lower(e.work_email)=$2`, []any{course, empEmail}, &dd, &mand)
	require.Equal(t, sooner, dd.Format("2006-01-02"))
	require.True(t, mand)

	// by entity and by role
	var entID, roleID string
	sqlRow(t, "cray", `SELECT entity_id::text FROM employees WHERE lower(work_email)=$1`, []any{empEmail}, &entID)
	sqlRow(t, "cray", `SELECT id::text FROM roles WHERE key='hr_admin'`, nil, &roleID)
	byEnt := newCourse(t, nil)
	byRole := newCourse(t, nil)
	var entMembers, roleMembers int
	sqlRow(t, "cray", `SELECT count(*) FROM employees WHERE entity_id=$1 AND status IN ('active','on_leave','notice')`, []any{entID}, &entMembers)
	sqlRow(t, "cray", `SELECT count(DISTINCT e.id) FROM employees e JOIN user_roles ur ON ur.user_id=e.user_id WHERE ur.role_id=$1 AND e.status IN ('active','on_leave','notice')`, []any{roleID}, &roleMembers)
	require.Greater(t, roleMembers, 0)
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": byEnt, "target_type": "entity", "target_id": entID}), 202)
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": byRole, "target_type": "role", "target_id": roleID, "mandatory": true}), 202)
	require.NoError(t, learning.RunFanOutTenant(context.Background(), tid))
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1`, []any{byEnt}, &n)
	require.Equal(t, entMembers, n)
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1`, []any{byRole}, &n)
	require.Equal(t, roleMembers, n)

	// inactive people are never enrolled
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments x JOIN employees e ON e.id=x.employee_id WHERE x.course_id IN ($1,$2,$3) AND e.status NOT IN ('active','on_leave','notice')`, []any{course, byEnt, byRole}, &n)
	require.Equal(t, 0, n)

	// the list of assignments and course stats reflect it
	list := must(t, do(t, "GET", "/admin/learning/assignments?course_id="+course, hr, nil), 200).List()
	require.Len(t, list, 2)
	must(t, do(t, "GET", "/admin/learning/assignments?course_id=bad", hr, nil), 422)
	st := must(t, do(t, "GET", "/admin/learning/courses/"+course+"/stats", hr, nil), 200).Data()
	require.Equal(t, float64(members), st["assigned"])
	require.Equal(t, float64(0), st["completed"])
	require.Equal(t, float64(0), st["completion_pct"])
	_ = emp
}

func foreignDept(t *testing.T) string {
	var id string
	sqlRow(t, "acme", `SELECT coalesce((SELECT id::text FROM departments ORDER BY id LIMIT 1), $1)`, []any{uuid.NewString()}, &id)
	return id
}

func TestComplianceExpiringAndStats(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	acme := tok(t, "acme", "admin@acme.test")
	c := must(t, do(t, "GET", "/admin/learning/compliance", hr, nil), 200).Data()
	courses := c["courses"].([]any)
	require.NotEmpty(t, courses)
	first := courses[0].(map[string]any)
	require.Contains(t, first, "completion_pct")
	require.Contains(t, first, "overdue")
	require.Contains(t, first, "assigned")
	require.Greater(t, c["overdue"].(float64), 0.0, "some seeded mandatory work is overdue")
	// every heatmap cell is a percent or -1 (not assigned)
	for _, row := range c["heatmap"].(map[string]any)["values"].([]any) {
		for _, v := range row.([]any) {
			require.GreaterOrEqual(t, v.(float64), -1.0)
			require.LessOrEqual(t, v.(float64), 100.0)
		}
	}
	// the other tenant has its own picture
	ac := must(t, do(t, "GET", "/admin/learning/compliance", acme, nil), 200).Data()
	for _, x := range ac["courses"].([]any) {
		for _, y := range courses {
			require.NotEqual(t, x.(map[string]any)["id"], y.(map[string]any)["id"])
		}
	}

	exp := must(t, do(t, "GET", "/admin/learning/compliance/expiring?days=90&limit=100", hr, nil), 200).List()
	require.NotEmpty(t, exp)
	prev := ""
	for _, x := range exp {
		m := x.(map[string]any)
		require.GreaterOrEqual(t, m["expires_at"].(string), prev, "soonest first")
		prev = m["expires_at"].(string)
		require.LessOrEqual(t, m["days_left"].(float64), 90.0)
		require.GreaterOrEqual(t, m["days_left"].(float64), -30.0)
		require.NotEmpty(t, m["employee"])
	}
	narrow := must(t, do(t, "GET", "/admin/learning/compliance/expiring?days=1&limit=100", hr, nil), 200).List()
	require.LessOrEqual(t, len(narrow), len(exp))
	for _, q := range []string{"days=0", "days=366", "days=x", "limit=0", "cursor=junk"} {
		must(t, do(t, "GET", "/admin/learning/compliance/expiring?"+q, hr, nil), 422)
	}
	must(t, do(t, "GET", "/admin/learning/compliance/expiring", emp, nil), 403)

	// stats of a seeded course
	id := first["id"].(string)
	st := must(t, do(t, "GET", "/admin/learning/courses/"+id+"/stats", hr, nil), 200).Data()
	require.Equal(t, first["assigned"], st["assigned"])
	require.Equal(t, first["completion_pct"], st["completion_pct"])
	require.Greater(t, st["avg_score"].(float64), 70.0)
	require.Greater(t, st["pass_rate"].(float64), 50.0)
	must(t, do(t, "GET", "/admin/learning/courses/"+id+"/stats", emp, nil), 403)
	must(t, do(t, "GET", "/admin/learning/courses/"+id+"/stats", acme, nil), 404)
}

func TestSearchIsTenantScoped(t *testing.T) {
	ctx := context.Background()
	search := func(tenant, q string) []learning.SearchHit {
		var out []learning.SearchHit
		require.NoError(t, core.WithTenantTx(ctx, testkit.TenantID(t, tenant), func(ctx context.Context, db core.DBTX) error {
			var err error
			out, err = learning.Search(ctx, db, q, 10)
			return err
		}))
		return out
	}
	hits := search("cray", "aml")
	require.NotEmpty(t, hits)
	require.Equal(t, "course", hits[0].Type)
	require.Contains(t, hits[0].Title, "AML")
	require.Equal(t, "/learning/"+hits[0].ID.String(), hits[0].Href)
	own := map[uuid.UUID]bool{}
	for _, h := range hits {
		own[h.ID] = true
	}
	for _, h := range search("acme", "aml") {
		require.False(t, own[h.ID], "another tenant's search never returns this tenant's courses")
	}
	require.Empty(t, search("cray", "a"), "one letter is too short")
	require.Empty(t, search("cray", "%"), "wildcards are literal")
	require.Empty(t, search("cray", "' OR 1=1 --"))
	require.LessOrEqual(t, len(search("cray", "ing")), 10)
	// drafts are not searchable
	hr := tok(t, "cray", hrEmail)
	title := "Zebra crossing " + testkit.Unique()
	must(t, do(t, "POST", "/admin/learning/courses", hr, courseBody(title, nil)), 201)
	require.Empty(t, search("cray", "Zebra crossing "+title[len(title)-6:]))
}

func TestCatalogueFiltersPaginationAndBudgets(t *testing.T) {
	emp := tok(t, "cray", empEmail)
	hr := tok(t, "cray", hrEmail)
	p1 := must(t, do(t, "GET", "/learning/catalogue?limit=5", emp, nil), 200)
	require.Len(t, p1.List(), 5)
	p2 := must(t, do(t, "GET", "/learning/catalogue?limit=5&page=2", emp, nil), 200)
	require.Len(t, p2.List(), 5)
	require.NotEqual(t, p1.List()[0].(map[string]any)["id"], p2.List()[0].(map[string]any)["id"])
	must(t, do(t, "GET", "/learning/catalogue?limit=0", emp, nil), 422)
	must(t, do(t, "GET", "/learning/catalogue?page=0", emp, nil), 422)
	require.LessOrEqual(t, len(must(t, do(t, "GET", "/learning/catalogue?limit=100000", emp, nil), 200).List()), 100)
	cat := must(t, do(t, "GET", "/learning/catalogue?category=Compliance&limit=100", emp, nil), 200).List()
	require.NotEmpty(t, cat)
	for _, x := range cat {
		require.Equal(t, "Compliance", x.(map[string]any)["category"])
	}
	require.Empty(t, must(t, do(t, "GET", "/learning/catalogue?q=%25", emp, nil), 200).List())
	require.NotEmpty(t, must(t, do(t, "GET", "/learning/catalogue?q=aml", emp, nil), 200).List())

	for _, c := range []struct {
		path, token string
		max         int
	}{
		{"/learning/catalogue?limit=100", emp, 3},
		{"/me/learning", emp, 8},
		{"/admin/learning/courses", hr, 3},
		{"/admin/learning/compliance", hr, 8},
	} {
		r := must(t, do(t, "GET", c.path, c.token, nil), 200)
		h := r.Header.Get("X-DB-Query-Count")
		if h == "" {
			t.Logf("X-DB-Query-Count not emitted by core; %s budget %d unchecked", c.path, c.max)
			continue
		}
		var n int
		_, err := fmt.Sscan(h, &n)
		require.NoError(t, err)
		require.LessOrEqual(t, n, c.max, c.path)
	}
}

func TestWorkerSweepAndCoursePatch(t *testing.T) {
	hr := tok(t, "cray", hrEmail)
	emp := tok(t, "cray", empEmail)
	ctx := context.Background()
	course := newCourse(t, nil)
	var deptID string
	sqlRow(t, "cray", `SELECT department_id::text FROM employees WHERE lower(work_email)=$1`, []any{empEmail}, &deptID)
	must(t, do(t, "POST", "/admin/learning/assignments", hr, map[string]any{"course_id": course, "target_type": "department", "target_id": deptID}), 202)
	// the all-tenant sweep (what the background worker runs each minute) picks it up
	n, err := learning.RunFanOut(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 1)
	var enrolled int
	sqlRow(t, "cray", `SELECT count(*) FROM learn_enrolments WHERE course_id=$1`, []any{course}, &enrolled)
	require.Greater(t, enrolled, 0)
	n, err = learning.RunFanOut(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, n, "nothing left to do")

	// a stuck job (claimed long ago and never finished) is picked up again
	var aid string
	sqlRow(t, "cray", `SELECT id::text FROM learn_assignments WHERE course_id=$1`, []any{course}, &aid)
	require.NoError(t, sqlExec(t, "cray", `UPDATE learn_assignments SET status='running', claimed_at=now() - interval '1 hour', finished_at=NULL WHERE id=$1`, aid))
	n, err = learning.RunFanOut(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 1)
	var st string
	sqlRow(t, "cray", `SELECT status FROM learn_assignments WHERE id=$1`, []any{aid}, &st)
	require.Equal(t, "done", st)

	// editing a draft: replace questions, lessons and the pass mark
	draft := must(t, do(t, "POST", "/admin/learning/courses", hr, courseBody("Patch me "+testkit.Unique(), nil)), 201).Data()["id"].(string)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+draft, hr, map[string]any{
		"pass_mark": 90, "mandatory": true, "certificate_months": 24, "category": "Security", "level": "advanced", "duration_minutes": 55,
		"lessons":   []map[string]any{{"title": "Only lesson", "body": "text"}},
		"questions": []map[string]any{{"text": "New question?", "options": []map[string]any{{"text": "A", "is_correct": true}, {"text": "B"}}}},
	}), 200)
	d := must(t, do(t, "GET", "/admin/learning/courses/"+draft, hr, nil), 200).Data()
	require.Len(t, d["quiz"].(map[string]any)["questions"], 1)
	require.Equal(t, float64(90), d["quiz"].(map[string]any)["pass_mark"])
	require.Len(t, d["lessons"], 1, "the text lessons were replaced")
	must(t, do(t, "PATCH", "/admin/learning/courses/"+draft, hr, map[string]any{"pass_mark": 60}), 200)
	// removing every question removes the quiz
	must(t, do(t, "PATCH", "/admin/learning/courses/"+draft, hr, map[string]any{"questions": []map[string]any{}}), 200)
	require.Nil(t, must(t, do(t, "GET", "/admin/learning/courses/"+draft, hr, nil), 200).Data()["quiz"])

	// once someone has attempted the quiz it can no longer be replaced
	pub := newCourse(t, nil)
	pd := courseDetail(t, emp, pub)
	q := quizOf(t, pd)
	must(t, do(t, "POST", "/learning/quizzes/"+q.id+"/attempt", emp, map[string]any{"answers": []any{}}), 200)
	must(t, do(t, "PATCH", "/admin/learning/courses/"+pub, hr, map[string]any{"questions": []map[string]any{{"text": "x", "options": []map[string]any{{"text": "A", "is_correct": true}, {"text": "B"}}}}}), 409)
	// audit trail exists for the mutations
	var audits int
	sqlRow(t, "cray", `SELECT count(*) FROM audit_log WHERE action IN ('learning.course.create','learning.course.update','learning.assignment.create','learning.assignment.fanout') AND object_id=$1`, []any{course}, &audits)
	require.GreaterOrEqual(t, audits, 3)
}
