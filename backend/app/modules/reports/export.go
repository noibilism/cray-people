package reports

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// currencyExponent returns the number of minor unit digits of an ISO 4217 currency.
func currencyExponent(cur string) int {
	switch strings.ToUpper(cur) {
	case "JPY", "KRW", "UGX", "RWF", "XOF", "XAF", "VND", "CLP", "PYG", "BIF", "DJF", "GNF", "KMF", "VUV", "XPF":
		return 0
	case "KWD", "BHD", "OMR", "JOD", "TND", "IQD", "LYD":
		return 3
	}
	return 2
}

// formatMinor renders minor units as a decimal string in the currency's exponent.
func formatMinor(minor int64, cur string) string {
	exp := currencyExponent(cur)
	if exp == 0 {
		return strconv.FormatInt(minor, 10)
	}
	neg := minor < 0
	if neg {
		minor = -minor
	}
	div := int64(math.Pow10(exp))
	s := fmt.Sprintf("%d.%0*d", minor/div, exp, minor%div)
	if neg {
		s = "-" + s
	}
	return s
}

// majorFloat converts minor units to a float for spreadsheet cells.
func majorFloat(minor int64, cur string) float64 {
	return float64(minor) / math.Pow10(currencyExponent(cur))
}

// csvSafe neutralises spreadsheet formula injection in text cells.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func currencyOf(cols []Column, row []any) string {
	if i := colIndex(cols, "currency"); i >= 0 {
		if s, ok := row[i].(string); ok {
			return s
		}
	}
	return ""
}

// cellString formats a value for CSV.
func cellString(c Column, v any, cur string) string {
	if v == nil {
		return ""
	}
	switch c.Type {
	case tMoney:
		if n, ok := toInt(v); ok {
			return formatMinor(n, cur)
		}
	case tInt:
		if n, ok := toInt(v); ok {
			return strconv.FormatInt(n, 10)
		}
	case tNumber, tPercent:
		if f, ok := toFloat(v); ok {
			return strconv.FormatFloat(f, 'f', 2, 64)
		}
	case tBool:
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b)
		}
	}
	return csvSafe(fmt.Sprint(v))
}

