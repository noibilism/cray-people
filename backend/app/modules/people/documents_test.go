package people_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func jsonOf(t *testing.T, b []byte) map[string]any {
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m), string(b))
	return m
}

func TestDocumentUploadListDownloadDelete(t *testing.T) {
	emp := empTok(t)
	rec := multipartReq(t, "/me/documents", emp, "passport.pdf", "application/pdf", []byte(pdfBytes), map[string]string{"type": "government_id", "name": "Passport", "expires_at": "2031-05-01"})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	d := jsonOf(t, rec.Body.Bytes())["data"].(map[string]any)
	id := str(d, "id")
	require.Equal(t, "pending", d["status"])
	require.Equal(t, "government_id", d["type"])
	require.Equal(t, "2031-05-01", d["expires_at"])

	dl := rawGet(t, emp, "/me/documents/"+id+"/download")
	require.Equal(t, 200, dl.Code)
	require.Equal(t, pdfBytes, dl.Body.String())
	require.Equal(t, "nosniff", dl.Header().Get("X-Content-Type-Options"))
	require.Contains(t, dl.Header().Get("Content-Disposition"), "attachment")
	require.Contains(t, dl.Header().Get("Cache-Control"), "no-store")

	// HR sees it on the person, verifies it, and the status is visible to the owner
	pid := meID(t, emp)
	hr := hrTok(t)
	require.Equal(t, 200, rawGet(t, hr, "/admin/people/"+pid+"/documents/"+id+"/download").Code)
	v := send(t, "POST", hr, "/admin/people/"+pid+"/documents/"+id+"/verify", nil)
	require.Equal(t, 200, v.Status, string(v.Body))
	require.Equal(t, "verified", v.Data()["status"])
	// verified documents cannot be rejected or verified again, nor deleted by the owner
	require.Equal(t, 409, send(t, "POST", hr, "/admin/people/"+pid+"/documents/"+id+"/verify", nil).Status)
	require.Equal(t, 409, send(t, "DELETE", emp, "/me/documents/"+id, nil).Status)

	// a second document: reject requires a reason, then the owner can remove it
	rec = multipartReq(t, "/me/documents", emp, "cert.png", "image/png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...), map[string]string{"type": "certificate"})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	id2 := str(jsonOf(t, rec.Body.Bytes())["data"].(map[string]any), "id")
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+pid+"/documents/"+id2+"/reject", map[string]any{"reason": " "}).Status)
	rj := send(t, "POST", hr, "/admin/people/"+pid+"/documents/"+id2+"/reject", map[string]any{"reason": "Blurry"})
	require.Equal(t, 200, rj.Status, string(rj.Body))
	require.Equal(t, "rejected", rj.Data()["status"])
	require.Equal(t, 204, send(t, "DELETE", emp, "/me/documents/"+id2, nil).Status)
	require.Equal(t, 404, get(t, emp, "/me/documents/"+id2+"/download").Status)

	// listing includes expiry status
	l := get(t, emp, "/me/documents")
	require.Equal(t, 200, l.Status)
	require.Contains(t, string(l.Body), id)
	require.NotContains(t, string(l.Body), id2)
	require.NotContains(t, string(l.Body), "storage_key")
	require.NotContains(t, string(l.Body), "tenants/")
}

