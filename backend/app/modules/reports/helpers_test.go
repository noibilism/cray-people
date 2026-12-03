package reports_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// who logs in as a seeded demo user (cached by testkit).
func who(t testing.TB, tenant, name string) string {
	t.Helper()
	email := name + "@cray.test"
	if tenant == "acme" {
		email = "admin@acme.test"
	}
	return testkit.Demo(t, tenant, email).Access
}

func get(t testing.TB, tok, path string) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Path: path, Token: tok})
}

func send(t testing.TB, method, tok, path string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: tok, Body: body})
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func keys(list []any, field string) []string {
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, obj(it)[field].(string))
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// totalOf reads page.total from a list response.
func totalOf(r *testkit.Resp) int {
	pg := obj(r.JSON()["page"])
	f, _ := pg["total"].(float64)
	return int(f)
}

func parseCSV(t testing.TB, b []byte) [][]string {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))).ReadAll()
	require.NoError(t, err)
	return rows
}

// xlsxCells opens the workbook and returns the text of every cell of the first sheet in order.
func xlsxCells(t testing.TB, b []byte) []string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	require.NoError(t, err)
	names := map[string]bool{}
	var sheet []byte
	for _, f := range zr.File {
		names[f.Name] = true
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, err := f.Open()
			require.NoError(t, err)
			sheet, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/worksheets/sheet1.xml", "xl/styles.xml"} {
		require.True(t, names[n], "missing part %s", n)
	}
	var out []string
	rest := string(sheet)
	for {
		i := strings.Index(rest, "<c ")
		if i < 0 {
			break
		}
		rest = rest[i:]
		end := strings.Index(rest, "</c>")
		cell := rest[:end]
		if a, b2 := strings.Index(cell, "<t"), strings.Index(cell, "</t>"); a >= 0 && b2 > a {
			txt := cell[a:b2]
			txt = txt[strings.Index(txt, ">")+1:]
			out = append(out, txt)
		} else if a, b2 := strings.Index(cell, "<v>"), strings.Index(cell, "</v>"); a >= 0 && b2 > a {
			out = append(out, cell[a+3:b2])
		}
		rest = rest[end+4:]
	}
	return out
}

func mustJSON(t testing.TB, v any) []byte {
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
