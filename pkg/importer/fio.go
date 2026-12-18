package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Fio banka API JSON (/ib_api/rest/periods/.../transactions.json and
// /by-id/...). Every movement is an object of columns column0..column27,
// each {"value": ..., "name": ..., "id": ...} or null.

type fioDoc struct {
	AccountStatement *struct {
		Info            map[string]json.RawMessage `json:"info"`
		TransactionList struct {
			Transaction []map[string]*fioColumn `json:"transaction"`
		} `json:"transactionList"`
	} `json:"accountStatement"`
}

type fioColumn struct {
	Value json.RawMessage `json:"value"`
	Name  string          `json:"name"`
	ID    int             `json:"id"`
}

// fioText turns a JSON string or number into text; null is "".
func fioText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return strings.TrimSpace(s)
		}
	}
	return string(raw)
}

// jsonDec reads a JSON number exactly, including exponent forms.
func jsonDec(s string) (fin.Dec, error) {
	if d, err := fin.ParseDec(s); err == nil {
		return d, nil
	}
	s = strings.TrimSpace(s)
	// Bound the exponent: big.Rat would build 10^n for "1e999999999".
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || exp > 18 || exp < -18 {
			return 0, fmt.Errorf("%q is not a number in the range of money amounts", s)
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	return fin.ParseDec(r.FloatString(fin.Places))
}

// fioDate turns "2026-11-05+0100" into "2026-11-05".
func fioDate(s string) string {
	d, _ := isoDate(s)
	return d
}

func parseFio(data []byte) (Statement, error) {
	var doc fioDoc
	if err := json.Unmarshal(trimBOM(data), &doc); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return Statement{}, fmt.Errorf("the JSON is malformed at byte %d: %w", se.Offset, err)
		}
		return Statement{}, fmt.Errorf("the JSON does not have the shape of a Fio statement: %w", err)
	}
	if doc.AccountStatement == nil {
		return Statement{}, errors.New(`no "accountStatement" object: the file is not a Fio API statement`)
	}
	info := map[string]string{}
	for k, v := range doc.AccountStatement.Info {
		info[k] = fioText(v)
	}
	s := Statement{
		Parser:   parserFio,
		IBAN:     info["iban"],
		Number:   info["accountId"],
		BankCode: info["bankId"],
		Currency: info["currency"],
		From:     fioDate(info["dateStart"]),
		To:       fioDate(info["dateEnd"]),
		Raw:      compact(map[string]string{"bic": info["bic"], "idFrom": info["idFrom"], "idTo": info["idTo"], "idLastDownload": info["idLastDownload"]}),
	}
	if info["openingBalance"] != "" && info["closingBalance"] != "" {
		o, err := jsonDec(info["openingBalance"])
		if err != nil {
			return Statement{}, fmt.Errorf("info.openingBalance: %w", err)
		}
		c, err := jsonDec(info["closingBalance"])
		if err != nil {
			return Statement{}, fmt.Errorf("info.closingBalance: %w", err)
		}
		s.Opening, s.Closing, s.HasBalances = o, c, true
	}
	for i, tx := range doc.AccountStatement.TransactionList.Transaction {
		r, err := fioRow(tx, s.Currency)
		if err != nil {
			return Statement{}, fmt.Errorf("transaction %d: %w", i+1, err)
		}
		s.Rows = append(s.Rows, r)
	}
	return s, nil
}

func fioRow(tx map[string]*fioColumn, acctCcy string) (Row, error) {
	col := func(n int) string {
		c := tx[fmt.Sprintf("column%d", n)]
		if c == nil {
			return ""
		}
		return fioText(c.Value)
	}
	raw := map[string]string{}
	for k, c := range tx {
		if c == nil {
			continue
		}
		key := k
		if c.Name != "" {
			key = k + " " + c.Name
		}
		raw[key] = fioText(c.Value)
	}
	id := col(22)
	if id == "" {
		return Row{}, errors.New("column22 (ID pohybu, the movement id) is missing")
	}
	date := fioDate(col(0))
	if date == "" {
		return Row{}, fmt.Errorf("movement %s: column0 (date) %q is not a date", id, col(0))
	}
	amt, err := jsonDec(col(1))
	if err != nil {
		return Row{}, fmt.Errorf("movement %s: column1 (amount): %w", id, err)
	}
	r := Row{
		BankID:      id,
		Date:        date,
		Amount:      amt,
		Currency:    firstNonEmpty(col(14), acctCcy),
		VS:          normSymbol(col(5)),
		KS:          normKS(col(4)),
		SS:          normSymbol(col(6)),
		Description: firstNonEmpty(col(16), col(7), col(25), col(8)),
		Raw:         compact(raw),
	}
	r.Counterparty = col(10)
	if acct := col(2); acct != "" {
		r.CounterpartyAccount = acct
		if bank := col(3); bank != "" && !strings.Contains(acct, "/") && isDigits(strings.ReplaceAll(acct, "-", "")) {
			r.CounterpartyAccount = acct + "/" + bank
		}
	}
	// column18 "Upřesnění" holds the instructed amount of a converted
	// payment, "12.50 EUR".
	if spec := strings.Fields(col(18)); len(spec) == 2 && len(spec[1]) == 3 && spec[1] != r.Currency {
		if v, err := guessDec(spec[0]); err == nil {
			if amt < 0 && v > 0 {
				v = -v
			}
			r.OrigAmount, r.OrigCurrency = v, strings.ToUpper(spec[1])
		}
	}
	if r.VS == "" && r.KS == "" && r.SS == "" {
		r.VS, r.KS, r.SS = symbols(col(16), col(7))
	}
	return r, nil
}
