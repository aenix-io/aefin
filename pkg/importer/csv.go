package importer

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aefin/pkg/fin"
)

// CSVMapping maps the columns of a generic CSV, each by header name or by
// 0-based index written as a string.
type CSVMapping struct {
	Delimiter  string `json:"delimiter"`   // "," ";" "\t"; empty = sniffed
	Decimal    string `json:"decimal"`     // "." or ","; empty = sniffed
	DateFormat string `json:"date_format"` // Go layout or "YYYY-MM-DD", "DD.MM.YYYY", "MM/DD/YYYY", "DD/MM/YYYY"; empty = sniffed
	SkipRows   int    `json:"skip_rows"`   // lines before the header row

	Date                string `json:"date"`
	ValueDate           string `json:"value_date"`
	Amount              string `json:"amount"` // one signed amount, or
	Credit              string `json:"credit"` // money in and
	Debit               string `json:"debit"`  // money out columns
	Currency            string `json:"currency"`
	Counterparty        string `json:"counterparty"`
	CounterpartyAccount string `json:"counterparty_account"`
	Description         string `json:"description"`
	Reference           string `json:"reference"`
	BankID              string `json:"bank_id"`
	VS                  string `json:"vs"`
	Balance             string `json:"balance"` // running balance after the row

	Encoding string `json:"encoding"` // "utf-8" (default), "windows-1250", "iso-8859-2"
}

var namedDateFormats = map[string]string{
	"YYYY-MM-DD": "2006-1-2",
	"DD.MM.YYYY": "2.1.2006",
	"MM/DD/YYYY": "1/2/2006",
	"DD/MM/YYYY": "2/1/2006",
	"DD-MM-YYYY": "2-1-2006",
	"YYYY/MM/DD": "2006/1/2",
	"DD.MM.YY":   "2.1.06",
	"YYYYMMDD":   "20060102",
}

// sniffOrder is the order date formats are tried in; the first that reads
// every sampled value wins, so the ambiguous day-first form comes before
// the US month-first one only when a day above 12 proves it.
var sniffOrder = []string{"YYYY-MM-DD", "DD.MM.YYYY", "DD-MM-YYYY", "YYYY/MM/DD", "DD/MM/YYYY", "MM/DD/YYYY", "DD.MM.YY", "YYYYMMDD"}

// Header names Sniff recognises, folded to letters and digits.
var csvSynonyms = []struct {
	field string
	names []string
}{
	{"BankID", []string{"id", "transactionid", "transaktionsid", "idpohybu", "idtransakce", "transakcniid", "referencebanky", "transaktionsnummer", "bankreference"}},
	{"ValueDate", []string{"valuedate", "valuta", "datumvaluty", "wertstellung", "valutadatum", "valutatag"}},
	{"Date", []string{"date", "bookingdate", "transactiondate", "postingdate", "posteddate", "completeddate", "datum", "datumzauctovani", "datumprovedeni", "datumpohybu", "datumtransakce", "datumzuctovani", "zauctovano", "buchungstag", "buchungsdatum", "auftragsdatum"}},
	{"Amount", []string{"amount", "transactionamount", "castka", "objem", "castkavmene", "castkavmeneuctu", "betrag", "umsatz", "betrageur", "betragczk"}},
	{"Credit", []string{"credit", "creditamount", "paidin", "moneyin", "deposit", "deposits", "prijem", "prijmy", "kredit", "haben", "gutschrift", "eingang"}},
	{"Debit", []string{"debit", "debitamount", "paidout", "moneyout", "withdrawal", "withdrawals", "vydaj", "vydaje", "debet", "soll", "lastschrift", "ausgang"}},
	{"Currency", []string{"currency", "ccy", "mena", "menauctu", "wahrung", "waehrung"}},
	{"CounterpartyAccount", []string{"counterpartyaccount", "accountnumber", "iban", "protiucet", "cisloprotiuctu", "ucetprotistrany", "kontonummer", "ibandespartners", "empfangeriban", "partneriban", "kontoprotistrany"}},
	{"Counterparty", []string{"counterparty", "payee", "payer", "name", "beneficiary", "merchant", "nazevprotiuctu", "nazevprotistrany", "protistrana", "nazevuctu", "jmeno", "empfanger", "empfaenger", "auftraggeber", "begunstigter", "beguenstigter", "begunstigterzahlungspflichtiger", "namedespartners", "zahlungsempfanger"}},
	{"Description", []string{"description", "details", "memo", "narrative", "popis", "zprava", "zpravaproprijemce", "poznamka", "popistransakce", "verwendungszweck", "buchungstext", "beschreibung", "text"}},
	{"Reference", []string{"reference", "paymentreference", "ref", "referenceplatby", "referenz", "endtoendid", "endtoendreferenz", "eref"}},
	{"VS", []string{"vs", "variablesymbol", "variabilnisymbol", "varsymbol"}},
	{"Balance", []string{"balance", "runningbalance", "zustatek", "zustatekpo", "saldo", "kontostand", "balanceafter"}},
}

