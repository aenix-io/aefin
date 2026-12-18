package report

import (
	"sort"

	"github.com/aenix-io/aefin/pkg/fin"
)

// asOf is the last day of month, or Today when that is earlier.
func (c *ctx) asOf(month string) string {
	d := fin.MonthLast(month)
	if c.o.Today != "" && c.o.Today < d {
		return c.o.Today
	}
	return d
}

// cashTable is the cash of each entity in scope at date, in its own
// currency and in the report currency.
func (c *ctx) cashTable(date string) (Table, Dec) {
	t := Table{ID: "cash", Title: "Cash on " + date, Columns: []Column{
		text("entity", "Entity"), text("currency", "Currency"), money("local", "Cash, entity currency"), money("value", "Cash"),
	}}
	var total Dec
	for _, id := range c.entityIDs() {
		e := c.ents[id]
		var local, value Dec
		for _, a := range c.d.Accounts {
			if a.EntityID != id || a.OpeningDate != "" && a.OpeningDate > date {
				continue
			}
			local += c.accountValue(a, date, e.Currency)
			value += c.accountValue(a, date, c.cur)
		}
		total += value
		t.Rows = append(t.Rows, Row{Key: id, Drill: "/accounts?entity=" + id, Cells: map[string]Cell{
			"entity": Text(e.Name), "currency": Text(e.Currency), "local": Num(local), "value": Num(value)}})
	}
	t.Rows = append(t.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"entity": Text("Total"), "value": Num(total)}})
	return t, total
}

