package importer

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseISDOCForeignCurrency(t *testing.T) {
	inv, err := ParseISDOC(fixture(t, "isdoc_northwind_2026-0141.isdoc"))
	if err != nil {
		t.Fatal(err)
	}
	if inv.Number != "2026-0141" || inv.VS != "20260141" || inv.IssueDate != "2026-10-31" || inv.TaxDate != "2026-10-31" ||
		inv.DueDate != "2026-11-14" || inv.Currency != "EUR" || inv.Total != dec("12100") || inv.VATTotal != 0 {
		t.Errorf("invoice = %+v", inv)
	}
	wantSup := Party{Name: "Northwind s.r.o.", RegID: "12345678", VATID: "CZ12345678", Country: "CZ", IBAN: "CZ7155000000001234567890", Number: "1234567890/5500"}
	if inv.Supplier != wantSup {
		t.Errorf("supplier = %+v, want %+v", inv.Supplier, wantSup)
	}
	if inv.Customer.Name != "Example GmbH" || inv.Customer.VATID != "DE999999999" || inv.Customer.Country != "DE" {
		t.Errorf("customer = %+v", inv.Customer)
	}
	if len(inv.Lines) != 2 || inv.Lines[0].Amount != dec("9980.65") || inv.Lines[1].Amount != dec("2119.35") ||
		inv.Lines[0].Description != "Development, October 2026 (reverse charge)" || inv.Lines[0].VAT != 0 {
		t.Errorf("lines = %+v", inv.Lines)
	}
	if inv.Raw["rate"] != "24.80" || inv.Raw["version"] != "6.0.2" || inv.Raw["local_currency"] != "CZK" {
		t.Errorf("raw = %v", inv.Raw)
	}
}

func checkCZInvoice(t *testing.T, inv Invoice) {
	t.Helper()
	if inv.Number != "FV-2026-0310" || inv.VS != "20260310" || inv.Currency != "CZK" || inv.Total != dec("13220") ||
		inv.VATTotal != dec("2220") || inv.TaxDate != "2026-11-01" || inv.DueDate != "2026-11-17" {
		t.Errorf("invoice = %+v", inv)
	}
	if inv.Supplier.Name != "Kancelář Vinohrady s.r.o." || inv.Supplier.Number != "1100223344/0100" || inv.Supplier.IBAN != "" {
		t.Errorf("supplier = %+v", inv.Supplier)
	}
	want := []InvoiceLine{
		{Description: "Nájem kanceláře, listopad 2026", Amount: dec("10000"), VATRate: dec("21"), VAT: dec("2100")},
		{Description: "Úklid", Amount: dec("1000"), VATRate: dec("12"), VAT: dec("120")},
	}
	if len(inv.Lines) != 2 || inv.Lines[0] != want[0] || inv.Lines[1] != want[1] {
		t.Errorf("lines = %+v", inv.Lines)
	}
	if inv.Raw["ks"] != "0308" {
		t.Errorf("raw = %v", inv.Raw)
	}
}

func TestParseISDOCContainers(t *testing.T) {
	for _, f := range []string{"isdoc_cz_vat.isdoc", "isdoc_cz_vat.isdocx", "isdoc_embedded.pdf", "isdoc_objstm.pdf"} {
		t.Run(f, func(t *testing.T) {
			inv, err := ParseISDOC(fixture(t, f))
			if err != nil {
				t.Fatal(err)
			}
			checkCZInvoice(t, inv)
		})
	}
}

func TestParseISDOCErrors(t *testing.T) {
	if _, err := ParseISDOC(fixture(t, "no_isdoc.pdf")); !errors.Is(err, ErrNoISDOC) {
		t.Errorf("a PDF without ISDOC: %v", err)
	}
	cases := []struct{ data, want string }{
		{"<Invoice xmlns=\"http://isdoc.cz/namespace/2013\">\n<ID>1</ID>\n<Bad></Invoice>", "line 3"},
		{"<Document/>", "<Document>"},
		{"<Invoice><IssueDate>2026-11-01</IssueDate></Invoice>", "no number"},
		{"<Invoice><ID>1</ID><LegalMonetaryTotal><TaxInclusiveAmount>12,5</TaxInclusiveAmount></LegalMonetaryTotal></Invoice>", "total"},
		{"<Invoice><ID>1</ID><InvoiceLines><InvoiceLine><LineExtensionAmount>x</LineExtensionAmount></InvoiceLine></InvoiceLines></Invoice>", "line 1"},
		{"PK\x03\x04broken", "archive"},
	}
	for _, c := range cases {
		_, err := ParseISDOC([]byte(c.data))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseISDOC(%q) = %v, want an error mentioning %q", c.data, err, c.want)
		}
	}
}

// A PDF whose embedded file is found only by its content: no file
// specification names it.
func TestISDOCInUnnamedEmbeddedFile(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	if _, err := w.Write(fixture(t, "isdoc_cz_vat.isdoc")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	pdf := fmt.Sprintf("%%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n2 0 obj\n<< /Type /EmbeddedFile /Filter [/FlateDecode] /Length %d >>\nstream\r\n%s\r\nendstream\nendobj\n%%%%EOF\n", z.Len(), z.String())
	inv, err := ParseISDOC([]byte(pdf))
	if err != nil {
		t.Fatal(err)
	}
	checkCZInvoice(t, inv)
}

func TestPDFLiteral(t *testing.T) {
	for in, want := range map[string]string{
		`(a\(b\)c)`:            "a(b)c",
		`(nested (x) ok)`:      "nested (x) ok",
		`(oct\101\102)`:        "octAB",
		"(\xfe\xff\x00a\x00b)": "ab",
	} {
		if got := pdfLiteral(in); got != want {
			t.Errorf("pdfLiteral(%q) = %q, want %q", in, got, want)
		}
	}
}
