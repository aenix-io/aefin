package report

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// AccountantExport is the data the entities' accountants book from: one
// row per split of the months From..To with the date, the document number
// or variable symbol, the counterparty with its IČO and DIČ, the
// description, the amount and currency of the payment, the rate and its
// source (ČNB for the s.r.o.), the amount in the entity's currency, the
// accounting account (the split's own, else the entity's mapping of the
// category or its nearest mapped parent), the bank account's code, the VAT
// rate, amount, reverse charge and tax date, the documents, and a flag on
// expenses at or above the entity's threshold that have no document. A
// second table lists the 1099 contractors of a US corporation with what
// they were paid in To's year.
func AccountantExport(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("accountant_export", "Export for the accountant")
	maps := map[string]fin.AccountMap{}
	for _, m := range c.d.AccountMaps {
		maps[m.EntityID] = m
	}
	cols := []Column{
		{Key: "date", Label: "Date", Kind: ColDate}, text("entity", "Entity"), text("txn", "Transaction"), text("document_number", "Document number"),
		text("vs", "Variable symbol"), text("counterparty", "Counterparty"), text("reg_id", "IČO / EIN"), text("vat_id", "DIČ"),
		text("description", "Description"), money("amount", "Amount"), text("currency", "Currency"),
		{Key: "rate", Label: "Rate", Kind: ColText}, text("rate_source", "Rate source"), money("entity_amount", "Amount, entity currency"),
		text("entity_currency", "Entity currency"), text("category", "Category"), text("account", "Account"), text("bank_account", "Bank account code"),
		text("cash_class", "Cash flow"), {Key: "vat_rate", Label: "VAT rate", Kind: ColPct}, money("vat", "VAT"), text("reverse_charge", "Reverse charge"),
		{Key: "tax_date", Label: "Tax date", Kind: ColDate}, text("documents", "Documents"), text("missing_document", "Missing document"),
	}
	t := Table{ID: "lines", Title: "Lines " + c.o.From + " to " + c.o.To, Columns: cols}
	missing := 0
	for _, tx := range c.d.Txns {
		m := fin.Month(tx.Date)
		if !c.inScope(tx.EntityID) || m < c.o.From || m > c.o.To {
			continue
		}
		e := c.ents[tx.EntityID]
		am := maps[tx.EntityID]
		cp := c.cps[tx.CounterpartyID]
		cpName := cp.Name
		if cpName == "" {
			cpName = tx.Counterparty
		}
		docs := append([]string{}, tx.DocIDs...)
		var numbers []string
		for _, a := range c.allocTx[tx.ID] {
			if i, ok := c.invIdx[a.InvoiceID]; ok {
				inv := c.d.Invoices[i]
				numbers = append(numbers, inv.Number)
				if inv.DocID != "" {
					docs = append(docs, inv.DocID)
				}
			}
		}
		pair := c.pairOf[tx.ID]
		for i, s := range tx.Splits {
			ea := fin.SplitEntity(tx, i)
			acct := s.Account
			if acct == "" {
				acct = c.mappedAccount(am, s.Category)
			}
			cat, kind := c.splitCategory(s)
			if pair != nil && pair.Kind != fin.PairIntercompany {
				kind = fin.KindTransfer
			}
			miss := ""
			if ea < 0 && len(docs) == 0 && (kind == fin.KindExpense || kind == fin.KindCOGS) && ea.Abs() >= e.DocThreshold {
				miss = "yes"
				missing++
			}
			cells := map[string]Cell{
				"date": Text(tx.Date), "entity": Text(e.Name), "txn": Text(tx.ID), "document_number": Text(strings.Join(numbers, " ")),
				"vs": Text(tx.VS), "counterparty": Text(cpName), "reg_id": Text(cp.RegID), "vat_id": Text(cp.VATID),
				"description": Text(firstNonEmpty(s.Memo, tx.Description)), "amount": Num(s.Amount), "currency": Text(tx.Currency),
				"rate": Text(tx.FX.EntityRate.String()), "rate_source": Text(tx.FX.Source), "entity_amount": Num(ea),
				"entity_currency": Text(e.Currency), "category": Text(c.catName(cat)), "account": Text(acct),
				"bank_account": Text(am.Bank[tx.AccountID]), "cash_class": Text(c.splitClass(s, kind)),
				"documents": Text(strings.Join(docs, " ")), "missing_document": Text(miss),
			}
			if s.VAT != nil {
				cells["vat_rate"] = Num(s.VAT.Rate)
				cells["vat"] = Num(s.VAT.Amount)
				if s.VAT.ReverseCharge {
					cells["reverse_charge"] = Text("yes")
				}
				cells["tax_date"] = Text(s.VAT.TaxDate)
			}
			t.Rows = append(t.Rows, Row{Key: tx.ID + "/" + strconv.Itoa(i), Drill: "ids=" + tx.ID, Cells: cells})
		}
	}
	r.Tables = []Table{t}
	r.KPIs = []KPI{
		{ID: "lines", Label: "Lines", Value: fin.D(int64(len(t.Rows))), Unit: UnitCount},
		{ID: "missing_documents", Label: "Expenses without a document", Value: fin.D(int64(missing)), Unit: UnitCount, Tone: warnIf(missing > 0)},
	}

	year := c.o.To[:4]
	t99 := Table{ID: "1099", Title: "1099 contractors, " + year, Columns: []Column{
		text("entity", "Entity"), text("counterparty", "Contractor"), text("reg_id", "Tax id"), text("w8ben", "W-8BEN on file"),
		{Key: "payments", Label: "Payments", Kind: ColInt}, {Key: "paid", Label: "Paid", Kind: ColMoney, Currency: "USD"},
	}}
	for _, id := range c.entityIDs() {
		e := c.ents[id]
		if e.Kind != fin.EntityCorporation || e.Country != "US" && e.Country != "" {
			continue
		}
		paid, count := map[string]Dec{}, map[string]int{}
		for _, tx := range c.d.Txns {
			if tx.EntityID != id || !strings.HasPrefix(tx.Date, year) || tx.USDAmount >= 0 || c.pairOf[tx.ID] != nil {
				continue
			}
			if cp, ok := c.cps[tx.CounterpartyID]; ok && cp.Is1099 {
				paid[cp.ID] -= tx.USDAmount
				count[cp.ID]++
			}
		}
		for _, cid := range sortedKeys(paid) {
			cp := c.cps[cid]
			w8 := ""
			if cp.W8BEN {
				w8 = "yes"
			}
			t99.Rows = append(t99.Rows, Row{Key: id + "/" + cid, Drill: "entity=" + id + "&counterparty=" + cid + "&from=" + year + "-01&to=" + year + "-12",
				Cells: map[string]Cell{"entity": Text(e.Name), "counterparty": Text(cp.Name), "reg_id": Text(cp.RegID), "w8ben": Text(w8),
					"payments": Num(fin.D(int64(count[cid]))), "paid": Num(paid[cid])}})
		}
	}
	if len(t99.Rows) > 0 {
		r.Tables = append(r.Tables, t99)
	}
	return c.finish(r)
}

