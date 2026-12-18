package fin

import (
	"sort"
	"strings"
	"testing"
)

func closeDataset() *Dataset {
	return &Dataset{
		Settings:   Settings{HistoryFrom: "2026-01"},
		Categories: DefaultCategories(),
		Accounts: []Account{
			{ID: "czk", EntityID: "sro", Name: "Example Bank CZK", Currency: "CZK", OpeningDate: "2026-01-01", Opening: D(10000)},
			{ID: "eur", EntityID: "sro", Name: "Example Bank EUR", Currency: "EUR", OpeningDate: "2026-01-01", Opening: D(500)},
			{ID: "later", EntityID: "sro", Name: "Opened in May", Currency: "CZK", OpeningDate: "2026-05-01"},
			{ID: "usd", EntityID: "inc", Name: "Inc USD", Currency: "USD"},
		},
		Imports: []Import{
			{ID: "im1", AccountID: "czk", EntityID: "sro", Status: ImportAccepted, HasBalances: true, To: "2026-02-28", Closing: D(8000), At: "2026-03-01T10:00:00Z"},
			{ID: "im0", AccountID: "czk", EntityID: "sro", Status: ImportAccepted, HasBalances: true, To: "2026-02-28", Closing: D(1), At: "2026-03-01T09:00:00Z"},
			{ID: "imr", AccountID: "eur", EntityID: "sro", Status: ImportRejected, HasBalances: true, To: "2026-02-28", Closing: D(450)},
		},
		Txns: []Txn{
			{ID: "j1", EntityID: "sro", AccountID: "czk", Date: "2026-01-15", Amount: D(-1000), Status: TxnConfirmed},
			{ID: "f1", EntityID: "sro", AccountID: "czk", Date: "2026-02-03", Amount: D(-1000), EntityAmount: D(-1000), Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-1000), Category: "saas"}}},
			{ID: "f2", EntityID: "sro", AccountID: "eur", Date: "2026-02-10", Amount: D(-30), EntityAmount: D(-750), Status: TxnSuggested,
				Splits: []Split{{Amount: D(-30), Category: "travel"}}},
			{ID: "f3", EntityID: "sro", AccountID: "czk", Date: "2026-02-11", Amount: D(-5000), EntityAmount: D(-5000), Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-5000), Category: CatInternalTransfer}}},
			{ID: "f4", EntityID: "sro", AccountID: "czk", Date: "2026-02-12", Amount: D(5000), EntityAmount: D(5000), Status: TxnConfirmed},
			{ID: "m1", EntityID: "sro", AccountID: "czk", Date: "2026-03-01", Amount: D(-1), Status: TxnNew},
			{ID: "x1", EntityID: "inc", AccountID: "usd", Date: "2026-02-01", Amount: D(-1), Status: TxnNew},
		},
		Closes: []Close{{EntityID: "sro", Month: "2026-01"}},
		Rates: []Rate{
			{Date: "2026-02-27", Base: "EUR", Quote: "CZK", Rate: D(25), Source: RateCNB},
			{Date: "2026-02-27", Base: "USD", Quote: "CZK", Rate: D(20), Source: RateCNB},
		},
	}
}

func problemKinds(st CloseStatus) string {
	var ks []string
	for _, p := range st.Problems {
		k := p.Kind
		if p.AccountID != "" {
			k += ":" + p.AccountID
		}
		if !p.Blocking {
			k += "(warn)"
		}
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, " ")
}

func TestCloseCheck(t *testing.T) {
	sro := Entity{ID: "sro", Name: "Northwind s.r.o.", Currency: "CZK", RateSource: RateCNB, DocThreshold: D(900)}
	cases := []struct {
		name      string
		mod       func(d *Dataset)
		month     string
		overrides map[string]Dec
		ready     bool
		kinds     string
	}{
		{"February: one unconfirmed, EUR has no statement, a missing document", func(d *Dataset) {}, "2026-02", nil, false,
			"missing_document:czk(warn) no_statement:eur unconfirmed:eur"},
		{"February ready once confirmed and the EUR balance typed in", func(d *Dataset) { d.Txns[2].Status = TxnConfirmed }, "2026-02",
			map[string]Dec{"eur": D(470)}, true, "missing_document:czk(warn)"},
		{"balance mismatch", func(d *Dataset) { d.Txns[2].Status = TxnConfirmed }, "2026-02",
			map[string]Dec{"eur": D(400)}, false, "balance_mismatch:eur missing_document:czk(warn)"},
		{"a document clears the warning", func(d *Dataset) { d.Txns[2].Status = TxnConfirmed; d.Txns[1].DocIDs = []string{"doc1"} }, "2026-02",
			map[string]Dec{"eur": D(470)}, true, ""},
		{"March needs February closed", func(d *Dataset) {}, "2026-03", map[string]Dec{"czk": D(7999), "eur": D(470)}, false,
			"previous_open unconfirmed:czk"},
		{"before history", func(d *Dataset) {}, "2025-12", map[string]Dec{"czk": D(10000), "eur": D(500)}, false, "before_history"},
		{"first month needs no previous close", func(d *Dataset) { d.Closes = nil }, "2026-01", map[string]Dec{"czk": D(9000), "eur": D(500)}, true, ""},
		{"already closed", func(d *Dataset) {}, "2026-01", map[string]Dec{"czk": D(9000), "eur": D(500)}, false, "already_closed"},
		{"reopened January closes again", func(d *Dataset) { d.Closes[0].Open = true }, "2026-01", map[string]Dec{"czk": D(9000), "eur": D(500)}, true, ""},
	}
	for _, c := range cases {
		d := closeDataset()
		c.mod(d)
		st := CloseCheck(sro, c.month, d, c.overrides)
		if st.Ready != c.ready || problemKinds(st) != c.kinds {
			t.Errorf("%s: ready %v [%s], want %v [%s]", c.name, st.Ready, problemKinds(st), c.ready, c.kinds)
		}
	}
	// Balances: the latest accepted import wins; the account opened later is left out.
	d := closeDataset()
	st := CloseCheck(sro, "2026-02", d, nil)
	if len(st.Balances) != 2 {
		t.Fatalf("balances %+v", st.Balances)
	}
	b := st.Balances[0]
	if b.AccountID != "czk" || b.Statement != D(8000) || b.Computed != D(8000) || b.EntityAmount != D(8000) || b.USD != D(400) {
		t.Errorf("czk balance %+v", b)
	}
	if e := st.Balances[1]; e.AccountID != "eur" || e.Computed != D(470) || e.EntityAmount != D(11750) {
		t.Errorf("eur balance %+v", e)
	}
	if st.Unconfirmed != 1 || st.EntityID != "sro" || st.Month != "2026-02" {
		t.Errorf("status %+v", st)
	}
}

func TestLocks(t *testing.T) {
	closes := []Close{
		{EntityID: "sro", Month: "2026-01"},
		{EntityID: "sro", Month: "2026-02", Open: true},
		{EntityID: "inc", Month: "2026-03"},
	}
	cases := []struct {
		entity, date string
		want         bool
	}{
		{"sro", "2026-01-31", true},
		{"sro", "2026-02-01", false},
		{"sro", "2026-03-01", false},
		{"inc", "2026-03-15", true},
		{"inc", "2026-01-15", false},
	}
	for _, c := range cases {
		if got := LockedFor(closes, c.entity, c.date); got != c.want {
			t.Errorf("%s %s: got %v", c.entity, c.date, got)
		}
	}
	if !IsClosed(closes, "sro", "2026-01") || IsClosed(closes, "sro", "2026-02") {
		t.Error("IsClosed")
	}
}