func TestDocumentUploadAbuse(t *testing.T) {
	emp := empTok(t)
	big := bytes.Repeat([]byte("A"), 11<<20)
	big = append([]byte(pdfBytes), big...)
	cases := []struct {
		name, file, ctype string
		body              []byte
		fields            map[string]string
		want              int
	}{
		{"double extension php", "shell.php.pdf", "application/pdf", []byte("<?php system($_GET[0]); ?>"), nil, 422},
		{"html as pdf", "a.pdf", "application/pdf", []byte("<html><script>alert(1)</script></html>"), nil, 422},
		{"svg", "a.svg", "image/svg+xml", []byte("<svg xmlns='http://www.w3.org/2000/svg' onload='alert(1)'/>"), nil, 422},
		{"exe", "a.exe", "application/octet-stream", []byte("MZ\x90\x00"), nil, 422},
		{"empty", "a.pdf", "application/pdf", []byte{}, nil, 422},
		{"path traversal name", "../../etc/passwd.pdf", "application/pdf", []byte(pdfBytes), nil, 201},
		{"png bytes named pdf", "a.pdf", "application/pdf", []byte("\x89PNG\r\n\x1a\n0000"), nil, 422},
		{"too large", "big.pdf", "application/pdf", big, nil, 413},
		{"bad type", "a.pdf", "application/pdf", []byte(pdfBytes), map[string]string{"type": "weapon"}, 422},
		{"bad expiry", "a.pdf", "application/pdf", []byte(pdfBytes), map[string]string{"expires_at": "tomorrow"}, 422},
		{"no file", "\x00skip", "", nil, nil, 422},
	}
	for _, c := range cases {
		rec := multipartReq(t, "/me/documents", emp, c.file, c.ctype, c.body, c.fields)
		require.Equal(t, c.want, rec.Code, c.name+": "+rec.Body.String())
		if c.want == 201 {
			// the stored name is sanitised: no path separators
			d := jsonOf(t, rec.Body.Bytes())["data"].(map[string]any)
			require.False(t, strings.ContainsAny(str(d, "name"), `/\`), str(d, "name"))
			require.Equal(t, 204, send(t, "DELETE", emp, "/me/documents/"+str(d, "id"), nil).Status)
		}
	}
	// JSON instead of multipart is an unsupported media type
	require.Equal(t, 415, send(t, "POST", emp, "/me/documents", map[string]any{"a": 1}).Status)
	// unauthenticated upload
	require.Equal(t, 401, multipartReq(t, "/me/documents", "", "a.pdf", "application/pdf", []byte(pdfBytes), nil).Code)
}

func TestAdminDocumentUploadAndCrossTenantDownload(t *testing.T) {
	hr := hrTok(t)
	p := findPerson(t, "ibrahim.bello")
	pid := str(p, "id")
	rec := multipartReq(t, "/admin/people/"+pid+"/documents", hr, "visa.pdf", "application/pdf", []byte(pdfBytes), map[string]string{"type": "visa"})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	id := str(jsonOf(t, rec.Body.Bytes())["data"].(map[string]any), "id")
	require.Equal(t, 404, rawGet(t, acmeTok(t), "/admin/people/"+pid+"/documents/"+id+"/download").Code)
	require.Equal(t, 403, rawGet(t, empTok(t), "/admin/people/"+pid+"/documents/"+id+"/download").Code)
	// a document id under the wrong employee is not found
	other := findPerson(t, "amina.okafor")
	require.Equal(t, 404, rawGet(t, hr, "/admin/people/"+str(other, "id")+"/documents/"+id+"/download").Code)
	require.Equal(t, 404, send(t, "POST", hr, "/admin/people/"+str(other, "id")+"/documents/"+id+"/verify", nil).Status)
	require.Equal(t, "verified", get(t, hr, "/admin/people/"+pid).Data()["documents"].([]any)[0].(map[string]any)["status"], "HR uploads are stored verified")
	// concurrent decisions on a pending document: one wins
	emp := empTok(t)
	pid = meID(t, emp)
	up := multipartReq(t, "/me/documents", emp, "p.pdf", "application/pdf", []byte(pdfBytes), nil)
	require.Equal(t, 201, up.Code, up.Body.String())
	id = str(jsonOf(t, up.Body.Bytes())["data"].(map[string]any), "id")
	codes := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func() { codes <- send(t, "POST", hr, "/admin/people/"+pid+"/documents/"+id+"/verify", nil).Status }()
	}
	ok, all := 0, []int{}
	for i := 0; i < 4; i++ {
		c := <-codes
		all = append(all, c)
		if c == 200 {
			ok++
		}
	}
	require.Equal(t, 1, ok, "%v", all)
}
