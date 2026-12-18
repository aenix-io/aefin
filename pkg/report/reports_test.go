package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aenix-io/aefin/pkg/fin"
)

func kpi(t *testing.T, r Report, id string) KPI {
	t.Helper()
	for _, k := range r.KPIs {
		if k.ID == id {
			return k
		}
	}
	t.Fatalf("%s: no KPI %s", r.ID, id)
	return KPI{}
}

func table(t *testing.T, r Report, id string) Table {
	t.Helper()
	for _, x := range r.Tables {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("%s: no table %s", r.ID, id)
	return Table{}
}

func hasTable(r Report, id string) bool {
	for _, x := range r.Tables {
		if x.ID == id {
			return true
		}
	}
	return false
}

func cell(t *testing.T, tb Table, row, col string) Cell {
	t.Helper()
	for _, r := range tb.Rows {
		if r.Key == row {
			return r.Cells[col]
		}
	}
	t.Fatalf("table %s: no row %s", tb.ID, row)
	return Cell{}
}

func num(t *testing.T, tb Table, row, col string) fin.Dec {
	t.Helper()
	c := cell(t, tb, row, col)
	if c.N == nil {
		t.Fatalf("table %s row %s col %s: no number", tb.ID, row, col)
	}
	return *c.N
}

func eq(t *testing.T, what string, got fin.Dec, want string) {
	t.Helper()
	if got != fin.MustDec(want) {
		t.Errorf("%s = %s, want %s", what, got, want)
	}
}

func TestMonthlyPack(t *testing.T) {
	r := MonthlyPack(fixture(), Options{Today: fixtureToday, To: "2026-11"})
	if r.Currency != "USD" {
		t.Fatalf("currency %s", r.Currency)
	}
	// Cash on 2026-11-30: the opening 566500 (500000 + 1000000 CZK/20 +
	// 10000 EUR + 5000 EUR at 1.1) minus 13 months × 23570 net burn,
	// + 12000 Fabrikam + 20000 Contoso − 2500 contractor − 550 unpaired
	// intercompany − 7000 net paid for bitcoin + 0.15 BTC at 62000 (9300).
	eq(t, "cash", kpi(t, r, "cash").Value, "291340")
	// Inc: 500000 − 13 × 34000 + 12000 + 20000 − 2500 − 7000 + 9300.
	eq(t, "cash inc", kpi(t, r, "cash_inc").Value, "89800")
	eq(t, "gross burn", kpi(t, r, "gross_burn").Value, "36870")
	eq(t, "net burn", kpi(t, r, "net_burn").Value, "23570")
	// Trailing 3 months: September 23570, October 24120 (the unpaired
	// 550), November 23570 → 23753.33333333.
	eq(t, "runway", kpi(t, r, "runway").Value, fin.D(291340).Div(fin.MustDec("23753.33333333")).String())
	if k := kpi(t, r, "runway_plan"); k.Missing == "" {
		t.Errorf("runway at plan: the budget ends in 2027 before the cash does, want Missing, got %s", k.Value)
	}
	// ARR: Northwind 10000 + Fabrikam's annual 12000 / 12 → 11000 × 12.
	eq(t, "arr", kpi(t, r, "arr").Value, "132000")
	eq(t, "revenue", kpi(t, r, "revenue").Value, "13300")
	st := table(t, r, "revenue_by_stream")
	eq(t, "subscription", num(t, st, "subscription", "revenue"), "10000")
	eq(t, "services", num(t, st, "services", "revenue"), "3300")
	// Only Globex's 5000 is open on 2026-11-30, 91 days past due.
	eq(t, "ar", kpi(t, r, "ar_total").Value, "5000")
	eq(t, "ar overdue", kpi(t, r, "ar_overdue").Value, "5000")
	eq(t, "aging 90+", num(t, table(t, r, "ar_aging"), "90+", "amount"), "5000")
	// alice, bob, dave, carol, erin, frank.
	eq(t, "headcount", kpi(t, r, "headcount").Value, "6")
	eq(t, "team debt", kpi(t, r, "team_debt").Value, "0")
	pf := table(t, r, "plan_fact")
	// opex in November: plan inc 15000+1200+6000 + s.r.o. 230000 CZK
	// (11500) = −33700; fact 24000+6000+1000+2500+220+10+40 = −33770.
	eq(t, "opex plan", num(t, pf, "opex", "plan"), "-33700")
	eq(t, "opex fact", num(t, pf, "opex", "fact"), "-33770")
	if len(r.Series) != 4 || len(r.Series[0].Points) != 12 {
		t.Fatalf("series: %d", len(r.Series))
	}
}

func TestMonthlyPackTeamDebtAndPlanRunway(t *testing.T) {
	d := fixture()
	// In December bob's salary (due 12-01) is not paid.
	r := MonthlyPack(d, Options{Today: fixtureToday, To: "2026-12", Admin: true})
	eq(t, "team debt", kpi(t, r, "team_debt").Value, "7000")
	eq(t, "bob", num(t, table(t, r, "team_debt"), "bob", "debt"), "7000")
	nonAdmin := MonthlyPack(d, Options{Today: fixtureToday, To: "2026-12"})
	if len(table(t, nonAdmin, "team_debt").Rows) != 1 {
		t.Fatal("non-admins see only the team debt's total")
	}

	// With 280000 less at the start the cash on 2026-11-30 is 11340; the
	// plan burns 24700 in December (inc 13200 + s.r.o. 11500), so the
	// cash lasts 11340 / 24700 of a month.
	d.Accounts[0].Opening = fin.D(220000)
	r = MonthlyPack(d, Options{Today: fixtureToday, To: "2026-11"})
	k := kpi(t, r, "runway_plan")
	if k.Missing != "" {
		t.Fatal(k.Missing)
	}
	eq(t, "runway at plan", k.Value, fin.D(11340).Div(fin.D(24700)).String())
	if !strings.Contains(k.Hint, "2026-12") {
		t.Errorf("hint %q", k.Hint)
	}
}

func TestPnLGroupEliminatesIntercompany(t *testing.T) {
	r := PnL(fixture(), Options{Today: fixtureToday, From: "2026-03", To: "2026-03"})
	tb := table(t, r, "pnl")
	m := "2026-03"
	// Northwind 10000 + 3000 EUR; the s.r.o.'s 19990 is eliminated.
	eq(t, "revenue", num(t, tb, "income", m), "13300")
	eq(t, "cogs", num(t, tb, "cogs", m), "-3100")
	eq(t, "gross margin", num(t, tb, "gross_margin", m), "10200")
	eq(t, "transfer fee", num(t, tb, "expense/bank-fees", m), "-10")
	eq(t, "FX on the exchange", num(t, tb, "expense/fx-loss", m), "-40")
	eq(t, "opex", num(t, tb, "expense", m), "-33770")
	eq(t, "net", num(t, tb, "net_result", m), "-23570")
	eq(t, "eliminated revenue", num(t, tb, "eliminated_income", m), "19990")
	eq(t, "eliminated expense", num(t, tb, "eliminated_expense", m), "-20000")
	for _, row := range tb.Rows {
		if strings.Contains(row.Key, "fx-exchange") || strings.Contains(row.Key, "intercompany") || strings.Contains(row.Key, "crypto") {
			t.Errorf("transfer line %s in the P&L", row.Key)
		}
	}
}

func TestPnLEntity(t *testing.T) {
	r := PnL(fixture(), Options{Entity: "sro", Today: fixtureToday, From: "2026-03", To: "2026-03"})
	if r.Currency != "CZK" {
		t.Fatalf("currency %s", r.Currency)
	}
	tb := table(t, r, "pnl")
	// The intercompany service is the s.r.o.'s revenue: 19990 USD × 20.
	eq(t, "revenue", num(t, tb, "income", "2026-03"), "399800")
	// 399800 − 22000 hosting − 180000 payroll − 50000 rent − 800 FX (40
	// USD at the exchange's 20).
	eq(t, "net", num(t, tb, "net_result", "2026-03"), "147000")
	if hasRow(tb, "eliminated_income") {
		t.Error("an entity's P&L eliminates nothing")
	}
	inc := PnL(fixture(), Options{Entity: "inc", Today: fixtureToday, From: "2026-03", To: "2026-03"})
	eq(t, "inc intercompany expense", num(t, table(t, inc, "pnl"), "expense", "2026-03"), "-42010")
}

func hasRow(tb Table, key string) bool {
	for _, r := range tb.Rows {
		if r.Key == key {
			return true
		}
	}
	return false
}

func TestPnLCashVersusAccrual(t *testing.T) {
	d := fixture()
	cash := table(t, PnL(d, Options{Today: fixtureToday, From: "2026-01", To: "2026-12"}), "pnl")
	acc := table(t, PnL(d, Options{Today: fixtureToday, From: "2026-01", To: "2026-12", Basis: BasisAccrual}), "pnl")
	// January on cash: Northwind 10000 + Fabrikam's annual 12000 + 3300.
	eq(t, "cash January", num(t, cash, "income", "2026-01"), "25300")
	// On accrual Fabrikam's 12000 spreads by days: January 31/365.
	eq(t, "accrual January", num(t, acc, "income", "2026-01"), "14319.17808219")
	eq(t, "accrual Fabrikam January", num(t, acc, "income/rev-subscription", "2026-01"), "11019.17808219")
	// Over the year the subscription line holds the whole prepayment and
	// December's unpaid Northwind invoice on accrual (132000), but only
	// what was paid on cash (11 × 10000 + 12000).
	eq(t, "accrual subscriptions 2026", num(t, acc, "income/rev-subscription", "total"), "132000")
	eq(t, "cash subscriptions 2026", num(t, cash, "income/rev-subscription", "total"), "122000")
	// Contoso's services: invoiced in March (accrual), paid in April (cash).
	eq(t, "accrual services March", num(t, acc, "income/rev-services", "2026-03"), "23300")
	eq(t, "cash services April", num(t, cash, "income/rev-services", "2026-04"), "23300")
	// Crypto on accrual: June remeasurement 11000 − 10000; September sale
	// 3000 − 2500 cost and remeasurement 9300 − (11000 − 2750).
	eq(t, "crypto June", num(t, acc, "other", "2026-06"), "1000")
	eq(t, "crypto September", num(t, acc, "other", "2026-09"), "1550")
	if hasRow(cash, "other/_crypto_realised") {
		t.Error("crypto gains are not cash")
	}
}

func TestPlanFact(t *testing.T) {
	d := fixture()
	r := PlanFact(d, Options{Entity: "inc", Today: fixtureToday, From: "2026-02", To: "2026-03"})
	tb := table(t, r, "plan_fact")
	eq(t, "saas plan", num(t, tb, "saas", "2026-03/plan"), "-1200")
	eq(t, "saas fact", num(t, tb, "saas", "2026-03/fact"), "-1000")
	eq(t, "saas variance", num(t, tb, "saas", "2026-03/var"), "200")
	eq(t, "saas variance %", num(t, tb, "saas", "2026-03/var_pct"), "0.16666667")
	// YTD January to March.
	eq(t, "saas YTD plan", num(t, tb, "saas", "ytd/plan"), "-3600")
	// The opex subtotal: payroll, contractors, SaaS (no rent at the Inc);
	// March fact 15000 + 6000 + 1000 + 10 fee.
	eq(t, "opex fact", num(t, tb, "opex", "2026-03/fact"), "-22010")
	dr := cell(t, tb, "saas", "2026-03/fact").Drill
	for _, want := range []string{"category=saas", "month=2026-03", "entity=inc"} {
		if !strings.Contains(dr, want) {
			t.Errorf("drill %q lacks %s", dr, want)
		}
	}
	rev := PlanFact(d, Options{Entity: "inc", Today: fixtureToday, From: "2026-03", To: "2026-03", Version: "revised"})
	eq(t, "revised payroll plan", num(t, table(t, rev, "plan_fact"), "payroll", "2026-03/plan"), "-16000")
}

func TestPeopleHidesSalaries(t *testing.T) {
	d := fixture()
	o := Options{Today: fixtureToday, From: "2026-03", To: "2026-03"}
	r := People(d, o)
	if hasTable(r, "persons") || hasTable(r, "detail") {
		t.Fatal("non-admins must not see amounts per person")
	}
	teams := table(t, r, "teams")
	// eng: alice 8000 + bob 7000 + dave 5000 + erin 3000 + frank 2800 +
	// SaaS 600; sales: carol 4000 + SaaS 400; the intermediary kept 200.
	eq(t, "eng", num(t, teams, "eng", "2026-03"), "26400")
	eq(t, "sales", num(t, teams, "sales", "2026-03"), "4400")
	eq(t, "intermediary", num(t, teams, "_intermediary", "2026-03"), "200")
	eq(t, "headcount", kpi(t, r, "headcount").Value, "6")

	o.Admin = true
	a := People(d, o)
	p := table(t, a, "persons")
	// The chain puts 3000 on erin (not the 6000 the split names) and 2800
	// on frank.
	eq(t, "erin", num(t, p, "erin", "2026-03"), "3000")
	eq(t, "frank", num(t, p, "frank", "2026-03"), "2800")
	eq(t, "alice", num(t, p, "alice", "2026-03"), "8000")
	eq(t, "chain channel", num(t, table(t, a, "channels"), "chain", "2026-03"), "6000")
}

func TestCustomers(t *testing.T) {
	r := Customers(fixture(), Options{Today: fixtureToday, To: "2026-11"})
	tb := table(t, r, "customers")
	// Trailing 12 months 2025-12..2026-11: Northwind 12 × 10000, Contoso
	// 20000 + 12 × 3300, Fabrikam 12000.
	eq(t, "northwind", num(t, tb, "northwind", "revenue_12m"), "120000")
	eq(t, "contoso", num(t, tb, "contoso", "revenue_12m"), "59600")
	eq(t, "fabrikam", num(t, tb, "fabrikam", "revenue_12m"), "12000")
	eq(t, "top 1", kpi(t, r, "top1_share").Value, fin.D(120000).Div(fin.D(191600)).String())
	eq(t, "top 5", kpi(t, r, "top5_share").Value, "1")
	// Northwind's hosting carries its dimension: 500 a month.
	eq(t, "northwind margin", num(t, tb, "northwind", "margin"), "114000")
	eq(t, "northwind days to pay", num(t, tb, "northwind", "dso"), "14")
	eq(t, "contoso days to pay", num(t, tb, "contoso", "dso"), "41")
	eq(t, "globex open", num(t, tb, "globex", "open"), "5000")
	if cell(t, tb, "northwind", "crm_company").T != "crm-101" || cell(t, tb, "fabrikam", "crm_company").T != "crm-103" {
		t.Error("CRM company ids")
	}
}

func TestInvestor(t *testing.T) {
	r := Investor(fixture(), Options{Today: fixtureToday, From: "2026-01", To: "2026-11"})
	tb := table(t, r, "mrr")
	// January: Fabrikam's annual support is new MRR of 1000.
	eq(t, "January new", num(t, tb, "2026-01", "new"), "1000")
	eq(t, "January end", num(t, tb, "2026-01", "end"), "11000")
	eq(t, "MRR", kpi(t, r, "mrr").Value, "11000")
	// Over 12 months Northwind kept its 10000.
	eq(t, "NRR", kpi(t, r, "nrr").Value, "1")
	eq(t, "GRR", kpi(t, r, "grr").Value, "1")
	// Net new ARR 2026-01..11 is 12000; net burn: 11 × 23570 + 550 +
	// 2500 − 12000 − 20000.
	eq(t, "net new ARR", kpi(t, r, "net_new_arr").Value, "12000")
	eq(t, "burn multiple", kpi(t, r, "burn_multiple").Value, fin.D(11*23570+550+2500-12000-20000).Div(fin.D(12000)).String())
	gm := table(t, r, "gross_margin")
	// Subscription January–November: 11 × 10000 + 12000 revenue, hosting
	// 11 × 2000.
	eq(t, "subscription margin", num(t, gm, "subscription", "margin"), "100000")
	eq(t, "revenue per employee", kpi(t, r, "revenue_per_employee").Value, fin.D(191600).MulRat(1, 6).String())
}

func TestCashFlow(t *testing.T) {
	r := CashFlow(fixture(), Options{Today: fixtureToday, From: "2026-03", To: "2026-03"})
	tb := table(t, r, "cash_flow")
	m := "2026-03"
	eq(t, "operating in", num(t, tb, "operating_in", m), "13300")
	eq(t, "operating out", num(t, tb, "operating_out", m), "-36820")
	// Intercompany −20000 + 19990, exchange −19990 + 399000 CZK (19950).
	eq(t, "internal", num(t, tb, "internal", m), "-50")
	eq(t, "fx effect", num(t, tb, "fx_effect", m), "0")
	eq(t, "change", num(t, tb, "closing", m)-num(t, tb, "opening", m), "-23570")
}

func TestForecast13W(t *testing.T) {
	r := Forecast13W(fixture(), Options{Today: fixtureToday})
	tb := table(t, r, "forecast_13w")
	eq(t, "opening", kpi(t, r, "opening").Value, "270820")
	// Week 1 (12-18..12-24): the overdue Northwind December invoice and
	// Globex's, 15000; the Inc's hosting and SaaS budget (3200 a month,
	// no recurring item) for 7 of December's 31 days, line by line.
	eq(t, "week 1 receipts", num(t, tb, "receipts", "w1"), "15000")
	eq(t, "week 1 budget", num(t, tb, "budget", "w1"), (fin.D(-2000).MulRat(7, 31) + fin.D(-1200).MulRat(7, 31)).String())
	// Week 2 (12-25..12-31): erin's 3000 and the cloud invoice due 12-31.
	eq(t, "week 2 recurring", num(t, tb, "recurring_out", "w2"), "-3000")
	eq(t, "week 2 payables", num(t, tb, "payables", "w2"), "-2000")
	// Week 3 (01-01..01-07): alice 8000, bob 7000, dave 5000, carol 4000
	// and rent 2500.
	eq(t, "week 3 recurring", num(t, tb, "recurring_out", "w3"), "-26500")
	// Week 5 (01-15..01-21): Northwind's January (no invoice yet) and half
	// of Globex's 4000 deal.
	eq(t, "week 5 contracts", num(t, tb, "contracts", "w5"), "12000")
	if len(r.Notes) == 0 || !strings.Contains(r.Notes[0], "overdue") {
		t.Errorf("notes %v", r.Notes)
	}
	if len(r.Series[0].Points) != 13 {
		t.Fatal("13 weeks")
	}
	m := table(t, Forecast12M(fixture(), Options{Today: fixtureToday}), "forecast_12m")
	eq(t, "December budget", num(t, m, "budget", "2026-12"), (fin.D(-2000).MulRat(14, 31) + fin.D(-1200).MulRat(14, 31)).String())
	eq(t, "December receipts", num(t, m, "receipts", "2026-12"), "15000")
}

func TestRunway(t *testing.T) {
	r := Runway(fixture(), Options{Today: fixtureToday, From: "2026-01", To: "2026-11"})
	k := kpi(t, r, "cash_out")
	if k.Hint != "2027-11" {
		t.Errorf("cash out %q", k.Hint)
	}
	eq(t, "avg3", num(t, table(t, r, "burn"), "2026-11", "avg3"), "23753.33333333")
}

func TestIntercompany(t *testing.T) {
	r := Intercompany(fixture(), Options{Today: fixtureToday, From: "2026-01", To: "2026-11"})
	eq(t, "pairs", kpi(t, r, "pairs").Value, "11")
	eq(t, "lost", kpi(t, r, "difference").Value, "-110")
	mm := table(t, r, "mismatches")
	if len(mm.Rows) != 1 || mm.Rows[0].Key != "osvc-ic-2026-10" {
		t.Fatalf("mismatches %+v", mm.Rows)
	}
	for _, row := range table(t, r, "pairs").Rows {
		if row.Cells["status"].T != "matched" {
			t.Errorf("pair %s: %s", row.Key, row.Cells["status"].T)
		}
	}
}

func TestAccountantExport(t *testing.T) {
	d := fixture()
	d.Txns[len(d.Txns)-1].DocIDs = nil
	r := AccountantExport(d, Options{Entity: "sro", Today: fixtureToday, From: "2026-03", To: "2026-03"})
	tb := table(t, r, "lines")
	// payroll 2 splits, rent, hosting, intercompany, two exchange legs.
	if len(tb.Rows) != 7 {
		t.Fatalf("%d rows", len(tb.Rows))
	}
	rent := "sro-rent-2026-03/0"
	if cell(t, tb, rent, "account").T != "518" || cell(t, tb, rent, "bank_account").T != "221001" || cell(t, tb, rent, "missing_document").T != "yes" {
		t.Errorf("rent row %+v", cell(t, tb, rent, "account"))
	}
	if cell(t, tb, rent, "reg_id").T != "11223344" || cell(t, tb, rent, "vat_id").T != "CZ11223344" {
		t.Error("IČO/DIČ")
	}
	if cell(t, tb, "sro-pay-2026-03/0", "account").T != "521" || cell(t, tb, "sro-xi-2026-03/0", "missing_document").T != "" {
		t.Error("payroll account or transfer flagged")
	}
	eq(t, "hosting in CZK", num(t, tb, "sro-host-2026-03/0", "entity_amount"), "-22000")
	g := AccountantExport(d, Options{Today: fixtureToday, From: "2026-05", To: "2026-05"})
	eq(t, "1099", num(t, table(t, g, "1099"), "inc/cp-acme", "paid"), "2500")
}

func TestCSV(t *testing.T) {
	v := fin.MustDec("-1234.5")
	pctV := fin.MustDec("0.25")
	tb := Table{Columns: []Column{text("name", "Name"), money("amount", "Amount"), {Key: "share", Label: "Share", Kind: ColPct}},
		Rows: []Row{
			{Cells: map[string]Cell{"name": Text("=HYPERLINK(\"x\")"), "amount": Num(v), "share": Num(pctV)}},
			{Cells: map[string]Cell{"name": Text("-minus"), "amount": Num(fin.D(5))}},
			{Cells: map[string]Cell{"name": Text("@cmd")}},
			{Cells: map[string]Cell{"name": Text("Příliš; \"žluťoučký\"")}},
		}}
	out := CSV(tb, "USD")
	if !bytes.HasPrefix(out, []byte("\ufeff")) {
		t.Fatal("no BOM")
	}
	want := "\ufeffName,Amount (USD),Share\r\n" +
		"\"'=HYPERLINK(\"\"x\"\")\",-1234.50,0.25\r\n" +
		"'-minus,5.00,\r\n" +
		"'@cmd,,\r\n" +
		"\"Příliš; \"\"žluťoučký\"\"\",,\r\n"
	if string(out) != want {
		t.Fatalf("CSV:\n%q\nwant\n%q", out, want)
	}
	cz := string(CSVCzech(tb, "CZK"))
	if !strings.Contains(cz, "Name;Amount (CZK);Share") || !strings.Contains(cz, "\"'=HYPERLINK(\"\"x\"\")\";-1234,50;0,25") {
		t.Fatalf("Czech CSV:\n%s", cz)
	}
	if !strings.Contains(cz, "\"Příliš; \"\"žluťoučký\"\"\"") {
		t.Fatal("a semicolon in a Czech cell must be quoted")
	}
}

func TestHome(t *testing.T) {
	r := Home(fixture(), Options{Today: fixtureToday})
	eq(t, "cash", kpi(t, r, "cash").Value, "270820")
	// December so far: inc 8000 + 2000 + 1000, s.r.o. 9000 + 2500 + 1100,
	// travel 220, minus 3300 income.
	eq(t, "burn this month", kpi(t, r, "burn_month").Value, "20520")
	eq(t, "overdue", kpi(t, r, "ar_overdue").Value, "15000")
	eq(t, "review", kpi(t, r, "review").Value, "2")
	eq(t, "statements missing", kpi(t, r, "statements_missing").Value, "1")
	cl := table(t, r, "closes")
	if cell(t, cl, "inc", "next_close").T != "2026-11" || cell(t, cl, "inc", "ready").T != "yes" {
		t.Errorf("inc close %+v", cell(t, cl, "inc", "ready"))
	}
	if cell(t, cl, "sro", "next_close").T != "2026-10" || cell(t, cl, "osvc", "next_close").T != "2025-11" {
		t.Error("next closes")
	}
	eq(t, "s.r.o. review", num(t, cl, "sro", "review"), "1")
	if cell(t, table(t, r, "statements"), "sro-eur", "last_month").T != "no" {
		t.Error("sro-eur lacks November")
	}
	if len(table(t, r, "plan_fact").Rows) == 0 {
		t.Error("plan and fact")
	}
}

func TestInvestorUpdate(t *testing.T) {
	md := InvestorUpdate(fixture(), Options{Today: fixtureToday, To: "2026-11"})
	for _, want := range []string{"# Investor update, November 2026", "## Metrics", "USD 291,340", "USD 23,570 net",
		"ARR: USD 132,000", "## Highlights\n\n_to write_", "## Lowlights", "## Asks", "## Team", "Headcount: 6"} {
		if !strings.Contains(md, want) {
			t.Errorf("update lacks %q:\n%s", want, md)
		}
	}
}

func TestOptionsResolve(t *testing.T) {
	d := fixture()
	o := Options{Entity: "sro"}.Resolve(d)
	if o.Today != fixtureToday || o.To != "2026-12" || o.From != "2026-01" || o.Currency != "CZK" || o.Basis != BasisCash {
		t.Fatalf("%+v", o)
	}
	if v := (Options{Params: map[string]string{"version": "revised"}}).Resolve(d).Version; v != "revised" {
		t.Fatal(v)
	}
}