func foldHeader(h string) string {
	var b strings.Builder
	for _, c := range fin.Fold(h) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Sniff proposes a mapping from the header row (English, Czech and German
// names) and returns it with the headers and the first five data rows, for
// the UI to show and correct.
func Sniff(data []byte) (CSVMapping, []string, [][]string, error) {
	m := CSVMapping{Encoding: "utf-8"}
	raw := trimBOM(data)
	if !utf8.Valid(raw) {
		m.Encoding = "windows-1250"
	}
	text, err := decodeText(raw, m.Encoding)
	if err != nil {
		return m, nil, nil, err
	}
	lines := splitLines(text)
	m.Delimiter = sniffDelimiter(lines)
	recs, err := readCSV(text, m.Delimiter, 0)
	if err != nil {
		return m, nil, nil, err
	}
	// The header is the row among the first ten that names most columns.
	best, bestScore := 0, -1
	for i := 0; i < len(recs) && i < 10; i++ {
		score := 0
		for _, h := range recs[i].fields {
			if sniffField(foldHeader(h)) != "" {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if len(recs) == 0 {
		return m, nil, nil, errors.New("the file is empty")
	}
	m.SkipRows = recs[best].line - 1
	headers := recs[best].fields
	for _, h := range headers {
		field := sniffField(foldHeader(h))
		if field == "" {
			continue
		}
		p := m.field(field)
		if *p == "" {
			*p = strings.TrimSpace(h)
		}
	}
	var sample [][]string
	for _, r := range recs[best+1:] {
		if len(sample) == 5 {
			break
		}
		sample = append(sample, r.fields)
	}
	// Sniff the decimal separator and date format from up to 50 rows.
	data2 := recs[best+1:]
	if len(data2) > 50 {
		data2 = data2[:50]
	}
	idx := headerIndex(headers)
	amountCols := []string{m.Amount, m.Credit, m.Debit, m.Balance}
	var nums []string
	for _, c := range amountCols {
		if i, ok := idx.find(c); ok {
			for _, r := range data2 {
				if i < len(r.fields) {
					nums = append(nums, r.fields[i])
				}
			}
		}
	}
	m.Decimal = sniffDecimal(nums)
	if i, ok := idx.find(m.Date); ok {
		var dates []string
		for _, r := range data2 {
			if i < len(r.fields) {
				dates = append(dates, r.fields[i])
			}
		}
		m.DateFormat = sniffDateFormat(dates)
	}
	return m, headers, sample, nil
}

func sniffField(folded string) string {
	for _, s := range csvSynonyms {
		for _, n := range s.names {
			if folded == n {
				return s.field
			}
		}
	}
	return ""
}

func (m *CSVMapping) field(name string) *string {
	switch name {
	case "Date":
		return &m.Date
	case "ValueDate":
		return &m.ValueDate
	case "Amount":
		return &m.Amount
	case "Credit":
		return &m.Credit
	case "Debit":
		return &m.Debit
	case "Currency":
		return &m.Currency
	case "Counterparty":
		return &m.Counterparty
	case "CounterpartyAccount":
		return &m.CounterpartyAccount
	case "Description":
		return &m.Description
	case "Reference":
		return &m.Reference
	case "BankID":
		return &m.BankID
	case "VS":
		return &m.VS
	case "Balance":
		return &m.Balance
	}
	panic("unknown mapping field " + name)
}

func splitLines(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func sniffDelimiter(lines []string) string {
	best, bestN := ",", 0
	for _, d := range []string{";", "\t", ",", "|"} {
		// The delimiter appears the same, non-zero number of times in most
		// of the first lines; prefer the one that splits most.
		counts := map[int]int{}
		for i, l := range lines {
			if i == 20 {
				break
			}
			if strings.TrimSpace(l) == "" {
				continue
			}
			counts[strings.Count(l, d)]++
		}
		for n, k := range counts {
			if n > 0 && k >= 2 && n*k > bestN {
				best, bestN = d, n*k
			}
		}
	}
	return best
}

func sniffDecimal(values []string) string {
	comma, dot := 0, 0
	for _, v := range values {
		v = strings.TrimSpace(v)
		lc, ld := strings.LastIndexByte(v, ','), strings.LastIndexByte(v, '.')
		switch {
		case lc > ld && len(v)-lc-1 <= 2 && len(v)-lc-1 >= 1:
			comma++
		case ld > lc && len(v)-ld-1 >= 1:
			dot++
		}
	}
	if comma > dot {
		return ","
	}
	return "."
}

func sniffDateFormat(values []string) string {
	for _, name := range sniffOrder {
		layout := namedDateFormats[name]
		ok, n := true, 0
		for _, v := range values {
			v = dateToken(v)
			if v == "" {
				continue
			}
			n++
			if _, err := time.Parse(layout, v); err != nil {
				ok = false
				break
			}
		}
		if ok && n > 0 {
			return name
		}
	}
	return ""
}

// dateToken drops a time part: "2026-11-05 10:22" and "2026-11-05T10:22Z".
func dateToken(v string) string {
	v = strings.TrimSpace(v)
	if f := strings.Fields(v); len(f) > 0 {
		v = f[0]
	}
	if len(v) > 10 {
		if i := strings.IndexByte(v, 'T'); i == 10 {
			v = v[:10]
		}
	}
	return v
}

type csvRecord struct {
	line   int
	fields []string
}

func readCSV(text, delim string, skip int) ([]csvRecord, error) {
	lines := splitLines(text)
	if skip > len(lines) {
		skip = len(lines)
	}
	body := strings.Join(lines[skip:], "\n")
	cr := csv.NewReader(strings.NewReader(body))
	if delim == "" {
		delim = ","
	}
	d, _ := utf8.DecodeRuneInString(delim)
	if delim == `\t` || delim == "tab" {
		d = '\t'
	}
	cr.Comma = d
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	var out []csvRecord
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, fmt.Errorf("line %d: %w", pe.Line+skip, pe.Err)
			}
			return nil, err
		}
		line, _ := cr.FieldPos(0)
		empty := true
		for _, f := range rec {
			if strings.TrimSpace(f) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		out = append(out, csvRecord{line: line + skip, fields: rec})
	}
	return out, nil
}

type headerIdx map[string]int

func headerIndex(headers []string) headerIdx {
	m := headerIdx{}
	for i, h := range headers {
		k := strings.ToLower(strings.TrimSpace(h))
		if _, ok := m[k]; !ok {
			m[k] = i
		}
	}
	return m
}

// find resolves a column given by header name or by 0-based index.
func (h headerIdx) find(col string) (int, bool) {
	col = strings.TrimSpace(col)
	if col == "" {
		return 0, false
	}
	if i, ok := h[strings.ToLower(col)]; ok {
		return i, true
	}
	if n, err := strconv.Atoi(col); err == nil && n >= 0 {
		return n, true
	}
	return 0, false
}

func parseCSV(data []byte, m CSVMapping) (Statement, error) {
	text, err := decodeText(data, m.Encoding)
	if err != nil {
		return Statement{}, err
	}
	if m.Delimiter == "" {
		m.Delimiter = sniffDelimiter(splitLines(text))
	}
	recs, err := readCSV(text, m.Delimiter, m.SkipRows)
	if err != nil {
		return Statement{}, err
	}
	if len(recs) == 0 {
		return Statement{}, errors.New("the file has no header row after the skipped rows")
	}
	headers := recs[0].fields
	idx := headerIndex(headers)
	col := map[string]int{}
	for name, spec := range map[string]string{
		"date": m.Date, "value_date": m.ValueDate, "amount": m.Amount, "credit": m.Credit, "debit": m.Debit,
		"currency": m.Currency, "counterparty": m.Counterparty, "counterparty_account": m.CounterpartyAccount,
		"description": m.Description, "reference": m.Reference, "bank_id": m.BankID, "vs": m.VS, "balance": m.Balance,
	} {
		if spec == "" {
			continue
		}
		i, ok := idx.find(spec)
		if !ok {
			return Statement{}, fmt.Errorf("the mapping names column %q for %s, but the header has no such column (headers: %s)", spec, name, strings.Join(headers, ", "))
		}
		col[name] = i
	}
	if _, ok := col["date"]; !ok {
		return Statement{}, errors.New("the mapping has no date column")
	}
	_, hasAmount := col["amount"]
	_, hasCredit := col["credit"]
	_, hasDebit := col["debit"]
	if !hasAmount && !hasCredit && !hasDebit {
		return Statement{}, errors.New("the mapping has neither an amount column nor credit and debit columns")
	}
	body := recs[1:]
	if m.Decimal == "" {
		var nums []string
		for _, k := range []string{"amount", "credit", "debit", "balance"} {
			if i, ok := col[k]; ok {
				for _, r := range body {
					if i < len(r.fields) {
						nums = append(nums, r.fields[i])
					}
				}
			}
		}
		m.Decimal = sniffDecimal(nums)
	}
	decimal := '.'
	if m.Decimal == "," {
		decimal = ','
	}
	layout := m.DateFormat
	if layout == "" {
		var dates []string
		for _, r := range body {
			if i := col["date"]; i < len(r.fields) {
				dates = append(dates, r.fields[i])
			}
		}
		layout = sniffDateFormat(dates)
		if layout == "" {
			return Statement{}, errors.New("the date format cannot be recognised: set it in the mapping (for example DD.MM.YYYY)")
		}
	}
	if l, ok := namedDateFormats[layout]; ok {
		layout = l
	}
	get := func(r csvRecord, name string) string {
		i, ok := col[name]
		if !ok || i >= len(r.fields) {
			return ""
		}
		return strings.TrimSpace(r.fields[i])
	}
	num := func(r csvRecord, name string) (fin.Dec, bool, error) {
		v := get(r, name)
		// Drop a currency code or sign written with the number ("1 234,50 CZK", "€12.00").
		if f := strings.Fields(v); len(f) >= 2 && isCurrencyCode(f[len(f)-1]) {
			v = strings.Join(f[:len(f)-1], " ")
		}
		v = strings.TrimSpace(strings.Trim(v, "€$£"))
		if v == "" {
			return 0, false, nil
		}
		d, err := fin.ParseLocaleDec(v, decimal)
		if err != nil {
			return 0, false, fmt.Errorf("line %d: %s %q is not a number with %q as the decimal separator", r.line, name, get(r, name), string(decimal))
		}
		return d, true, nil
	}
	type crow struct {
		row     Row
		balance fin.Dec
		hasBal  bool
	}
	var rows []crow
	for _, r := range body {
		rawDate := get(r, "date")
		if rawDate == "" {
			continue // a summary or blank row
		}
		t, err := time.Parse(layout, dateToken(rawDate))
		if err != nil {
			return Statement{}, fmt.Errorf("line %d: date %q does not match the format %s", r.line, rawDate, m.DateFormat)
		}
		row := Row{
			Date:                t.Format("2006-01-02"),
			Currency:            strings.ToUpper(get(r, "currency")),
			Counterparty:        get(r, "counterparty"),
			CounterpartyAccount: get(r, "counterparty_account"),
			Description:         get(r, "description"),
			Reference:           get(r, "reference"),
			BankID:              get(r, "bank_id"),
			Raw:                 map[string]string{},
		}
		if v := get(r, "value_date"); v != "" {
			if vt, err := time.Parse(layout, dateToken(v)); err == nil {
				row.ValueDate = vt.Format("2006-01-02")
			}
		}
		if hasAmount {
			a, ok, err := num(r, "amount")
			if err != nil {
				return Statement{}, err
			}
			if ok {
				row.Amount = a
			}
		}
		if row.Amount == 0 && (hasCredit || hasDebit) {
			c, _, err := num(r, "credit")
			if err != nil {
				return Statement{}, err
			}
			d, _, err := num(r, "debit")
			if err != nil {
				return Statement{}, err
			}
			row.Amount = c.Abs() - d.Abs()
		}
		bal, hasBal, err := num(r, "balance")
		if err != nil {
			return Statement{}, err
		}
		if v := get(r, "vs"); v != "" {
			row.VS = normSymbol(v)
		}
		vs, ks, ss := symbols(row.Reference, row.Description)
		if row.VS == "" {
			row.VS = vs
		}
		row.KS, row.SS = ks, ss
		for i, h := range headers {
			if i < len(r.fields) {
				row.Raw[strings.TrimSpace(h)] = r.fields[i]
			}
		}
		row.Raw = compact(row.Raw)
		rows = append(rows, crow{row: row, balance: bal, hasBal: hasBal})
	}
	s := Statement{Parser: parserCSV}
	if len(rows) == 0 {
		return s, nil
	}
	if rows[0].row.Date > rows[len(rows)-1].row.Date {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].row.Date < rows[j].row.Date })
	allBal := true
	for _, r := range rows {
		if !r.hasBal {
			allBal = false
		}
		s.Rows = append(s.Rows, r.row)
		if s.Currency == "" {
			s.Currency = r.row.Currency
		}
	}
	if allBal {
		s.HasBalances = true
		s.Opening = rows[0].balance - rows[0].row.Amount
		s.Closing = rows[len(rows)-1].balance
		s.Raw = map[string]string{"opening": "derived"}
	}
	return s, nil
}

// guessDec reads a number whose decimal separator is unknown.
func guessDec(s string) (fin.Dec, error) {
	return fin.ParseLocaleDec(s, rune(sniffDecimal([]string{s})[0]))
}

func isCurrencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}
