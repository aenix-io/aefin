package fin

import (
	"reflect"
	"testing"
)

func TestSpread(t *testing.T) {
	cases := []struct {
		name     string
		amount   string
		from, to string
		want     []MonthAmount
	}{
		{"one month", "100", "2026-03-01", "2026-03-31", []MonthAmount{{"2026-03", MustDec("100")}}},
		// 12000 over 365 days: January 31/365 × 12000 = 1019.17808219,
		// February 28/365 × 12000 = 920.54794521; December takes the rest.
		{"annual", "12000", "2026-01-01", "2026-12-31", nil},
		// 10 days: 2 in January (30, 31), 8 in February.
		{"two months", "1000", "2026-01-30", "2026-02-08", []MonthAmount{{"2026-01", MustDec("200")}, {"2026-02", MustDec("800")}}},
		{"no end", "50", "2026-05-10", "", []MonthAmount{{"2026-05", MustDec("50")}}},
		{"reversed", "50", "2026-05-10", "2026-04-01", []MonthAmount{{"2026-05", MustDec("50")}}},
		// 30 days: 1 in January, 28 in February, 1 in March.
		{"remainder", "100", "2026-01-31", "2026-03-01", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Spread(MustDec(c.amount), c.from, c.to)
			var sum Dec
			for _, g := range got {
				sum += g.Amount
			}
			if sum != MustDec(c.amount) {
				t.Fatalf("parts sum to %s, want %s", sum, c.amount)
			}
			if c.want != nil && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	annual := Spread(D(12000), "2026-01-01", "2026-12-31")
	if len(annual) != 12 || annual[0].Amount != MustDec("1019.17808219") || annual[1].Amount != MustDec("920.54794521") {
		t.Fatalf("annual spread: %v", annual)
	}
	odd := Spread(D(100), "2026-01-31", "2026-03-01")
	// 100 × 1/30 = 3.33333333, 100 × 28/30 = 93.33333333, March the rest.
	if len(odd) != 3 || odd[0].Amount != MustDec("3.33333333") || odd[1].Amount != MustDec("93.33333333") || odd[2].Amount != MustDec("3.33333334") {
		t.Fatalf("odd spread: %v", odd)
	}
}

func TestRecognize(t *testing.T) {
	if got := Recognize(D(10), "2026-04-17", "", ""); !reflect.DeepEqual(got, []MonthAmount{{"2026-04", D(10)}}) {
		t.Fatalf("no period: %v", got)
	}
	if got := Recognize(D(10), "2026-04-17", "2026-06-01", ""); !reflect.DeepEqual(got, []MonthAmount{{"2026-06", D(10)}}) {
		t.Fatalf("start only: %v", got)
	}
}

func TestDates(t *testing.T) {
	if MonthLast("2026-02") != "2026-02-28" || MonthLast("2028-02") != "2028-02-29" {
		t.Fatal("MonthLast")
	}
	if ShiftMonth("2026-12", 1) != "2027-01" || ShiftMonth("2026-01", -1) != "2025-12" {
		t.Fatal("ShiftMonth")
	}
	if got := MonthList("2025-11", "2026-02"); !reflect.DeepEqual(got, []string{"2025-11", "2025-12", "2026-01", "2026-02"}) {
		t.Fatalf("MonthList %v", got)
	}
	if DayDiff("2026-12-15", "2026-12-18") != 3 || AddDays("2026-12-30", 3) != "2027-01-02" {
		t.Fatal("DayDiff/AddDays")
	}
	for _, c := range []struct {
		from, to string
		n        int
	}{{"2026-01-01", "2026-12-31", 12}, {"2026-01-15", "2027-01-14", 12}, {"2026-03-01", "2026-03-31", 1}, {"2026-01-01", "2026-03-31", 3}, {"", "", 1}} {
		if got := ServiceMonths(c.from, c.to); got != c.n {
			t.Errorf("ServiceMonths(%s, %s) = %d, want %d", c.from, c.to, got, c.n)
		}
	}
	if CheckServicePeriod("2026-02-01", "2026-01-01") == nil || CheckServicePeriod("", "") != nil || CheckServicePeriod("x", "2026-01-01") == nil {
		t.Fatal("CheckServicePeriod")
	}
}

func TestAgingBucket(t *testing.T) {
	for d, want := range map[int]string{-5: "current", 0: "current", 1: "1-30", 30: "1-30", 31: "31-60", 60: "31-60", 61: "61-90", 90: "61-90", 91: "90+"} {
		if got := AgingBucket(d); got != want {
			t.Errorf("AgingBucket(%d) = %s, want %s", d, got, want)
		}
	}
}

func TestInvoiceState(t *testing.T) {
	inv := Invoice{ID: "inv-1", Direction: InvoiceIssued, IssueDate: "2026-03-01", DueDate: "2026-03-15", Total: D(1000), Status: StatusOpen}
	a1 := Allocation{InvoiceID: "inv-1", Amount: D(400), Date: "2026-03-10"}
	a2 := Allocation{InvoiceID: "inv-1", Amount: D(600), At: "2026-04-02T10:00:00Z"}
	other := Allocation{InvoiceID: "inv-2", Amount: D(1000), Date: "2026-03-01"}
	cases := []struct {
		name      string
		inv       Invoice
		allocs    []Allocation
		today     string
		status    string
		paid, out Dec
		days      int
		paidDate  string
	}{
		{"open", inv, []Allocation{other}, "2026-03-05", StatusOpen, 0, D(1000), 0, ""},
		{"partial", inv, []Allocation{a1, other}, "2026-03-12", StatusPartial, D(400), D(600), 0, ""},
		{"overdue and partial", inv, []Allocation{a1}, "2026-03-20", StatusOverdue, D(400), D(600), 5, ""},
		{"paid late, date from At", inv, []Allocation{a2, a1}, "2026-04-30", StatusPaid, D(1000), 0, 0, "2026-04-02"},
		{"later payment not counted yet", inv, []Allocation{a1, a2}, "2026-03-31", StatusOverdue, D(400), D(600), 16, ""},
		{"draft", Invoice{ID: "inv-1", Total: D(1000), Status: StatusDraft, DueDate: "2026-01-01"}, nil, "2026-03-31", StatusDraft, 0, D(1000), 0, ""},
		{"written off", Invoice{ID: "inv-1", Total: D(1000), Status: StatusWrittenOff, DueDate: "2026-01-01"}, []Allocation{a1}, "2026-03-31", StatusWrittenOff, D(400), 0, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, paid, out, days, pd := InvoiceState(c.inv, c.allocs, c.today)
			if st != c.status || paid != c.paid || out != c.out || days != c.days || pd != c.paidDate {
				t.Fatalf("got %s %s %s %d %q, want %s %s %s %d %q", st, paid, out, days, pd, c.status, c.paid, c.out, c.days, c.paidDate)
			}
		})
	}
}

func TestInvoicesByCustomer(t *testing.T) {
	cps := []Counterparty{{ID: "cp-nw", Dims: map[string]string{DimCustomer: "northwind"}}}
	invs := []Invoice{
		{ID: "a", Direction: InvoiceIssued, CounterpartyID: "cp-nw"},
		{ID: "b", Direction: InvoiceIssued, CustomerID: "contoso", CounterpartyID: "cp-nw"},
		{ID: "c", Direction: InvoiceReceived, CounterpartyID: "cp-nw"},
		{ID: "d", Direction: InvoiceIssued},
	}
	got := InvoicesByCustomer(invs, cps, InvoiceIssued)
	if len(got["northwind"]) != 1 || got["northwind"][0].ID != "a" || len(got["contoso"]) != 1 || len(got[""]) != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestPeopleCostsChain(t *testing.T) {
	d := &Dataset{
		Categories: []Category{{ID: "opex", Kind: KindExpense}, {ID: "contractors", Parent: "opex", Payroll: true}, {ID: "rev", Kind: KindIncome}},
		Dims:       []DimKind{{ID: DimPerson, Values: []DimValue{{ID: "erin", TeamID: "eng"}, {ID: "frank", TeamID: "eng"}, {ID: "alice", TeamID: "eng"}}}},
		Accounts:   []Account{{ID: "bank", Kind: AccountBank}, {ID: "wallet", Kind: AccountWallet}},
		Txns: []Txn{
			// The chain's source: 6000 paid to an intermediary, the split
			// wrongly names erin; the chain puts 3000 on erin, 2800 on frank
			// and the 200 kept on the intermediary, and nothing more on erin.
			{ID: "t1", EntityID: "inc", AccountID: "bank", Date: "2026-03-25", Amount: D(-6000), USDAmount: D(-6000),
				Splits: []Split{{Amount: D(-6000), Category: "contractors", Dims: map[string]string{DimPerson: "erin"}}}},
			{ID: "t2", EntityID: "inc", AccountID: "bank", Date: "2026-03-01", Amount: D(-8000), USDAmount: D(-8000),
				Splits: []Split{{Amount: D(-8000), Category: "contractors", Dims: map[string]string{DimPerson: "alice"}}}},
			{ID: "t3", EntityID: "inc", AccountID: "wallet", Date: "2026-03-02", Amount: MustDec("-0.01"), USDAmount: D(-500),
				Splits: []Split{{Amount: MustDec("-0.01"), Category: "opex", Dims: map[string]string{DimTeam: "eng"}}}},
			{ID: "t4", EntityID: "inc", AccountID: "bank", Date: "2026-03-03", Amount: D(900), USDAmount: D(900),
				Splits: []Split{{Amount: D(900), Category: "rev", Dims: map[string]string{DimPerson: "alice"}}}},
			{ID: "t5", EntityID: "inc", AccountID: "bank", Date: "2026-04-01", Amount: D(-100), USDAmount: D(-100),
				Splits: []Split{{Amount: D(-100), Category: "opex", Dims: map[string]string{DimPerson: "alice"}}}},
		},
		Chains: []Chain{{ID: "ch1", SourceTxns: []string{"t1"}, Intermediary: "cp-x", Links: []ChainLink{
			{PersonID: "erin", Amount: D(3000), Currency: "USDT", USDAmount: D(3000), Date: "2026-03-27"},
			{PersonID: "frank", Amount: D(2800), Currency: "USDT", USDAmount: D(2800), Date: "2026-03-27"},
		}}},
	}
	got := PeopleCosts(d, "2026-03", "2026-03")
	want := map[string]Dec{
		"person/erin/chain":   D(3000),
		"person/frank/chain":  D(2800),
		"intermediary//chain": D(200),
		"person/alice/bank":   D(8000),
		"team//crypto":        D(500),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows %+v, want %d", len(got), got, len(want))
	}
	for _, r := range got {
		k := r.Kind + "/" + r.PersonID + "/" + r.Channel
		if want[k] != r.USD {
			t.Errorf("%s: got %s, want %s", k, r.USD, want[k])
		}
		if r.Month != "2026-03" || len(r.Txns) != 1 {
			t.Errorf("%s: month %s txns %v", k, r.Month, r.Txns)
		}
		if r.Kind == CostPerson && r.TeamID != "eng" {
			t.Errorf("%s: team %q", k, r.TeamID)
		}
	}
}

func TestPeopleCostsLinksAboveSource(t *testing.T) {
	// The links got 1100 in total for a source payment of 1000: the 1000
	// is shared 600:500 → 545.45454545 and the remainder 454.54545455.
	d := &Dataset{
		Categories: []Category{{ID: "c", Kind: KindExpense}},
		Txns:       []Txn{{ID: "t", Date: "2026-01-10", Amount: D(-1000), USDAmount: D(-1000), Splits: []Split{{Amount: D(-1000), Category: "c"}}}},
		Chains:     []Chain{{ID: "ch", SourceTxns: []string{"t"}, Links: []ChainLink{{PersonID: "a", USDAmount: D(600)}, {PersonID: "b", USDAmount: D(500)}}}},
	}
	got := PeopleCosts(d, "", "")
	if len(got) != 2 || got[0].USD != MustDec("545.45454545") || got[1].USD != MustDec("454.54545455") {
		t.Fatalf("got %+v", got)
	}
}

func TestApplyLotsAndRemeasure(t *testing.T) {
	buy1 := Txn{ID: "b1", AccountID: "w", Currency: "BTC", Date: "2026-01-10", Amount: MustDec("0.2"), USDAmount: D(10000)}
	buy2 := Txn{ID: "b2", AccountID: "w", Currency: "BTC", Date: "2026-02-10", Amount: MustDec("0.1"), USDAmount: D(6000)}
	sell := Txn{ID: "s1", AccountID: "w", Currency: "BTC", Date: "2026-04-10", Amount: MustDec("-0.25")}

	lots, err := ApplyLots(nil, buy1, 0)
	if err != nil {
		t.Fatal(err)
	}
	lots, _ = ApplyLots(lots, buy2, 0)
	if _, err := ApplyLots(lots, buy2, 0); err == nil {
		t.Fatal("booking a transaction twice must fail")
	}
	if _, err := ApplyLots(lots, Txn{ID: "s9", AccountID: "w", Currency: "BTC", Date: "2026-04-10", Amount: D(-1)}, D(70000)); err == nil {
		t.Fatal("selling more than held must fail")
	}

	// Remeasure at the end of February at 55000: fair 0.3 × 55000 = 16500,
	// carrying = cost 16000, gain 500.
	v1 := Remeasure(lots, "w", "BTC", "2026-02-28", D(55000), nil)
	if v1.Qty != MustDec("0.3") || v1.FairUSD != D(16500) || v1.CarryingUSD != D(16000) || v1.GainUSD != D(500) {
		t.Fatalf("v1 %+v", v1)
	}

	// Sell 0.25 at 70000 = 17500: all of lot 1 (cost 10000, proceeds
	// 0.2/0.25 × 17500 = 14000, gain 4000) and 0.05 of lot 2 (cost 3000,
	// proceeds 3500, gain 500).
	before := len(lots[1].Disposals)
	sold, err := ApplyLots(lots, sell, D(70000))
	if err != nil {
		t.Fatal(err)
	}
	if len(lots[1].Disposals) != before {
		t.Fatal("ApplyLots changed its input")
	}
	d1, d2 := sold[0].Disposals[0], sold[1].Disposals[0]
	if d1.CostUSD != D(10000) || d1.ProceedsUSD != D(14000) || d1.GainUSD != D(4000) || sold[0].Remaining != 0 {
		t.Fatalf("lot 1 disposal %+v", d1)
	}
	if d2.CostUSD != D(3000) || d2.ProceedsUSD != D(3500) || d2.GainUSD != D(500) || sold[1].Remaining != MustDec("0.05") {
		t.Fatalf("lot 2 disposal %+v", d2)
	}

	// Buy 0.1 more at 5000 in May; remeasure end of May at 60000:
	// held 0.05 + 0.1 = 0.15 → fair 9000. Carrying: last fair 16500, minus
	// 0.25 left at the last price 55000 (13750), plus the new lot's cost
	// 5000 = 7750; gain 1250.
	buy3 := Txn{ID: "b3", AccountID: "w", Currency: "BTC", Date: "2026-05-05", Amount: MustDec("0.1"), USDAmount: D(5000)}
	sold, _ = ApplyLots(sold, buy3, 0)
	v2 := Remeasure(sold, "w", "BTC", "2026-05-31", D(60000), []Valuation{v1, {AccountID: "other", Token: "BTC", Date: "2026-04-30", FairUSD: D(1)}})
	if v2.Qty != MustDec("0.15") || v2.FairUSD != D(9000) || v2.CarryingUSD != D(7750) || v2.GainUSD != D(1250) {
		t.Fatalf("v2 %+v", v2)
	}
	// A valuation of an earlier date sees the holdings of that date.
	v0 := Remeasure(sold, "w", "BTC", "2026-01-31", D(50000), nil)
	if v0.Qty != MustDec("0.2") || v0.CarryingUSD != D(10000) || v0.GainUSD != 0 {
		t.Fatalf("v0 %+v", v0)
	}
}
