// Package importer turns uploaded bank statements and invoices into
// normalised records. It reads camt.053 (ISO 20022), the JSON of the Fio
// banka API, Wise balance statement CSV, the Czech ABO/GPC fixed-width
// format, SWIFT MT940, OFX 1.x and 2.x, generic CSV with a column mapping,
// and ISDOC invoices (XML, .isdocx and ISDOC embedded in a PDF).
//
// The package is pure: every parser takes the bytes of one file and returns
// structs. It reads no files, calls no services and keeps no state, so the
// service decides what to store and the tests feed it fixtures.
//
// A parsed Statement keeps the balances the file states. Validate checks
// that the opening balance plus the movements equals the closing balance;
// the service rejects an import that does not balance. Fingerprint gives
// the format-independent identity of a movement, so that the same month
// uploaded once as MT940 and once as camt.053 is recognised as a duplicate.
package importer

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Statement is what a parser read from one file.
type Statement struct {
	Format string `json:"format"` // fin.FormatCAMT053 ... (pkg/fin constants)
	Parser string `json:"parser"` // "camt053/1": name/version, bumped when the output changes
	// The account the statement is for, as the file names it (any that are present).
	IBAN        string `json:"iban"`
	Number      string `json:"number"`
	BankCode    string `json:"bank_code"`
	Currency    string `json:"currency"`
	AccountName string `json:"account_name"`
	// From and To are YYYY-MM-DD; when the file has no period, the first
	// and last row dates.
	From        string  `json:"from"`
	To          string  `json:"to"`
	HasBalances bool    `json:"has_balances"`
	Opening     fin.Dec `json:"opening"`
	Closing     fin.Dec `json:"closing"`
	Rows        []Row   `json:"rows"`
	// Raw keeps statement-level facts from the file and notes about what
	// the parser derived, such as Raw["opening"] = "derived" when the
	// opening balance was computed from the closing one (OFX).
	Raw map[string]string `json:"raw,omitempty"`
}

// Row is one movement on the account.
type Row struct {
	// BankID is the bank's unique id of the movement: camt AcctSvcrRef or
	// NtryRef, Fio "ID pohybu", Wise "TransferWise ID", the MT940 :61: bank
	// reference, OFX FITID, the GPC document number.
	BankID string `json:"bank_id"`
	// Reference is the payment reference or end-to-end id when the file
	// gives one that identifies the payment.
	Reference string  `json:"reference"`
	Date      string  `json:"date"`       // booking date, YYYY-MM-DD
	ValueDate string  `json:"value_date"` // YYYY-MM-DD or ""
	Amount    fin.Dec `json:"amount"`     // signed, in the account currency
	Currency  string  `json:"currency"`
	// OrigAmount and OrigCurrency are the instructed amount when the bank
	// converted it; signed like Amount.
	OrigAmount   fin.Dec `json:"orig_amount"`
	OrigCurrency string  `json:"orig_currency"`
	FXRate       fin.Dec `json:"fx_rate"` // the bank's rate when the file gives one
	// Fee is the fee charged with the movement when the format gives it
	// separately (Wise); negative. Amount already includes it.
	Fee                 fin.Dec           `json:"fee"`
	VS                  string            `json:"vs"`
	KS                  string            `json:"ks"`
	SS                  string            `json:"ss"`
	Counterparty        string            `json:"counterparty"`         // name
	CounterpartyAccount string            `json:"counterparty_account"` // IBAN or "number/bankcode"
	Description         string            `json:"description"`
	Raw                 map[string]string `json:"raw"` // the original fields, for the record
}

// FormatISDOC is an ISDOC invoice: XML, an .isdocx zip, or a PDF that
// carries the XML as an embedded file.
const FormatISDOC = fin.FormatISDOC

// Parser versions. Bump one when the output of its parser changes, so the
// stored imports say which rules produced their rows.
const (
	parserCAMT  = "camt053/1"
	parserFio   = "fio/1"
	parserWise  = "wise/1"
	parserGPC   = "gpc/1"
	parserMT940 = "mt940/1"
	parserOFX   = "ofx/1"
	parserCSV   = "csv/1"
)