// mappedAccount is the account code the entity's map gives a category,
// walking up to the nearest mapped parent.
func (c *ctx) mappedAccount(am fin.AccountMap, cat string) string {
	for n := 0; cat != "" && n < 32; n++ {
		if code, ok := am.Map[cat]; ok {
			return code
		}
		cat = c.cats[cat].Parent
	}
	return ""
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// CSV writes a table as CSV for spreadsheets: UTF-8 with a byte-order
// mark (so Excel reads the accents), comma-separated, numbers with a
// decimal point, money with two decimals. Money columns name their
// currency in the header (the column's own, else currency). Text cells
// that a spreadsheet would run as a formula (starting with = + - @, a tab
// or a carriage return) get a leading apostrophe.
func CSV(t Table, currency string) []byte { return writeCSV(t, currency, ',', ".") }

// CSVCzech writes a table for a Czech accountant's software: the same as
// CSV but separated by semicolons and with a decimal comma.
func CSVCzech(t Table, currency string) []byte { return writeCSV(t, currency, ';', ",") }

func writeCSV(t Table, currency string, sep rune, point string) []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.Comma = sep
	w.UseCRLF = true
	head := make([]string, len(t.Columns))
	for i, col := range t.Columns {
		head[i] = guard(col.Label)
		if head[i] == "" {
			head[i] = col.Key
		}
		if col.Kind == ColMoney {
			cur := col.Currency
			if cur == "" {
				cur = currency
			}
			if cur != "" {
				head[i] += " (" + cur + ")"
			}
		}
	}
	_ = w.Write(head)
	for _, row := range t.Rows {
		rec := make([]string, len(t.Columns))
		for i, col := range t.Columns {
			cell := row.Cells[col.Key]
			if cell.N == nil {
				rec[i] = guard(cell.T)
				continue
			}
			var s string
			switch col.Kind {
			case ColMoney:
				s = cell.N.Fixed(2)
			case ColInt:
				s = cell.N.Fixed(0)
			default:
				s = cell.N.String()
			}
			if point != "." {
				s = strings.Replace(s, ".", point, 1)
			}
			rec[i] = s
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return b.Bytes()
}

// guard defuses text a spreadsheet would read as a formula.
func guard(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}
