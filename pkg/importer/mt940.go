package importer

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aenix-io/aefin/pkg/fin"
)

// SWIFT MT940: tagged fields (":20:", ":25:", ":28C:", ":60F:", ":61:",
// ":86:", ":62F:"), optionally wrapped in {1:...}{4: ... -} blocks; a file
// may hold several statements one after another.

var mtTagRe = regexp.MustCompile(`^:([0-9]{2}[A-Z]?):(.*)$`)

type mtField struct {
	tag, value string
	line       int
	more       []string // continuation lines, joined into value at the end
}

func parseMT940(data []byte) (Statement, error) {
	data = trimBOM(data)
	enc := ""
	if !utf8.Valid(data) {
		enc = "windows-1250"
	}
	text, err := decodeText(data, enc)
	if err != nil {
		return Statement{}, err
	}
	fields, err := mtFields(text)
	if err != nil {
		return Statement{}, err
	}
	s := Statement{Parser: parserMT940, Raw: map[string]string{}}
	var (
		blocks        int
		haveOpening   bool
		haveClosing   bool
		openingDate   string
		closingDate   string
		lastRow       *Row
		blockCurrency string
	)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		switch f.tag {
		case "20":
			blocks++
			lastRow = nil
			if blocks == 1 {
				s.Raw["reference"] = strings.TrimSpace(f.value)
			}
		case "25":
			iban, number, bank := mtAccount(f.value)
			if blocks <= 1 {
				s.IBAN, s.Number, s.BankCode = iban, number, bank
			} else if firstNonEmpty(iban, number) != firstNonEmpty(s.IBAN, s.Number) {
				return Statement{}, fmt.Errorf("line %d: statement %d is for account %s, the first one for %s: export one account per file", f.line, blocks, firstNonEmpty(iban, number), firstNonEmpty(s.IBAN, s.Number))
			}
		case "28C", "28":
			if blocks <= 1 {
				s.Raw["statement_number"] = strings.TrimSpace(f.value)
			}
		case "60F", "60M":
			amt, date, ccy, err := mtBalance(f.value)
			if err != nil {
				return Statement{}, fmt.Errorf("line %d (:%s:): %w", f.line, f.tag, err)
			}
			blockCurrency = ccy
			if s.Currency == "" {
				s.Currency = ccy
			}
			if !haveOpening {
				s.Opening, haveOpening, openingDate = amt, true, date
			}
		case "62F", "62M":
			amt, date, _, err := mtBalance(f.value)
			if err != nil {
				return Statement{}, fmt.Errorf("line %d (:%s:): %w", f.line, f.tag, err)
			}
			s.Closing, haveClosing, closingDate = amt, true, date
		case "61":
			r, err := mt61(f.value)
			if err != nil {
				return Statement{}, fmt.Errorf("line %d (:61:): %w", f.line, err)
			}
			r.Currency = firstNonEmpty(blockCurrency, s.Currency)
			s.Rows = append(s.Rows, r)
			lastRow = &s.Rows[len(s.Rows)-1]
		case "86":
			if lastRow == nil {
				// Statement-level information after :62F: or before any :61:.
				s.Raw["86"] = joinText(s.Raw["86"], f.value)
				continue
			}
			mt86(lastRow, f.value)
			lastRow = nil
		case "64", "65", "34F", "13D", "90D", "90C", "21", "NS":
			// Available and forward balances, counts: kept out of the rows.
		}
	}
	if blocks == 0 {
		return Statement{}, errors.New("no :20: field: the file is not an MT940 statement")
	}
	if haveOpening != haveClosing {
		return Statement{}, errors.New("the file has only one of the opening (:60F:) and closing (:62F:) balances; both are needed to check it")
	}
	s.HasBalances = haveOpening && haveClosing
	if len(s.Rows) == 0 {
		s.From, s.To = openingDate, closingDate
	}
	s.Raw = compact(s.Raw)
	return s, nil
}