// Parse parses a statement of a known format. mapping is used only for
// fin.FormatCSV; nil there means a mapping proposed by Sniff.
func Parse(format string, data []byte, mapping *CSVMapping) (Statement, error) {
	var (
		s   Statement
		err error
	)
	switch format {
	case fin.FormatCAMT053:
		s, err = parseCAMT(data)
	case fin.FormatFio:
		s, err = parseFio(data)
	case fin.FormatWise:
		s, err = parseWise(data)
	case fin.FormatGPC:
		s, err = parseGPC(data)
	case fin.FormatMT940:
		s, err = parseMT940(data)
	case fin.FormatOFX:
		s, err = parseOFX(data)
	case fin.FormatCSV:
		if mapping == nil {
			m, _, _, serr := Sniff(data)
			if serr != nil {
				return Statement{}, serr
			}
			mapping = &m
		}
		s, err = parseCSV(data, *mapping)
	case fin.FormatISDOC:
		return Statement{}, errors.New("an ISDOC file is an invoice, not a bank statement: read it with ParseISDOC")
	case fin.FormatPDF:
		return Statement{}, errors.New("a PDF statement has no machine-readable rows: extract the rows from it over MCP and post them as JSON")
	case "":
		return Statement{}, errors.New("the file format is not recognised: export the statement as camt.053, MT940, GPC, OFX, Fio JSON, Wise CSV or CSV")
	default:
		return Statement{}, fmt.Errorf("unknown statement format %q", format)
	}
	if err != nil {
		return Statement{}, fmt.Errorf("%s: %w", format, err)
	}
	s.Format = format
	s.fillPeriod()
	return s, nil
}

// fillPeriod sets From and To from the rows when the file gave no period.
func (s *Statement) fillPeriod() {
	if s.From != "" && s.To != "" {
		return
	}
	var first, last string
	for _, r := range s.Rows {
		if r.Date == "" {
			continue
		}
		if first == "" || r.Date < first {
			first = r.Date
		}
		if last == "" || r.Date > last {
			last = r.Date
		}
	}
	if s.From == "" {
		s.From = first
	}
	if s.To == "" {
		s.To = last
	}
}

// Movements is the sum of the row amounts.
func (s Statement) Movements() fin.Dec {
	var sum fin.Dec
	for _, r := range s.Rows {
		sum += r.Amount
	}
	return sum
}

// Validate checks Opening + sum(Rows) == Closing when the statement has
// balances, and returns an error naming both numbers and the difference.
func (s Statement) Validate() error {
	if !s.HasBalances {
		return nil
	}
	mov := s.Movements()
	got := s.Opening + mov
	if got == s.Closing {
		return nil
	}
	return fmt.Errorf("the statement does not balance: opening %s plus movements %s gives %s, but the file states a closing balance of %s (difference %s); the file is probably incomplete or a row was misread, so export the statement again",
		s.Opening, mov, got, s.Closing, s.Closing-got)
}

// Fingerprint is the format-independent identity of a movement, used by
// dedupe when the bank id and the reference differ between formats: the
// account key, the booking date, the amount, the currency and the
// counterparty name folded to letters and digits (first 24 of them).
func Fingerprint(accountKey string, r Row) string {
	return strings.Join([]string{accountKey, r.Date, r.Amount.String(), strings.ToUpper(r.Currency), normName(r.Counterparty)}, "|")
}

func normName(s string) string {
	var b strings.Builder
	n := 0
	for _, c := range fin.Fold(s) {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			continue
		}
		b.WriteRune(c)
		n++
		if n == 24 {
			break
		}
	}
	return b.String()
}

// Detect guesses the format from the file name and the first bytes. It
// returns one of the fin.Format* constants, FormatISDOC for an ISDOC
// invoice, fin.FormatPDF for any other PDF, fin.FormatCSV for a file that
// looks like CSV, and "" when it cannot tell.
func Detect(name string, data []byte) string {
	data = trimBOM(data)
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	trimmed := bytes.TrimLeft(head, " \t\r\n")
	lname := strings.ToLower(name)
	switch {
	case bytes.HasPrefix(trimmed, []byte("%PDF")):
		return fin.FormatPDF
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		if _, err := isdocFromZip(data); err == nil {
			return FormatISDOC
		}
		return ""
	case bytes.Contains(head, []byte("OFXHEADER")) || bytes.Contains(head, []byte("<OFX>")):
		return fin.FormatOFX
	case bytes.HasPrefix(trimmed, []byte("<")):
		switch {
		case bytes.Contains(head, []byte("BkToCstmrStmt")):
			return fin.FormatCAMT053
		case bytes.Contains(head, []byte("isdoc.cz/namespace")) || bytes.Contains(head, []byte("<Invoice")) && strings.HasSuffix(lname, ".isdoc"):
			return FormatISDOC
		}
		return ""
	case mt940Like(head):
		return fin.FormatMT940
	case bytes.HasPrefix(trimmed, []byte("{")) || bytes.HasPrefix(trimmed, []byte("[")):
		if bytes.Contains(head, []byte("accountStatement")) {
			return fin.FormatFio
		}
		return ""
	case bytes.HasPrefix(trimmed, []byte("074")):
		return fin.FormatGPC
	}
	first := firstLine(trimmed)
	if bytes.Contains(first, []byte("TransferWise ID")) ||
		bytes.Contains(first, []byte("Running Balance")) && bytes.Contains(first, []byte("Payment Reference")) {
		return fin.FormatWise
	}
	if csvLike(trimmed) {
		return fin.FormatCSV
	}
	switch {
	case strings.HasSuffix(lname, ".gpc"), strings.HasSuffix(lname, ".abo"):
		return fin.FormatGPC
	case strings.HasSuffix(lname, ".sta"), strings.HasSuffix(lname, ".mt940"):
		return fin.FormatMT940
	case strings.HasSuffix(lname, ".ofx"), strings.HasSuffix(lname, ".qfx"):
		return fin.FormatOFX
	}
	return ""
}