// MonthlyPack is the first screen and the basis of the investor letter
// for month To: cash at the month end per entity and in total, gross and
// net burn, runway at the trailing average net burn (Settings.RunwayMonths,
// default 3) and at the budget's planned burn, ARR and its bridge, revenue
// by stream, plan and fact of the top-level categories, receivables in
// total and overdue, headcount (people with a cost in the month) and the
// team debt (recurring people payouts due and not paid), with 12 months of
// cash, burn and revenue as series.
func MonthlyPack(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	month := c.o.To
	prev := fin.ShiftMonth(month, -1)
	asOf := c.asOf(month)
	r := c.report("monthly_pack", "Monthly pack "+month, "month", month)
	last12 := fin.MonthList(fin.ShiftMonth(month, -11), month)

	cashT, cash := c.cashTable(asOf)
	_, cashPrev := c.cashAt(fin.MonthLast(prev), c.cur)
	window := c.runwayWindow(month)
	burnMonths := fin.MonthList(fin.ShiftMonth(month, -(11+window)), month)
	gross, net := c.burnSeries(burnMonths)
	avgNet := trailing(net, month, window)

	r.KPIs = append(r.KPIs, kpiDelta(KPI{ID: "cash", Label: "Cash at month end", Value: cash, Unit: UnitMoney, Drill: "/accounts"}, cash-cashPrev))
	for _, row := range cashT.Rows {
		if row.Kind == RowTotal || !c.group {
			continue
		}
		r.KPIs = append(r.KPIs, KPI{ID: "cash_" + row.Key, Label: "Cash, " + row.Cells["entity"].T, Value: *row.Cells["value"].N, Unit: UnitMoney})
	}
	r.KPIs = append(r.KPIs,
		kpiDelta(KPI{ID: "gross_burn", Label: "Gross burn", Value: gross[month], Unit: UnitMoney, Drill: c.drill("month", month, "cash_class", fin.CashOperating, "direction", "out")}, gross[month]-gross[prev]),
		kpiDelta(KPI{ID: "net_burn", Label: "Net burn", Value: net[month], Unit: UnitMoney, Tone: burnTone(net[month])}, net[month]-net[prev]),
	)
	rw := KPI{ID: "runway", Label: "Runway at current burn", Unit: UnitMonths,
		Hint: "Cash ÷ average net burn of the last " + plural(window, "month", "months")}
	if v, ok := runwayMonths(cash, avgNet); ok {
		rw.Value = v
		rw.Tone = runwayTone(v)
	} else {
		rw.Missing = "The company did not burn cash on average over the last " + plural(window, "month", "months") + "."
	}
	rp := KPI{ID: "runway_plan", Label: "Runway at planned burn", Unit: UnitMonths, Hint: "Cash walked forward with the active budget"}
	if v, outM, ok := c.runwayAtPlan(cash, month); ok {
		rp.Value = v
		rp.Hint += "; runs out in " + outM
		rp.Tone = runwayTone(v)
	} else {
		rp.Missing = planMissing(month, outM)
	}
	r.KPIs = append(r.KPIs, rw, rp)

	// ARR and its bridge.
	mt := c.mrr(fin.ShiftMonth(month, -36), month)
	b := mt.bridgeOf(month)
	arr := b.end.Mul(fin.D(12))
	r.KPIs = append(r.KPIs, kpiDelta(KPI{ID: "arr", Label: "ARR", Value: arr, Unit: UnitMoney, Hint: "MRR × 12: recurring invoice lines and signed contracts"}, (b.end-b.start).Mul(fin.D(12))))
	if c.cur != "USD" {
		usd := c.mrrIn(month, month, "USD").total(month)
		r.KPIs = append(r.KPIs, KPI{ID: "arr_usd", Label: "ARR in USD", Value: usd.Mul(fin.D(12)), Unit: UnitMoney, Currency: "USD", Hint: "Converted at each invoice's issue date"})
	}
	c.noteRenewals()
	r.Tables = append(r.Tables, cashT, arrBridgeTable(b, "ARR bridge "+month))

	// Revenue by stream.
	ps := c.postings(c.o.Basis, fin.ShiftMonth(month, -11), month)
	streams := map[string]Dec{}
	revenue := map[string]Dec{}
	for _, p := range ps {
		if !inPL(p) || p.Kind != fin.KindIncome {
			continue
		}
		revenue[p.Month] += p.Amount
		if p.Month == month {
			streams[p.Dims[fin.DimStream]] += p.Amount
		}
	}
	st := Table{ID: "revenue_by_stream", Title: "Revenue by stream (" + c.o.Basis + " basis)", Columns: []Column{text("stream", "Stream"), money("revenue", "Revenue"), {Key: "share", Label: "Share", Kind: ColPct}}}
	for _, k := range sortedKeys(streams) {
		name := c.dimName(fin.DimStream, k)
		if k == "" {
			name = "Unassigned"
		}
		st.Rows = append(st.Rows, Row{Key: k, Drill: c.drill("month", month, "dim.stream", k, "kind", fin.KindIncome),
			Cells: map[string]Cell{"stream": Text(name), "revenue": Num(streams[k]), "share": numPtr(pct(streams[k], revenue[month]))}})
	}
	st.Rows = append(st.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"stream": Text("Total"), "revenue": Num(revenue[month])}})
	r.KPIs = append(r.KPIs, kpiDelta(KPI{ID: "revenue", Label: "Revenue", Value: revenue[month], Unit: UnitMoney}, revenue[month]-revenue[prev]))
	r.Tables = append(r.Tables, st)

	// Plan and fact of the top-level categories.
	pft := Table{ID: "plan_fact", Title: "Plan and fact " + month, Columns: planFactColumns}
	for _, l := range c.topLevelPlanFact(month) {
		pft.Rows = append(pft.Rows, c.pfRow(l, month))
	}
	r.Tables = append(r.Tables, pft)

	// Receivables.
	ar := c.openInvoices(fin.InvoiceIssued, asOf)
	arTotal, arOverdue, arN := arTotals(ar)
	r.KPIs = append(r.KPIs,
		KPI{ID: "ar_total", Label: "Receivables", Value: arTotal, Unit: UnitMoney, Drill: "/invoices?direction=issued&status=open"},
		KPI{ID: "ar_overdue", Label: "Overdue receivables", Value: arOverdue, Unit: UnitMoney, Hint: plural(arN, "invoice", "invoices"), Tone: warnIf(arOverdue > 0), Drill: "/invoices?direction=issued&status=overdue"},
	)
	r.Tables = append(r.Tables, agingTable(ar))

	// People.
	pcs := fin.PeopleCosts(c.d, prev, month)
	hc := c.headcount(pcs, month)
	hcPrev := c.headcount(pcs, prev)
	r.KPIs = append(r.KPIs, kpiDelta(KPI{ID: "headcount", Label: "Headcount", Value: fin.D(int64(hc)), Unit: UnitCount, Hint: "People with a cost this month"}, fin.D(int64(hc-hcPrev))))
	debt := c.teamDebt(asOf)
	var debtTotal Dec
	dt := Table{ID: "team_debt", Title: "Team debt on " + asOf, Columns: []Column{text("person", "Person"), money("debt", "Due and not paid")}}
	for _, p := range sortedKeys(debt) {
		debtTotal += debt[p]
		if c.o.Admin {
			dt.Rows = append(dt.Rows, Row{Key: p, Drill: c.drill("dim.person", p), Cells: map[string]Cell{"person": Text(c.dimName(fin.DimPerson, p)), "debt": Num(debt[p])}})
		}
	}
	dt.Rows = append(dt.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"person": Text(plural(len(debt), "person", "people")), "debt": Num(debtTotal)}})
	r.KPIs = append(r.KPIs, KPI{ID: "team_debt", Label: "Team debt", Value: debtTotal, Unit: UnitMoney, Tone: warnIf(debtTotal > 0), Hint: "Recurring payouts to people due and not paid"})
	r.Tables = append(r.Tables, dt)

	// Series over 12 months.
	cashS := Series{ID: "cash", Label: "Cash", Kind: "area"}
	grossS := Series{ID: "gross_burn", Label: "Gross burn", Kind: "bar"}
	netS := Series{ID: "net_burn", Label: "Net burn", Kind: "line"}
	revS := Series{ID: "revenue", Label: "Revenue", Kind: "bar"}
	for _, m := range last12 {
		cashS.Points = append(cashS.Points, Point{X: m, Y: c.cashMonthEnd(m)})
		grossS.Points = append(grossS.Points, Point{X: m, Y: gross[m]})
		netS.Points = append(netS.Points, Point{X: m, Y: net[m]})
		revS.Points = append(revS.Points, Point{X: m, Y: revenue[m]})
	}
	r.Series = []Series{cashS, grossS, netS, revS}
	if c.o.Today != "" && asOf < fin.MonthLast(month) {
		c.note("The month is not over: cash and receivables are as of " + asOf + ".")
	}
	return c.finish(r)
}

