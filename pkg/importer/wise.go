package importer

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Wise balance statement CSV: one file per currency balance, columns
// "TransferWise ID", "Date", "Amount", "Currency", "Description",
// "Payment Reference", "Running Balance", "Exchange From", "Exchange To",
// "Exchange Rate", "Payer Name", "Payee Name", "Payee Account Number",
// "Merchant", "Card Last Four Digits", "Total fees" and a few more.

func parseWise(data []byte) (Statement, error) {
	text, err := decodeText(data, "")
	if err != nil {
		return Statement{}, err
	}
	cr := csv.NewReader(strings.NewReader(text))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return Statement{}, fmt.Errorf("the header row cannot be read: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	idCol, ok := col["transferwise id"]
	if !ok {
		idCol, ok = col["id"]
	}
	if !ok {
		return Statement{}, errors.New(`the header has no "TransferWise ID" column: export the balance statement as CSV from Wise`)
	}
	for _, need := range []string{"date", "amount", "currency"} {
		if _, ok := col[need]; !ok {
			return Statement{}, fmt.Errorf("the header has no %q column", need)
		}
	}
	_, hasBalance := col["running balance"]
	get := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	type wrow struct {
		row     Row
		balance fin.Dec
		fee     fin.Dec // the fee as a positive number
		line    int
	}
	var rows []wrow
	ccy := ""
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line, _ := cr.FieldPos(0)
		if err != nil {
			return Statement{}, fmt.Errorf("line %d: %w", line, err)
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		raw := map[string]string{}
		for i, h := range header {
			if i < len(rec) {
				raw[strings.TrimSpace(h)] = rec[i]
			}
		}
		id := strings.TrimSpace(rec[idCol])
		date, err := wiseDate(get(rec, "date"))
		if err != nil {
			return Statement{}, fmt.Errorf("line %d (%s): %w", line, id, err)
		}
		amt, err := fin.ParseDec(get(rec, "amount"))
		if err != nil {
			return Statement{}, fmt.Errorf("line %d (%s): amount %q is not a number", line, id, get(rec, "amount"))
		}
		c := strings.ToUpper(get(rec, "currency"))
		if ccy == "" {
			ccy = c
		} else if c != ccy {
			return Statement{}, fmt.Errorf("line %d (%s): the file mixes %s and %s; Wise gives one statement per currency balance, so export each balance separately", line, id, ccy, c)
		}
		w := wrow{line: line}
		if hasBalance {
			if w.balance, err = fin.ParseDec(get(rec, "running balance")); err != nil {
				return Statement{}, fmt.Errorf("line %d (%s): running balance %q is not a number", line, id, get(rec, "running balance"))
			}
		}
		if f := get(rec, "total fees"); f != "" {
			if w.fee, err = fin.ParseDec(f); err != nil {
				return Statement{}, fmt.Errorf("line %d (%s): total fees %q is not a number", line, id, f)
			}
			w.fee = w.fee.Abs()
		}
		r := Row{
			BankID:              id,
			Reference:           get(rec, "payment reference"),
			Date:                date,
			Amount:              amt,
			Currency:            c,
			Description:         get(rec, "description"),
			CounterpartyAccount: get(rec, "payee account number"),
			Raw:                 compact(raw),
		}
		if amt > 0 {
			r.Counterparty = firstNonEmpty(get(rec, "payer name"), get(rec, "merchant"))
		} else {
			r.Counterparty = firstNonEmpty(get(rec, "payee name"), get(rec, "merchant"), get(rec, "payer name"))
		}
		r.VS, r.KS, r.SS = symbols(r.Reference)
		// A conversion: the rate converts Exchange From into Exchange To.
		from, to := strings.ToUpper(get(rec, "exchange from")), strings.ToUpper(get(rec, "exchange to"))
		if rate, err := fin.ParseDec(get(rec, "exchange rate")); err == nil && rate != 0 && from != "" && to != "" && from != to {
			r.FXRate = rate
			other := to
			if to == c {
				other = from
			}
			if other != c {
				r.OrigCurrency = other
				if v, err := fin.ParseDec(get(rec, "exchange to amount")); err == nil && other == to {
					r.OrigAmount = v.Abs()
				} else {
					// The statement gives the rate but not the other side:
					// compute it from the moved amount without the fee.
					base := amt.Abs() - w.fee
					if other == to {
						r.OrigAmount = base.Mul(rate).Round(2)
					} else {
						r.OrigAmount = base.Div(rate).Round(2)
					}
					r.Raw["orig_amount"] = "derived"
				}
				if amt < 0 {
					r.OrigAmount = -r.OrigAmount
				}
			}
		}
		w.row = r
		rows = append(rows, w)
	}
	if len(rows) == 0 {
		return Statement{}, errors.New("the file has no movements")
	}
	// Order by date, file order within a day; Wise lists newest first.
	if rows[0].row.Date > rows[len(rows)-1].row.Date {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].row.Date < rows[j].row.Date })

	s := Statement{Parser: parserWise, Currency: ccy}
	// Fees: newer exports include "Total fees" in Amount, older ones list
	// it beside. The running balance tells which: when a row with a fee
	// moved the balance by Amount − fee, the fee is separate.
	separate := false
	if hasBalance {
		for i := 1; i < len(rows); i++ {
			if rows[i].fee != 0 && rows[i].balance-rows[i-1].balance == rows[i].row.Amount-rows[i].fee &&
				rows[i].row.Amount-rows[i].fee != rows[i].row.Amount {
				separate = true
				break
			}
		}
	}
	for i := range rows {
		r := &rows[i].row
		if rows[i].fee != 0 {
			r.Fee = -rows[i].fee
			if separate {
				r.Amount -= rows[i].fee
			}
		}
		s.Rows = append(s.Rows, *r)
	}
	if hasBalance {
		s.HasBalances = true
		s.Opening = rows[0].balance - s.Rows[0].Amount
		s.Closing = rows[len(rows)-1].balance
		if separate {
			s.Raw = map[string]string{"fees": "separate"}
		}
	}
	return s, nil
}

func wiseDate(s string) (string, error) {
	s = strings.TrimSpace(s)
	if f := strings.Fields(s); len(f) > 0 {
		s = f[0]
	}
	for _, layout := range []string{"02-01-2006", "2006-01-02", "02/01/2006", "02.01.2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("date %q is not DD-MM-YYYY", s)
}