func mt940Like(head []byte) bool {
	i := bytes.Index(head, []byte(":20:"))
	return i >= 0 && (bytes.Contains(head[i:], []byte(":61:")) || bytes.Contains(head[i:], []byte(":60F:")))
}

func firstLine(b []byte) []byte {
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		return b[:i]
	}
	return b
}

// csvLike reports whether the first lines split into the same number (two
// or more) of fields on one of the usual delimiters.
func csvLike(b []byte) bool {
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if len(lines) > 6 {
		lines = lines[:6]
	}
	var nonEmpty []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			nonEmpty = append(nonEmpty, l)
		}
	}
	if len(nonEmpty) < 2 {
		return false
	}
	// The last line of the head may be cut; look at the complete ones.
	if len(nonEmpty) > 2 {
		nonEmpty = nonEmpty[:len(nonEmpty)-1]
	}
	for _, d := range []string{";", ",", "\t", "|"} {
		n := strings.Count(nonEmpty[0], d)
		if n == 0 {
			continue
		}
		ok := true
		for _, l := range nonEmpty[1:] {
			if c := strings.Count(l, d); c < n/2 || c == 0 {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func trimBOM(b []byte) []byte { return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) }

// symRe finds Czech payment symbols in free text: "/VS123/SS/KS0308",
// "VS: 123", "/VS/123", "KS 0308".
var symRe = regexp.MustCompile(`(?i)(?:^|[^a-z])(VS|KS|SS)[\s:/=.]*([0-9]{1,10})(?:[^0-9]|$)`)

// symbols extracts VS, KS and SS from texts; the first text that has a
// symbol wins for that symbol.
func symbols(texts ...string) (vs, ks, ss string) {
	for _, t := range texts {
		// The pattern consumes one character after the digits, so feed the
		// text in pieces split on that character to catch adjacent symbols.
		for i := 0; i < len(t); {
			m := symRe.FindStringSubmatchIndex(t[i:])
			if m == nil {
				break
			}
			name := strings.ToUpper(t[i+m[2] : i+m[3]])
			val := t[i+m[4] : i+m[5]]
			switch name {
			case "VS":
				if vs == "" {
					vs = normSymbol(val)
				}
			case "KS":
				if ks == "" {
					ks = normKS(val)
				}
			case "SS":
				if ss == "" {
					ss = normSymbol(val)
				}
			}
			i += m[5]
		}
	}
	return vs, ks, ss
}

// normSymbol drops the leading zeros of a VS or SS; all zeros mean none.
func normSymbol(s string) string {
	s = strings.TrimLeft(strings.TrimSpace(s), "0")
	return s
}

// normKS keeps a constant symbol at four digits ("0308"); all zeros mean none.
func normKS(s string) string {
	s = strings.TrimSpace(s)
	t := strings.TrimLeft(s, "0")
	if t == "" {
		return ""
	}
	if len(t) < 4 {
		return strings.Repeat("0", 4-len(t)) + t
	}
	return t
}

// isoDate validates a YYYY-MM-DD date (the first 10 characters of s).
func isoDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return "", false
	}
	if _, err := time.Parse("2006-01-02", s[:10]); err != nil {
		return "", false
	}
	return s[:10], true
}

// compact drops empty values from a raw map.
func compact(m map[string]string) map[string]string {
	for k, v := range m {
		if strings.TrimSpace(v) == "" {
			delete(m, k)
		}
	}
	return m
}

// joinText joins the non-empty, trimmed parts with a space.
func joinText(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.Join(strings.Fields(p), " "); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}
