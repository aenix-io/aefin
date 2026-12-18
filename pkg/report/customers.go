package report

import (
	"sort"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Customers is the revenue of each customer (the customer dimension of a
// split or invoice line, the customer of the invoice a payment settled,
// or the counterparty's customer link) for the period and the trailing
// 12 months, the share of the largest one and five, the margin (revenue
// minus the costs carrying that customer's dimension), the average days
// from issue to payment of paid invoices (DSO), what is still open, and
// the CRM company id for the UI to link.
func Customers(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("customers", "Customers")
	t12from := fin.ShiftMonth(c.o.To, -11)
	from := c.o.From
	if t12from < from {
		from = t12from
	}
	type row struct {
		rev, rev12, cost Dec
		dsoDays, dsoN    int
		open             Dec
	}
	rows := map[string]*row{}
	get := func(cu string) *row {
		x := rows[cu]
		if x == nil {
			x = &row{}
			rows[cu] = x
		}
		return x
	}
	var total12, totalRev Dec
	for _, p := range c.postings(c.o.Basis, from, c.o.To) {
		if !inPL(p) {
			continue
		}
		inPeriod := p.Month >= c.o.From
		if p.Kind == fin.KindIncome {
			x := get(p.Customer)
			if p.Month >= t12from {
				x.rev12 += p.Amount
				total12 += p.Amount
			}
			if inPeriod {
				x.rev += p.Amount
				totalRev += p.Amount
			}
			continue
		}
		if cu := p.Dims[fin.DimCustomer]; cu != "" && inPeriod && (p.Kind == fin.KindCOGS || p.Kind == fin.KindExpense) {
			get(cu).cost += p.Amount
		}
	}
	asOf := c.asOf(c.o.To)
	for _, inv := range c.d.Invoices {
		if inv.Direction != fin.InvoiceIssued || !c.inScope(inv.EntityID) || inv.IssueDate > asOf {
			continue
		}
		st, _, _, _, paidDate := fin.InvoiceState(inv, c.allocInv[inv.ID], asOf)
		if st == fin.StatusPaid && paidDate != "" {
			x := get(fin.InvoiceCustomer(inv, c.cps))
			x.dsoDays += fin.DayDiff(inv.IssueDate, paidDate)
			x.dsoN++
		}
	}
	for _, it := range c.openInvoices(fin.InvoiceIssued, asOf) {
		get(it.customer).open += it.outstanding
	}
	crm := map[string]string{}
	for _, cp := range c.d.Counterparties {
		if cu := cp.Dims[fin.DimCustomer]; cu != "" && cp.CRMCompanyID != "" {
			crm[cu] = cp.CRMCompanyID
		}
	}
	for id, v := range c.dimVals[fin.DimCustomer] {
		if v.CRMCompanyID != "" {
			crm[id] = v.CRMCompanyID
		}
	}

	keys := sortedKeys(rows)
	sort.SliceStable(keys, func(i, j int) bool { return rows[keys[i]].rev12 > rows[keys[j]].rev12 })
	t := Table{ID: "customers", Title: "Revenue and margin by customer", Columns: []Column{
		text("customer", "Customer"), money("revenue", "Revenue, period"), money("revenue_12m", "Revenue, 12 months"),
		{Key: "share_12m", Label: "Share of 12 months", Kind: ColPct}, money("costs", "Direct costs, period"),
		money("margin", "Margin, period"), {Key: "margin_pct", Label: "Margin, %", Kind: ColPct},
		{Key: "dso", Label: "Days to pay", Kind: ColInt}, money("open", "Outstanding"), text("crm_company", "CRM company"),
	}}
	for _, cu := range keys {
		x := rows[cu]
		name := c.dimName(fin.DimCustomer, cu)
		if cu == "" {
			name = "No customer"
		}
		cells := map[string]Cell{
			"customer": Text(name), "revenue": Num(x.rev), "revenue_12m": Num(x.rev12), "share_12m": numPtr(pct(x.rev12, total12)),
			"costs": Num(x.cost), "margin": Num(x.rev + x.cost), "margin_pct": numPtr(pct(x.rev+x.cost, x.rev)),
			"open": Num(x.open), "crm_company": Text(crm[cu]),
		}
		if x.dsoN > 0 {
			cells["dso"] = Num(fin.D(int64(x.dsoDays)).MulRat(1, int64(x.dsoN)).Round(0))
		}
		t.Rows = append(t.Rows, Row{Key: cu, Drill: c.drill("dim.customer", cu, "from", c.o.From, "to", c.o.To), Cells: cells})
	}
	t.Rows = append(t.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"customer": Text("Total"), "revenue": Num(totalRev), "revenue_12m": Num(total12)}})
	r.Tables = []Table{t}

	var top1, top5 Dec
	n := 0
	for _, cu := range keys {
		if cu == "" || rows[cu].rev12 <= 0 {
			continue
		}
		if n == 0 {
			top1 = rows[cu].rev12
		}
		if n < 5 {
			top5 += rows[cu].rev12
		}
		n++
	}
	k1 := KPI{ID: "top1_share", Label: "Largest customer, share of 12 months", Unit: UnitPct}
	k5 := KPI{ID: "top5_share", Label: "Five largest, share of 12 months", Unit: UnitPct}
	if p := pct(top1, total12); p != nil {
		k1.Value = *p
		if *p > fin.MustDec("0.5") {
			k1.Tone = "warn"
		}
		k5.Value = *pct(top5, total12)
	} else {
		k1.Missing, k5.Missing = "No revenue in the last 12 months.", "No revenue in the last 12 months."
	}
	r.KPIs = []KPI{
		{ID: "customers", Label: "Customers with revenue, 12 months", Value: fin.D(int64(n)), Unit: UnitCount},
		{ID: "revenue_12m", Label: "Revenue, 12 months", Value: total12, Unit: UnitMoney},
		k1, k5,
	}
	return c.finish(r)
}
