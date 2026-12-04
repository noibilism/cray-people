package talent

import (
	"bytes"
	"fmt"
	"strings"
)

// PDFLine is one centred line of text on a single page document.
type PDFLine struct {
	Text string
	Size int  // font size in points
	Bold bool // Helvetica-Bold
	Y    int  // baseline from the bottom, points (page is 842x595 landscape A4)
}

// SimplePDF renders a one page landscape A4 PDF with a double border and the
// given centred lines. It exists so certificates need no third party library;
// text is restricted to printable Latin-1 and escaped.
func SimplePDF(title string, lines []PDFLine) []byte {
	const w, h = 842, 595
	var content bytes.Buffer
	content.WriteString("0.04 0.18 0.40 RG 3 w 24 24 794 547 re S\n0.96 0.80 0.35 RG 1 w 32 32 778 531 re S\n")
	for _, l := range lines {
		txt := pdfEscape(l.Text)
		font := "F1"
		if l.Bold {
			font = "F2"
		}
		// Approximate Helvetica average glyph width as 0.5em to centre the line.
		width := float64(len([]rune(l.Text))) * float64(l.Size) * 0.5
		x := (float64(w) - width) / 2
		if x < 40 {
			x = 40
		}
		fmt.Fprintf(&content, "BT /%s %d Tf 0.04 0.18 0.40 rg %.1f %d Td (%s) Tj ET\n", font, l.Size, x, l.Y, txt)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 4 0 R /F2 5 0 R >> >> /Contents 6 0 R >>", w, h),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
		fmt.Sprintf("<< /Title (%s) /Producer (Happy People) >>", pdfEscape(title)),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 7 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return out.Bytes()
}

func pdfEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\\' || r == '(' || r == ')':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 32 || r > 126:
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