// mtFields splits the text into tagged fields; continuation lines are
// joined to their field with "\n".
func mtFields(text string) ([]mtField, error) {
	var out []mtField
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, "\r ")
		// Drop the SWIFT envelope: "{1:...}{2:...}{4:" before, "-}" after.
		if j := strings.Index(line, "{4:"); j >= 0 {
			line = line[j+3:]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "-" || trimmed == "-}" || strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, ":") {
			continue
		}
		if m := mtTagRe.FindStringSubmatch(line); m != nil {
			out = append(out, mtField{tag: m[1], value: m[2], line: i + 1})
			continue
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("line %d: text before the first field: %q", i+1, trimmed)
		}
		out[len(out)-1].more = append(out[len(out)-1].more, line)
	}
	for i := range out {
		if len(out[i].more) > 0 {
			out[i].value += "\n" + strings.Join(out[i].more, "\n")
			out[i].more = nil
		}
	}
	return out, nil
}

// mtAccount reads :25:, an IBAN or "bankcode/number" (also "number/bankcode").
func mtAccount(v string) (iban, number, bank string) {
	v = strings.TrimSpace(strings.Split(v, "\n")[0])
	compactV := strings.ReplaceAll(v, " ", "")
	if ibanRe.MatchString(compactV) {
		return compactV, "", ""
	}
	if left, right, ok := strings.Cut(v, "/"); ok {
		left, right = strings.TrimSpace(left), strings.TrimSpace(right)
		switch {
		case ibanRe.MatchString(right):
			return right, "", ""
		case len(right) == 4 && isDigits(right):
			return "", left, right
		default:
			return "", right, left
		}
	}
	return "", v, ""
}