func toInt(v any) (int64, bool) {
	switch t := v.(type) {
	case int64:
		return t, true
	case int:
		return int64(t), true
	case float64:
		return int64(t), true
	case json.Number:
		n, err := t.Int64()
		if err != nil {
			f, e2 := t.Float64()
			return int64(f), e2 == nil
		}
		return n, true
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int64:
		return float64(t), true
	case int:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

// rowSink receives header and rows.
type rowSink interface {
	Header(cols []Column) error
	Row(cols []Column, row []any) error
	Close() error
}

// ---------------------------------------------------------------------------------------------
// CSV
// ---------------------------------------------------------------------------------------------

type csvSink struct {
	w *csv.Writer
}

func newCSVSink(w io.Writer) *csvSink {
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM so spreadsheets read accents correctly
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	return &csvSink{w: cw}
}

func (s *csvSink) Header(cols []Column) error {
	h := make([]string, len(cols))
	for i, c := range cols {
		h[i] = csvSafe(c.Label)
	}
	return s.w.Write(h)
}

func (s *csvSink) Row(cols []Column, row []any) error {
	cur := currencyOf(cols, row)
	rec := make([]string, len(cols))
	for i, c := range cols {
		rec[i] = cellString(c, row[i], cur)
	}
	return s.w.Write(rec)
}

func (s *csvSink) Close() error { s.w.Flush(); return s.w.Error() }

// ---------------------------------------------------------------------------------------------
// XLSX (minimal writer: one sheet, inline strings, number, date and money styles)
// ---------------------------------------------------------------------------------------------

type xlsxSink struct {
	zw    *zip.Writer
	sheet io.Writer
	buf   *bufio.Writer
	rows  int
	ncols int
	title string
	cols  []Column
}

const (
	stDefault  = 0
	stHeader   = 1
	stMoney    = 2
	stDate     = 3
	stDateTime = 4
	stInt      = 5
	stNumber   = 6
)

func newXLSXSink(w io.Writer, title string) (*xlsxSink, error) {
	zw := zip.NewWriter(w)
	s := &xlsxSink{zw: zw, title: sheetName(title)}
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + xmlEsc(s.title) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
			`<numFmts count="3"><numFmt numFmtId="164" formatCode="yyyy\-mm\-dd"/><numFmt numFmtId="165" formatCode="yyyy\-mm\-dd\ hh:mm"/><numFmt numFmtId="166" formatCode="#,##0.00"/></numFmts>` +
			`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Calibri"/></font></fonts>` +
			`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF0B2E66"/><bgColor indexed="64"/></patternFill></fill></fills>` +
			`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
			`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
			`<cellXfs count="7"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
			`<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFont="1" applyFill="1"/>` +
			`<xf numFmtId="166" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
			`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
			`<xf numFmtId="165" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
			`<xf numFmtId="3" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
			`<xf numFmtId="166" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs>` +
			`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`,
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml"} {
		f, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write([]byte(files[name])); err != nil {
			return nil, err
		}
	}
	sh, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	s.sheet = sh
	s.buf = bufio.NewWriterSize(sh, 64<<10)
	return s, nil
}

func sheetName(t string) string {
	r := strings.NewReplacer("[", "", "]", "", ":", "", "*", "", "?", "", "/", "", `\`, "")
	t = strings.TrimSpace(r.Replace(t))
	if t == "" {
		t = "Report"
	}
	if utf8.RuneCountInString(t) > 31 {
		t = string([]rune(t)[:31])
	}
	return t
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(cleanXML(s)))
	return b.String()
}

// cleanXML drops characters that are illegal in XML 1.0.
func cleanXML(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || r >= 0x10000 {
			return r
		}
		return -1
	}, s)
}

func colRef(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func excelSerial(t time.Time) float64 {
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	return t.Sub(epoch).Hours() / 24
}

func (s *xlsxSink) Header(cols []Column) error {
	s.cols, s.ncols = cols, len(cols)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
	for i, c := range cols {
		w := utf8.RuneCountInString(c.Label) + 4
		if w < 12 {
			w = 12
		}
		if w > 40 {
			w = 40
		}
		fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, w)
	}
	b.WriteString(`</cols><sheetData><row r="1">`)
	for i, c := range cols {
		fmt.Fprintf(&b, `<c r="%s1" t="inlineStr" s="%d"><is><t xml:space="preserve">%s</t></is></c>`, colRef(i), stHeader, xmlEsc(c.Label))
	}
	b.WriteString(`</row>`)
	s.rows = 1
	_, err := s.buf.WriteString(b.String())
	return err
}

func (s *xlsxSink) Row(cols []Column, row []any) error {
	s.rows++
	cur := currencyOf(cols, row)
	var b strings.Builder
	fmt.Fprintf(&b, `<row r="%d">`, s.rows)
	for i, c := range cols {
		ref := colRef(i) + strconv.Itoa(s.rows)
		v := row[i]
		if v == nil {
			continue
		}
		switch c.Type {
		case tMoney:
			if n, ok := toInt(v); ok {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, stMoney, strconv.FormatFloat(majorFloat(n, cur), 'f', currencyExponent(cur), 64))
				continue
			}
		case tInt:
			if n, ok := toInt(v); ok {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, stInt, n)
				continue
			}
		case tNumber, tPercent:
			if f, ok := toFloat(v); ok {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, stNumber, strconv.FormatFloat(f, 'f', 2, 64))
				continue
			}
		case tDate:
			if t, err := time.Parse("2006-01-02", fmt.Sprint(v)); err == nil {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, stDate, int64(excelSerial(t)))
				continue
			}
		case tDateTime:
			if t, err := time.Parse(time.RFC3339, fmt.Sprint(v)); err == nil {
				fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%s</v></c>`, ref, stDateTime, strconv.FormatFloat(excelSerial(t), 'f', 6, 64))
				continue
			}
		case tBool:
			if bv, ok := v.(bool); ok {
				x := 0
				if bv {
					x = 1
				}
				fmt.Fprintf(&b, `<c r="%s" t="b"><v>%d</v></c>`, ref, x)
				continue
			}
		}
		// inline strings are never evaluated as formulas, so no prefixing is needed here
		fmt.Fprintf(&b, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, xmlEsc(fmt.Sprint(v)))
	}
	b.WriteString(`</row>`)
	_, err := s.buf.WriteString(b.String())
	return err
}

func (s *xlsxSink) Close() error {
	if s.ncols > 0 {
		fmt.Fprintf(s.buf, `</sheetData><autoFilter ref="A1:%s%d"/></worksheet>`, colRef(s.ncols-1), s.rows)
	} else {
		_, _ = s.buf.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData></sheetData></worksheet>`)
	}
	if err := s.buf.Flush(); err != nil {
		return err
	}
	return s.zw.Close()
}

// ---------------------------------------------------------------------------------------------
// Stored run file: gzip of newline delimited JSON arrays (typed values), so the same run can be
// downloaded as CSV or XLSX later without re-querying the (possibly changed) data.
// ---------------------------------------------------------------------------------------------

type storeWriter struct {
	gz   *gzip.Writer
	buf  *bytes.Buffer
	sum  hash.Hash
	rows int
}

func newStoreWriter() *storeWriter {
	buf := &bytes.Buffer{}
	gz := gzip.NewWriter(buf)
	return &storeWriter{gz: gz, buf: buf, sum: sha256.New()}
}

func (w *storeWriter) Add(row []any) error {
	w.rows++
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	w.sum.Write(b)
	_, err = w.gz.Write(append(b, '\n'))
	return err
}

func (w *storeWriter) Finish() ([]byte, string, error) {
	if err := w.gz.Close(); err != nil {
		return nil, "", err
	}
	return w.buf.Bytes(), hex.EncodeToString(w.sum.Sum(nil)), nil
}

// replayStored streams a stored file into a sink.
func replayStored(content []byte, cols []Column, sink rowSink) error {
	zr, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := sink.Header(cols); err != nil {
		return err
	}
	br := bufio.NewReaderSize(zr, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			dec := json.NewDecoder(bytes.NewReader(line))
			dec.UseNumber()
			var row []any
			if e := dec.Decode(&row); e != nil {
				return e
			}
			if len(row) != len(cols) {
				return fmt.Errorf("stored row has %d values, expected %d", len(row), len(cols))
			}
			if e := sink.Row(cols, row); e != nil {
				return e
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	return sink.Close()
}
