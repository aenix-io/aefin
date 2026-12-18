package report

import "github.com/aenix-io/aefin/pkg/fin"

// plSection is a section of the P&L.
type plSection struct {
	key, label string
	kinds      []string
}

var plSections = []plSection{
	{"income", "Revenue", []string{fin.KindIncome}},
	{"cogs", "Cost of revenue", []string{fin.KindCOGS}},
	{"expense", "Operating expenses", []string{fin.KindExpense}},
	{"other", "Other income and expenses", []string{fin.KindOther}},
	{"tax", "Taxes", []string{fin.KindTax}},
}

// PnL is the profit and loss statement by month: on the cash basis by
// payment date, on the accrual basis by service period (issued invoices
// recognised over their lines' periods instead of the payments, splits
// with a period spread over it, crypto gains and remeasurements added).
// Sections follow the category tree: revenue, cost of revenue, gross
// margin, operating expenses, operating result, other, taxes, net result.
// The group view is in USD and drops both legs of intercompany pairs,
// shown below the net result as eliminated; transfers and exchanges never
// count, their fees and FX differences are lines of their own.
func PnL(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("pnl", "Profit and loss")
	months := c.months()
	ps := c.postings(c.o.Basis, c.o.From, c.o.To)

	bySec := map[string]grid{}
	secTotal := map[string]map[string]Dec{}
	elimInc, elimExp := map[string]Dec{}, map[string]Dec{}
	for _, p := range ps {
		if p.Elim && !p.Internal {
			if p.Kind == fin.KindIncome {
				elimInc[p.Month] += p.Amount
				elimInc["total"] += p.Amount
			} else if p.Kind == fin.KindExpense || p.Kind == fin.KindCOGS {
				elimExp[p.Month] += p.Amount
				elimExp["total"] += p.Amount
			}
			continue
		}
		if !inPL(p) {
			continue
		}
		for _, s := range plSections {
			if s.kinds[0] != p.Kind {
				continue
			}
			if bySec[s.key] == nil {
				bySec[s.key], secTotal[s.key] = grid{}, map[string]Dec{}
			}
			bySec[s.key].add(p.Category, p.Month, p.Amount)
			bySec[s.key].add(p.Category, "total", p.Amount)
			secTotal[s.key][p.Month] += p.Amount
			secTotal[s.key]["total"] += p.Amount
		}
	}

	cols := []Column{text("label", "")}
	for _, m := range months {
		cols = append(cols, money(m, m))
	}
	cols = append(cols, money("total", "Total"))
	keys := append(append([]string{}, months...), "total")

	rowOf := func(key, lbl string, kind string, vals map[string]Dec) Row {
		row := Row{Key: key, Kind: kind, Cells: map[string]Cell{"label": Text(lbl)}}
		for _, k := range keys {
			row.Cells[k] = Num(vals[k])
		}
		return row
	}
	sumOf := func(secs ...string) map[string]Dec {
		out := map[string]Dec{}
		for _, s := range secs {
			for k, v := range secTotal[s] {
				out[k] += v
			}
		}
		return out
	}

	var rows []Row
	section := func(s plSection) {
		rows = append(rows, rowOf(s.key, s.label, RowSubtotal, secTotal[s.key]))
		for _, n := range c.tree(bySec[s.key]) {
			row := Row{Key: s.key + "/" + n.id, Level: n.level + 1, Cells: map[string]Cell{"label": Text(c.catName(n.id))},
				Drill: c.drill("category", n.id, "from", c.o.From, "to", c.o.To, "basis", c.o.Basis)}
			if n.hasKids {
				row.Kind = RowSubtotal
			}
			for _, k := range keys {
				row.Cells[k] = Num(n.vals[k])
			}
			rows = append(rows, row)
		}
	}
	section(plSections[0])
	section(plSections[1])
	gross := sumOf("income", "cogs")
	rows = append(rows, rowOf("gross_margin", "Gross margin", RowTotal, gross))
	inc := secTotal["income"]
	section(plSections[2])
	op := sumOf("income", "cogs", "expense")
	rows = append(rows, rowOf("operating_result", "Operating result", RowTotal, op))
	section(plSections[3])
	section(plSections[4])
	net := sumOf("income", "cogs", "expense", "other", "tax")
	rows = append(rows, rowOf("net_result", "Net result", RowTotal, net))
	if c.group && (len(elimInc) > 0 || len(elimExp) > 0) {
		rows = append(rows, rowOf("eliminated_income", "Eliminated: intercompany revenue", "", elimInc))
		rows = append(rows, rowOf("eliminated_expense", "Eliminated: intercompany expenses", "", elimExp))
	}
	r.Tables = []Table{{ID: "pnl", Title: "Profit and loss (" + c.o.Basis + " basis)", Columns: cols, Rows: rows}}

	r.KPIs = []KPI{
		{ID: "revenue", Label: "Revenue", Value: inc["total"], Unit: UnitMoney},
		{ID: "gross_margin", Label: "Gross margin", Value: gross["total"], Unit: UnitMoney},
		{ID: "operating_result", Label: "Operating result", Value: op["total"], Unit: UnitMoney, Tone: tone(op["total"])},
		{ID: "net_result", Label: "Net result", Value: net["total"], Unit: UnitMoney, Tone: tone(net["total"])},
	}
	if p := pct(gross["total"], inc["total"]); p != nil {
		r.KPIs = append(r.KPIs, KPI{ID: "gross_margin_pct", Label: "Gross margin, %", Value: *p, Unit: UnitPct})
	}
	revS := Series{ID: "revenue", Label: "Revenue", Kind: "bar"}
	netS := Series{ID: "net_result", Label: "Net result", Kind: "line"}
	for _, m := range months {
		revS.Points = append(revS.Points, Point{X: m, Y: inc[m]})
		netS.Points = append(netS.Points, Point{X: m, Y: net[m]})
	}
	r.Series = []Series{revS, netS}
	return c.finish(r)
}

func tone(v Dec) string {
	switch {
	case v > 0:
		return "good"
	case v < 0:
		return "bad"
	}
	return ""
}