var ibanRe = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{10,30}$`)

// mtBalance reads "C261031EUR12345,67".
func mtBalance(v string) (fin.Dec, string, string, error) {
	v = strings.TrimSpace(strings.Split(v, "\n")[0])
	if len(v) < 11 {
		return 0, "", "", fmt.Errorf("balance %q is too short; expected C/D, YYMMDD, currency and amount", v)
	}
	mark := v[0]
	date, err := mtDate(v[1:7])
	if err != nil {
		return 0, "", "", err
	}
	ccy := v[7:10]
	amt, err := fin.ParseLocaleDec(v[10:], ',')
	if err != nil {
		return 0, "", "", fmt.Errorf("balance amount %q is not a number", v[10:])
	}
	switch mark {
	case 'C':
	case 'D':
		amt = -amt
	default:
		return 0, "", "", fmt.Errorf("balance mark %q is neither C nor D", string(mark))
	}
	return amt, date, ccy, nil
}

func mtDate(yymmdd string) (string, error) {
	t, err := time.Parse("060102", yymmdd)
	if err != nil {
		return "", fmt.Errorf("%q is not a YYMMDD date", yymmdd)
	}
	return t.Format("2006-01-02"), nil
}

// mt61 reads a statement line: value date YYMMDD, optional entry date
// MMDD, mark (C, D, RC, RD), optional funds code, amount, transaction
// type (N/F/S and three characters), customer reference, "//" bank
// reference, and supplementary details on the next line.
func mt61(v string) (Row, error) {
	lines := strings.Split(v, "\n")
	s := strings.TrimSpace(lines[0])
	r := Row{Raw: map[string]string{"61": v}}
	if len(s) < 6 {
		return r, fmt.Errorf("%q is too short for a statement line", s)
	}
	valDate, err := mtDate(s[:6])
	if err != nil {
		return r, err
	}
	r.ValueDate, r.Date = valDate, valDate
	p := 6
	if len(s) >= p+4 && isDigits(s[p:p+4]) {
		t, err := time.Parse("0102", s[p:p+4])
		if err != nil {
			return r, fmt.Errorf("entry date %q is not MMDD", s[p:p+4])
		}
		vy, _ := time.Parse("2006-01-02", valDate)
		e := time.Date(vy.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		// An entry booked across the new year from the value date.
		if d := e.Sub(vy); d > 180*24*time.Hour {
			e = e.AddDate(-1, 0, 0)
		} else if d < -180*24*time.Hour {
			e = e.AddDate(1, 0, 0)
		}
		r.Date = e.Format("2006-01-02")
		p += 4
	}
	sign := fin.Dec(0)
	switch {
	case strings.HasPrefix(s[p:], "RC"), strings.HasPrefix(s[p:], "ED"):
		sign, p = -1, p+2
	case strings.HasPrefix(s[p:], "RD"), strings.HasPrefix(s[p:], "EC"):
		sign, p = 1, p+2
	case strings.HasPrefix(s[p:], "C"):
		sign, p = 1, p+1
	case strings.HasPrefix(s[p:], "D"):
		sign, p = -1, p+1
	default:
		return r, fmt.Errorf("debit/credit mark missing after the dates in %q", s)
	}
	if p < len(s) && (s[p] < '0' || s[p] > '9') && s[p] != ',' {
		r.Raw["funds_code"] = string(s[p])
		p++
	}
	q := p
	for q < len(s) && (s[q] >= '0' && s[q] <= '9' || s[q] == ',') {
		q++
	}
	amt, err := fin.ParseLocaleDec(s[p:q], ',')
	if err != nil {
		return r, fmt.Errorf("amount %q is not a number", s[p:q])
	}
	r.Amount = sign * amt
	p = q
	if len(s) < p+4 {
		return r, fmt.Errorf("transaction type (N/F/S and three characters) missing in %q", s)
	}
	r.Raw["type"] = s[p : p+4]
	p += 4
	rest := s[p:]
	custRef, bankRef, _ := strings.Cut(rest, "//")
	custRef = strings.TrimSpace(custRef)
	bankRef = strings.TrimSpace(bankRef)
	if custRef != "" && !strings.EqualFold(custRef, "NONREF") {
		r.Reference = custRef
	}
	r.BankID = firstNonEmpty(bankRef, r.Reference)
	if len(lines) > 1 {
		r.Raw["supplementary"] = strings.TrimSpace(strings.Join(lines[1:], " "))
	}
	return r, nil
}

var mtSubRe = regexp.MustCompile(`\?([0-9]{2})`)

var sepaKeyRe = regexp.MustCompile(`(EREF|KREF|MREF|CRED|DEBT|SVWZ|ABWA|ABWE|IBAN|BIC|COAM|OAMT)\+`)

// mt86 reads the information to the account owner: structured "?NN"
// subfields (German and Czech banks) or free text, and the Czech payment
// symbols in either.
func mt86(r *Row, v string) {
	r.Raw["86"] = v
	joined := strings.ReplaceAll(v, "\n", "")
	if loc := mtSubRe.FindAllStringSubmatchIndex(joined, -1); len(loc) >= 2 {
		sub := map[string]string{}
		for i, m := range loc {
			end := len(joined)
			if i+1 < len(loc) {
				end = loc[i+1][0]
			}
			k := joined[m[2]:m[3]]
			sub[k] += joined[m[1]:end]
		}
		var purpose strings.Builder
		for _, k := range []string{"20", "21", "22", "23", "24", "25", "26", "27", "28", "29", "60", "61", "62", "63"} {
			purpose.WriteString(sub[k])
		}
		desc := purpose.String()
		// SEPA keywords inside the purpose: EREF+ end-to-end id, SVWZ+ text.
		if kw := sepaKeyRe.FindAllStringSubmatchIndex(desc, -1); len(kw) > 0 {
			parts := map[string]string{}
			for i, m := range kw {
				end := len(desc)
				if i+1 < len(kw) {
					end = kw[i+1][0]
				}
				parts[desc[m[2]:m[3]]] = strings.TrimSpace(desc[m[1]:end])
			}
			if e := parts["EREF"]; e != "" && !strings.EqualFold(e, "NOTPROVIDED") && r.Reference == "" {
				r.Reference = e
			}
			if t := parts["SVWZ"]; t != "" {
				desc = t
			}
		}
		r.Description = joinText(desc)
		if r.Description == "" {
			r.Description = joinText(sub["00"])
		}
		name := sub["32"]
		if sub["33"] != "" {
			if len([]rune(sub["32"])) < 27 {
				name += " "
			}
			name += sub["33"]
		}
		r.Counterparty = joinText(name)
		if acct := strings.TrimSpace(sub["31"]); acct != "" {
			r.CounterpartyAccount = acct
			if bank := strings.TrimSpace(sub["30"]); bank != "" && !ibanRe.MatchString(acct) {
				r.CounterpartyAccount = acct + "/" + bank
			}
		}
		for k, val := range sub {
			r.Raw["86?"+k] = val
		}
	} else {
		r.Description = joinText(strings.ReplaceAll(v, "\n", " "))
	}
	r.VS, r.KS, r.SS = symbols(r.Reference, r.Description, strings.ReplaceAll(v, "\n", " "))
}
