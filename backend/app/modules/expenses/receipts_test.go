package expenses_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/lib/exprec/files"
)

func TestReceiptUploadDownload(t *testing.T) {
	store := memStore(t)
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	up := upload(t, emp, id, nil, png())
	require.Equal(t, 201, up.Status, string(up.Body))
	rid := up.Data()["id"].(string)
	require.Len(t, store.Keys(), 1)
	key := store.Keys()[0]
	require.True(t, strings.HasPrefix(key, "tenants/"), key)
	require.NotContains(t, key, "receipt.png")

	dl := call(t, "GET", "/me/expenses/"+id+"/receipts/"+rid, emp, nil)
	require.Equal(t, 200, dl.Status)
	require.Equal(t, "image/png", dl.Header.Get("Content-Type"))
	require.Contains(t, dl.Header.Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", dl.Header.Get("X-Content-Type-Options"))
	require.True(t, bytes.Equal(dl.Body, pngBytes))

	// drafts are private; once submitted the manager and finance can view it, an unrelated employee cannot
	require.Equal(t, 404, call(t, "GET", "/admin/expenses/"+id+"/receipts/"+rid, tok(t, "cray", ngozi), nil).Status)
	require.Equal(t, 200, submit(t, emp, id).Status)
	require.Equal(t, 200, call(t, "GET", "/admin/expenses/"+id+"/receipts/"+rid, tok(t, "cray", ngozi), nil).Status)
	require.Equal(t, 200, call(t, "GET", "/team/expenses/"+id+"/receipts/"+rid, tok(t, "cray", kwame), nil).Status)
	require.Equal(t, 404, call(t, "GET", "/me/expenses/"+id+"/receipts/"+rid, tok(t, "cray", chidi), nil).Status)
	require.Equal(t, 404, call(t, "GET", "/admin/expenses/"+id+"/receipts/"+rid, tok(t, "acme", adminA), nil).Status)
	require.Equal(t, 404, call(t, "GET", "/me/expenses/"+id+"/receipts/"+zero, emp, nil).Status)

	// delete removes it (draft only)
	require.Equal(t, 409, call(t, "DELETE", "/me/expenses/"+id+"/receipts/"+rid, emp, nil).Status)
	d := mkClaim(t, emp, nil)
	dr := upload(t, emp, d, nil, png()).Data()["id"].(string)
	require.Equal(t, 204, call(t, "DELETE", "/me/expenses/"+d+"/receipts/"+dr, emp, nil).Status)
	require.Equal(t, 404, call(t, "GET", "/me/expenses/"+d+"/receipts/"+dr, emp, nil).Status)
}

func TestReceiptUploadAbuse(t *testing.T) {
	memStore(t)
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	cases := map[string]struct {
		p      part
		fields map[string]string
		want   int
	}{
		"exe disguised as png": {part{filename: "a.png", data: append([]byte("MZ"), make([]byte, 64)...)}, nil, 422},
		"html":                 {part{filename: "a.html", ctype: "text/html", data: []byte("<script>alert(1)</script>")}, nil, 422},
		"svg":                  {part{filename: "a.svg", ctype: "image/svg+xml", data: []byte("<svg onload=alert(1)/>")}, nil, 422},
		"ext mismatch":         {part{filename: "a.pdf", data: pngBytes}, nil, 422},
		"empty":                {part{filename: "a.png", data: nil}, nil, 422},
		"no extension":         {part{filename: "receipt", data: pngBytes}, nil, 422},
		"unknown field":        {png(), map[string]string{"evil": "1"}, 422},
		"bad line id":          {png(), map[string]string{"line_id": "nope"}, 422},
		"foreign line id":      {png(), map[string]string{"line_id": zero}, 422},
		"wrong part name":      {part{name: "doc", filename: "a.png", data: pngBytes}, nil, 422},
		"traversal name":       {part{filename: "../../etc/passwd.png", data: pngBytes}, nil, 201},
	}
	for name, c := range cases {
		r := upload(t, emp, id, c.fields, c.p)
		require.Contains(t, []int{c.want, 400}, r.Status, name+" "+string(r.Body))
		if c.want == 201 && r.Status == 201 {
			require.NotContains(t, string(r.Body), "..")
		}
	}
	jr := call(t, "POST", "/me/expenses/"+id+"/receipts", emp, map[string]any{"file": "x"})
	require.Contains(t, []int{400, 415, 422}, jr.Status)
}

func TestReceiptLimitsAndState(t *testing.T) {
	memStore(t)
	emp := tok(t, "cray", tunde)
	id := mkClaim(t, emp, nil)
	// too large
	big := part{filename: "big.png", data: append(append([]byte{}, pngBytes...), make([]byte, files.Receipt.MaxBytes+10)...)}
	r := upload(t, emp, id, nil, big)
	require.Contains(t, []int{413, 422}, r.Status, string(r.Body))
	// after submit, no new receipts
	require.Equal(t, 200, submit(t, emp, id).Status)
	require.Equal(t, 409, upload(t, emp, id, nil, png()).Status)
	// foreign claim
	other := mkClaim(t, tok(t, "cray", chidi), nil)
	require.Equal(t, 404, upload(t, emp, other, nil, png()).Status)
}

func TestDuplicateReceiptFlag(t *testing.T) {
	memStore(t)
	emp := tok(t, "cray", tunde)
	data := append(append([]byte{}, pngBytes...), []byte("unique-"+strings.Repeat("x", 10))...)
	a := mkClaim(t, emp, nil)
	require.Equal(t, 201, upload(t, emp, a, nil, part{filename: "r.png", data: data}).Status)
	require.Equal(t, 200, submit(t, emp, a).Status)
	b := mkClaim(t, emp, nil)
	require.Equal(t, 201, upload(t, emp, b, nil, part{filename: "r.png", data: data}).Status)
	require.Equal(t, 200, submit(t, emp, b).Status)
	f := call(t, "GET", "/me/expenses/"+b, emp, nil).Data()["flags"]
	require.True(t, hasFlag(f, "duplicate_receipt"), "%v", f)
}