func arrBridgeTable(b bridge, title string) Table {
	t := Table{ID: "arr_bridge", Title: title, Columns: []Column{text("label", ""), money("arr", "ARR"), money("mrr", "MRR")}}
	for _, x := range []struct {
		key, label string
		v          Dec
		kind       string
	}{
		{"start", "Start of month", b.start, RowSubtotal},
		{"new", "New", b.new, ""},
		{"expansion", "Expansion", b.expansion, ""},
		{"reactivation", "Reactivation", b.reactivation, ""},
		{"contraction", "Contraction", b.contraction, ""},
		{"churn", "Churn", b.churn, ""},
		{"end", "End of month", b.end, RowTotal},
	} {
		t.Rows = append(t.Rows, Row{Key: x.key, Kind: x.kind, Cells: map[string]Cell{"label": Text(x.label), "arr": Num(x.v.Mul(fin.D(12))), "mrr": Num(x.v)}})
	}
	return t
}

func agingTable(items []arItem) Table {
	t := Table{ID: "ar_aging", Title: "Receivables by days overdue", Columns: []Column{text("bucket", "Days overdue"), {Key: "count", Label: "Invoices", Kind: ColInt}, money("amount", "Outstanding")}}
	sums, counts := map[string]Dec{}, map[string]int{}
	for _, it := range items {
		sums[it.bucket] += it.outstanding
		counts[it.bucket]++
	}
	var total Dec
	for _, bk := range fin.AgingBuckets {
		total += sums[bk]
		t.Rows = append(t.Rows, Row{Key: bk, Drill: "/invoices?direction=issued&aging=" + bk, Cells: map[string]Cell{
			"bucket": Text(bk), "count": Num(fin.D(int64(counts[bk]))), "amount": Num(sums[bk])}})
	}
	t.Rows = append(t.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"bucket": Text("Total"), "count": Num(fin.D(int64(len(items)))), "amount": Num(total)}})
	return t
}

func kpiDelta(k KPI, delta Dec) KPI {
	k.Delta = &delta
	return k
}

func burnTone(net Dec) string {
	if net > 0 {
		return "warn"
	}
	return "good"
}

func runwayTone(months Dec) string {
	switch {
	case months < fin.D(6):
		return "bad"
	case months < fin.D(12):
		return "warn"
	}
	return "good"
}

func warnIf(b bool) string {
	if b {
		return "warn"
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
