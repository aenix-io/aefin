package importer

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aefin/pkg/fin"
)

// ABO/GPC: the Czech fixed-width statement, windows-1250, one 128-character
// record per line. Positions below are 1-based as in the bank manuals.
//
// 074 header: 4-19 account number, 20-39 account name, 40-45 old balance
// date DDMMYY, 46-59 old balance in hellers, 60 sign, 61-74 new balance,
// 75 sign, 76-89 debit turnover, 90 sign, 91-104 credit turnover, 105 sign,
// 106-108 statement number, 109-114 statement date DDMMYY.
//
// 075 item: 4-19 account number, 20-35 counter account, 36-48 document
// number, 49-60 amount in hellers, 61 accounting code (1 debit, 2 credit,
// 4 reversal of a debit, 5 reversal of a credit), 62-71 VS, 72-81 bank
// code of the counter account (74-77) and KS (78-81), 82-91 SS, 92-97
// value date DDMMYY, 98-117 counter account name, 118 zero, 119-122
// currency (ISO numeric, 0203 = CZK), 123-128 due (booking) date DDMMYY.
//
// 076, 078 and 079 records continue the previous item with a transaction
// id, messages and the counterparty's details.

var isoNumeric = map[int]string{
	203: "CZK", 978: "EUR", 840: "USD", 826: "GBP", 756: "CHF", 985: "PLN", 348: "HUF",
	946: "RON", 752: "SEK", 578: "NOK", 208: "DKK", 392: "JPY", 124: "CAD", 36: "AUD",
	949: "TRY", 975: "BGN", 980: "UAH", 156: "CNY", 643: "RUB",
}

