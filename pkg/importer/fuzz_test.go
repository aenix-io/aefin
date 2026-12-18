package importer

import (
	"testing"

	"github.com/aenix-io/aefin/pkg/fin"
)

var fuzzFormats = []string{fin.FormatCAMT053, fin.FormatFio, fin.FormatWise, fin.FormatGPC, fin.FormatMT940, fin.FormatOFX, fin.FormatCSV}

// FuzzParse feeds every text format arbitrary bytes: the parsers may
// reject them but must never panic, and a parsed statement must validate
// or explain why not.
func FuzzParse(f *testing.F) {
	seeds := map[string]string{
		fin.FormatCAMT053: "camt053_v02_batch.xml",
		fin.FormatFio:     "fio_northwind_czk_2026-11.json",
		fin.FormatWise:    "wise_fees_separate.csv",
		fin.FormatGPC:     "gpc_northwind_czk_2026-11.gpc",
		fin.FormatMT940:   "mt940_northwind_eur_2026-11.sta",
		fin.FormatOFX:     "ofx2_creditcard.ofx",
		fin.FormatCSV:     "csv_en_paid_in_out.csv",
	}
	for i, format := range fuzzFormats {
		f.Add(uint8(i), fixture(f, seeds[format]))
	}
	f.Add(uint8(4), []byte(":20:A\n:61:2611021102RD1,NTRF//\n:86:?20?32\n"))
	f.Add(uint8(5), []byte("<OFX></STMTRS><STMTRS></X><BANKTRANLIST><STMTTRN>"))
	f.Fuzz(func(t *testing.T, which uint8, data []byte) {
		format := fuzzFormats[int(which)%len(fuzzFormats)]
		_ = Detect("file", data)
		s, err := Parse(format, data, nil)
		if err == nil {
			_ = s.Validate()
			for _, r := range s.Rows {
				Fingerprint("acct", r)
			}
		}
		_, _, _, _ = Sniff(data)
	})
}

// FuzzParseISDOC: invoices, archives and PDFs must never panic either.
func FuzzParseISDOC(f *testing.F) {
	for _, name := range []string{"isdoc_cz_vat.isdoc", "isdoc_cz_vat.isdocx", "isdoc_embedded.pdf", "isdoc_objstm.pdf"} {
		f.Add(fixture(f, name))
	}
	f.Add([]byte("%PDF-1.7\n1 0 obj\n<< /Type /ObjStm /N 9 /First 999 >>\nstream\nendstream\nendobj\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseISDOC(data)
	})
}
