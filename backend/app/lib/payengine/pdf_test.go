package payengine

import (
	"bytes"
	"strings"
	"testing"
)

func pdfSlip(t *testing.T) *Payslip {
	e := testEngine(t)
	return slipFor(t, e, "E001", "NG", "NGN", 50000000, func(in *PayInput) {
		in.Employee.Name = "Ada Obi-Çelik"
		in.Allowances = []Allowance{tx("H", 20000000, "NGN", true, true)}
		in.Loans = []Loan{{ID: "L1", Label: "Advance", Schedule: []Installment{{Period: "2026-01", Amount: M(1000000, "NGN")}}}}
		in.JoinDate = d(2026, 1, 10)
	})
}

func TestRenderPayslipPDF(t *testing.T) {
	s := pdfSlip(t)
	out, err := RenderPayslipPDF(s, Branding{CompanyName: "Cray Finance Group", Address: "Lagos, Nigeria"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) || !bytes.Contains(out[len(out)-32:], []byte("%%EOF")) {
		t.Fatal("not a PDF")
	}
	text := string(out)
	if strings.Contains(text, "0123456789") {
		t.Fatal("full account number leaked into the PDF")
	}
	if !strings.Contains(text, "******6789") {
		t.Fatal("masked account number missing")
	}
	for _, want := range []string{"PAYSLIP", "NET PAY", "MOCK RULES", "Cray Finance Group", "Basic salary", "PAYE"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	// brand colours present as fill operators (navy 0B2E66 -> 0.043 0.180 0.400, yellow F6CD58)
	if !strings.Contains(text, "0.043 0.180 0.400 rg") || !strings.Contains(text, "0.965 0.804 0.345 rg") {
		t.Error("brand colours not used")
	}
	// deterministic
	again, _ := RenderPayslipPDF(s, Branding{CompanyName: "Cray Finance Group", Address: "Lagos, Nigeria"})
	if !bytes.Equal(out, again) {
		t.Fatal("PDF output is not deterministic")
	}
	// compressed variant is valid and smaller
	comp, err := RenderPayslipPDF(s, Branding{Compress: true})
	if err != nil || !bytes.HasPrefix(comp, []byte("%PDF-")) || len(comp) >= len(out) {
		t.Fatalf("compressed: %v %d vs %d", err, len(comp), len(out))
	}
	if _, err := RenderPayslipPDF(nil, Branding{}); err == nil {
		t.Fatal("nil payslip")
	}
}

func TestRenderPayslipPDFManyLinesPagesAndNonMock(t *testing.T) {
	s := pdfSlip(t)
	s.Mock = false
	for i := 0; i < 80; i++ {
		s.Lines = append(s.Lines, Line{Code: "X", Label: "Extra earning with a long label", Kind: KindEarning, Amount: M(100, "NGN")})
	}
	for i := 0; i < 80; i++ {
		s.Lines = append(s.Lines, Line{Code: "E", Label: "Employer line", Kind: KindEmployer, Amount: M(100, "NGN")})
	}
	for i := 0; i < 40; i++ {
		s.Warnings = append(s.Warnings, "a warning")
	}
	out, err := RenderPayslipPDF(s, Branding{Footer: "Custom footer"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("MOCK RULES")) {
		t.Fatal("non-mock slip must not carry the MOCK banner")
	}
	if n := bytes.Count(out, []byte("/Type /Page\n")); n < 2 {
		t.Fatalf("expected multiple pages, got %d", n)
	}
	// no employer lines
	s2 := pdfSlip(t)
	var kept []Line
	for _, l := range s2.Lines {
		if l.Kind != KindEmployer {
			kept = append(kept, l)
		}
	}
	s2.Lines = kept
	if _, err := RenderPayslipPDF(s2, Branding{}); err != nil {
		t.Fatal(err)
	}
}

func TestMaskAccount(t *testing.T) {
	for in, want := range map[string]string{"": "", "12": "**", "1234": "****", "12345": "*2345", " 0123456789 ": "******6789"} {
		if got := MaskAccount(in); got != want {
			t.Errorf("MaskAccount(%q)=%q want %q", in, got, want)
		}
	}
}

func BenchmarkRenderPayslipPDF(b *testing.B) {
	e := testEngine(b)
	s := mustCalc(b, e, month("NG", "NGN", 2026, 1, 50000000, tx("H", 20000000, "NGN", true, true)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := RenderPayslipPDF(s, Branding{}); err != nil {
			b.Fatal(err)
		}
	}
}