func parseGPC(data []byte) (Statement, error) {
	text, err := decodeText(data, "windows-1250")
	if err != nil {
		return Statement{}, err
	}
	s := Statement{Parser: parserGPC, Raw: map[string]string{}}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var cur *Row
	var headers int
	var debitTurnover, creditTurnover fin.Dec
	flush := func() {
		if cur != nil {
			cur.Description = joinText(cur.Description)
			cur.Raw = compact(cur.Raw)
			s.Rows = append(s.Rows, *cur)
			cur = nil
		}
	}
	for i, line := range lines {
		ln := i + 1
		line = strings.TrimRight(line, "\r\x1a")
		if strings.TrimSpace(line) == "" {
			continue
		}
		rec := []rune(line)
		field := func(from, to int) string { // 1-based, inclusive
			if from > len(rec) {
				return ""
			}
			if to > len(rec) {
				to = len(rec)
			}
			return string(rec[from-1 : to])
		}
		switch field(1, 3) {
		case "074":
			flush()
			if len(rec) < 114 {
				return Statement{}, fmt.Errorf("line %d: the 074 header is %d characters long, at least 114 are needed", ln, len(rec))
			}
			oldBal, err := gpcAmount(field(46, 59), field(60, 60))
			if err != nil {
				return Statement{}, fmt.Errorf("line %d: old balance: %w", ln, err)
			}
			newBal, err := gpcAmount(field(61, 74), field(75, 75))
			if err != nil {
				return Statement{}, fmt.Errorf("line %d: new balance: %w", ln, err)
			}
			oldDate, err := gpcDate(field(40, 45))
			if err != nil {
				return Statement{}, fmt.Errorf("line %d: old balance date: %w", ln, err)
			}
			stDate, err := gpcDate(field(109, 114))
			if err != nil {
				return Statement{}, fmt.Errorf("line %d: statement date: %w", ln, err)
			}
			dt, _ := gpcAmount(field(76, 89), "+")
			ct, _ := gpcAmount(field(91, 104), "+")
			acct := gpcAccount(field(4, 19))
			if headers == 0 {
				s.Number = acct
				s.AccountName = strings.TrimSpace(field(20, 39))
				s.Opening = oldBal
				if t, err := time.Parse("2006-01-02", oldDate); err == nil {
					s.From = t.AddDate(0, 0, 1).Format("2006-01-02")
				}
				s.Raw["statement_number"] = strings.TrimLeft(field(106, 108), "0")
			} else if acct != s.Number {
				return Statement{}, fmt.Errorf("line %d: a second statement for account %s in a file for %s: export one account per file", ln, acct, s.Number)
			}
			s.Closing = newBal
			s.To = stDate
			s.HasBalances = true
			debitTurnover += dt
			creditTurnover += ct
			headers++
		case "075":
			flush()
			if headers == 0 {
				return Statement{}, fmt.Errorf("line %d: an item (075) before the statement header (074)", ln)
			}
			if len(rec) < 122 {
				return Statement{}, fmt.Errorf("line %d: the 075 item is %d characters long, at least 122 are needed", ln, len(rec))
			}
			amt, err := gpcAmount(field(49, 60), "+")
			if err != nil {
				return Statement{}, fmt.Errorf("line %d: amount: %w", ln, err)
			}
			code := field(61, 61)
			switch code {
			case "1", "5":
				amt = -amt
			case "2", "4":
			default:
				return Statement{}, fmt.Errorf("line %d: accounting code %q at position 61 is not 1, 2, 4 or 5", ln, code)
			}
			valDate, _ := gpcDate(field(92, 97))
			date, derr := gpcDate(field(123, 128))
			if derr != nil || date == "" {
				date = valDate
			}
			if date == "" {
				return Statement{}, fmt.Errorf("line %d: neither the due date (123-128) nor the value date (92-97) is a DDMMYY date", ln)
			}
			ccy := ""
			if n, err := strconv.Atoi(strings.TrimSpace(field(118, 122))); err == nil {
				ccy = isoNumeric[n]
			}
			if ccy == "" {
				ccy = "CZK"
			}
			if s.Currency == "" {
				s.Currency = ccy
			}
			r := Row{
				BankID:    strings.TrimLeft(strings.TrimSpace(field(36, 48)), "0"),
				Date:      date,
				ValueDate: valDate,
				Amount:    amt,
				Currency:  ccy,
				VS:        normSymbol(field(62, 71)),
				KS:        normKS(field(78, 81)),
				SS:        normSymbol(field(82, 91)),
				Raw: map[string]string{
					"record":          line,
					"accounting_code": code,
				},
			}
			r.Counterparty = strings.TrimSpace(field(98, 117))
			if ca := gpcAccount(field(20, 35)); ca != "" {
				r.CounterpartyAccount = ca
				if bank := strings.TrimSpace(field(74, 77)); bank != "" && strings.Trim(bank, "0") != "" {
					r.CounterpartyAccount += "/" + bank
				}
			}
			cur = &r
		case "076":
			if cur == nil {
				return Statement{}, fmt.Errorf("line %d: a 076 record without the item (075) it belongs to", ln)
			}
			cur.Raw["076"] = line
			if id := strings.TrimSpace(field(4, 29)); id != "" {
				cur.Raw["transaction_id"] = id
			}
			cur.Description += " " + strings.TrimSpace(field(36, len(rec)))
		case "078", "079":
			if cur == nil {
				return Statement{}, fmt.Errorf("line %d: a %s record without the item (075) it belongs to", ln, field(1, 3))
			}
			cur.Raw[field(1, 3)] = field(4, len(rec))
			cur.Description += " " + strings.TrimSpace(field(4, len(rec)))
		default:
			return Statement{}, fmt.Errorf("line %d: unknown record type %q; a GPC line starts with 074, 075, 076, 078 or 079", ln, field(1, 3))
		}
	}
	flush()
	if headers == 0 {
		return Statement{}, errors.New("no statement header (074): the file is not ABO/GPC")
	}
	s.Raw["debit_turnover"] = debitTurnover.String()
	s.Raw["credit_turnover"] = creditTurnover.String()
	return s, nil
}

// gpcAmount reads hellers with a sign character ("+", "-", or "0" for plus).
func gpcAmount(digits, sign string) (fin.Dec, error) {
	digits = strings.TrimSpace(digits)
	if !isDigits(digits) {
		return 0, fmt.Errorf("%q is not a number of hellers", digits)
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > 9_000_000_000_000 {
		return 0, fmt.Errorf("%q is too large", digits)
	}
	d := fin.Dec(n * (int64(fin.One) / 100))
	if sign == "-" {
		d = -d
	}
	return d, nil
}

// gpcDate reads DDMMYY; "000000" or blanks mean no date.
func gpcDate(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.Trim(s, "0") == "" {
		return "", nil
	}
	t, err := time.Parse("020106", s)
	if err != nil {
		return "", fmt.Errorf("%q is not a DDMMYY date", s)
	}
	return t.Format("2006-01-02"), nil
}

// gpcAccount formats a 16-digit account (6-digit prefix and 10-digit
// number) as "prefix-number" or "number"; all zeros mean none.
func gpcAccount(s string) string {
	s = strings.TrimSpace(s)
	if strings.Trim(s, "0") == "" {
		return ""
	}
	if len(s) == 16 && isDigits(s) {
		prefix := strings.TrimLeft(s[:6], "0")
		num := strings.TrimLeft(s[6:], "0")
		if prefix != "" {
			return prefix + "-" + num
		}
		return num
	}
	return strings.TrimLeft(s, "0")
}
