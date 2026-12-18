package report

import (
	"github.com/aenix-io/aefin/pkg/fin"
)

// planFact is the plan and the fact of every category and month.
type planFact struct {
	plan, fact grid
	version    string
}

// planFactGrid collects the plan (the budgets of a version, converted at
// each month's end rate) and the fact (P&L postings on the basis) for the
// months from..to.
func (c *ctx) planFactGrid(from, to string) planFact {
	version := c.o.Version
	pf := planFact{plan: grid{}, fact: grid{}, version: version}
	if version == "" {
		pf.version = "active"
	}
	for _, b := range c.activeBudgets(version) {
		cur := c.ents[b.EntityID].Currency
		for _, l := range b.Lines {
			if l.Month < from || l.Month > to {
				continue
			}
			amt := l.Amount
			if cur != c.cur {
				amt = amt.Mul(c.monthEndRate(cur, c.cur, l.Month))
			}
			pf.plan.add(l.Category, l.Month, amt)
		}
	}
	for _, p := range c.postings(c.o.Basis, from, to) {
		if inPL(p) {
			pf.fact.add(p.Category, p.Month, p.Amount)
		}
	}
	return pf
}

// PlanFact is the budget against the actuals: for each category of the
// tree (with subtotals) and month, the plan, the fact, the variance
// (fact − plan: with expenses negative, a negative variance is an
// overspend or a revenue shortfall) and the variance in % of the plan,
// plus the year to date up to To. The budget is the active version, or
// o.Version. Every fact cell drills to its transactions.
func PlanFact(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	months := c.months()
	ytdFrom := c.o.To[:4] + "-01"
	from := c.o.From
	if ytdFrom < from {
		from = ytdFrom
	}
	pf := c.planFactGrid(from, c.o.To)
	r := c.report("plan_fact", "Plan and fact", "version", pf.version)

	g := grid{}
	for _, part := range []struct {
		src  grid
		kind string
	}{{pf.plan, "plan"}, {pf.fact, "fact"}} {
		for cat, ms := range part.src {
			for m, v := range ms {
				if m >= c.o.From && m <= c.o.To {
					g.add(cat, m+"/"+part.kind, v)
				}
				if m >= ytdFrom && m <= c.o.To {
					g.add(cat, "ytd/"+part.kind, v)
				}
			}
		}
	}

	cols := []Column{text("label", "Category")}
	periods := append(append([]string{}, months...), "ytd")
	for _, m := range periods {
		lbl := m
		if m == "ytd" {
			lbl = "YTD " + c.o.To[:4]
		}
		cols = append(cols,
			money(m+"/plan", lbl+" plan"), money(m+"/fact", lbl+" fact"),
			money(m+"/var", lbl+" variance"), Column{Key: m + "/var_pct", Label: lbl + " variance, %", Kind: ColPct})
	}
	fill := func(row *Row, vals map[string]Dec, cat string) {
		for _, m := range periods {
			plan, fact := vals[m+"/plan"], vals[m+"/fact"]
			row.Cells[m+"/plan"] = Num(plan)
			fc := Num(fact)
			if cat != "" {
				if m == "ytd" {
					fc.Drill = c.drill("category", cat, "from", ytdFrom, "to", c.o.To, "basis", c.o.Basis)
				} else {
					fc.Drill = c.drill("month", m, "category", cat, "basis", c.o.Basis)
				}
			}
			row.Cells[m+"/fact"] = fc
			row.Cells[m+"/var"] = Num(fact - plan)
			row.Cells[m+"/var_pct"] = numPtr(pct(fact-plan, plan))
		}
	}

	var rows []Row
	net := map[string]Dec{}
	for _, s := range plSections {
		sg := grid{}
		for cat, v := range g {
			if c.kind[cat] == s.kinds[0] {
				sg[cat] = v
			}
		}
		if len(sg) == 0 {
			continue
		}
		nodes := c.tree(sg)
		tot := map[string]Dec{}
		for _, n := range nodes {
			if n.level == 0 {
				for k, v := range n.vals {
					tot[k] += v
					net[k] += v
				}
			}
		}
		head := Row{Key: s.key, Kind: RowSubtotal, Cells: map[string]Cell{"label": Text(s.label)}}
		fill(&head, tot, "")
		rows = append(rows, head)
		for _, n := range nodes {
			row := Row{Key: n.id, Level: n.level + 1, Cells: map[string]Cell{"label": Text(c.catName(n.id))},
				Drill: c.drill("category", n.id, "from", c.o.From, "to", c.o.To, "basis", c.o.Basis)}
			if n.hasKids {
				row.Kind = RowSubtotal
			}
			fill(&row, n.vals, n.id)
			rows = append(rows, row)
		}
	}
	netRow := Row{Key: "net_result", Kind: RowTotal, Cells: map[string]Cell{"label": Text("Net result")}}
	fill(&netRow, net, "")
	rows = append(rows, netRow)
	r.Tables = []Table{{ID: "plan_fact", Title: "Plan and fact by category", Columns: cols, Rows: rows}}

	r.KPIs = []KPI{
		{ID: "ytd_plan", Label: "Net result YTD, plan", Value: net["ytd/plan"], Unit: UnitMoney},
		{ID: "ytd_fact", Label: "Net result YTD, fact", Value: net["ytd/fact"], Unit: UnitMoney},
		{ID: "ytd_var", Label: "Variance YTD", Value: net["ytd/fact"] - net["ytd/plan"], Unit: UnitMoney, Tone: tone(net["ytd/fact"] - net["ytd/plan"])},
	}
	if len(c.activeBudgets(c.o.Version)) == 0 {
		c.note("No budget of version " + pf.version + " for this scope: the plan columns are empty.")
	}
	planS := Series{ID: "plan", Label: "Net result, plan", Kind: "line"}
	factS := Series{ID: "fact", Label: "Net result, fact", Kind: "bar"}
	for _, m := range months {
		planS.Points = append(planS.Points, Point{X: m, Y: net[m+"/plan"]})
		factS.Points = append(factS.Points, Point{X: m, Y: net[m+"/fact"]})
	}
	r.Series = []Series{planS, factS}
	return c.finish(r)
}

// pfLine is the plan and fact of one top-level category in a month.
type pfLine struct {
	cat        string
	plan, fact Dec
}

// topLevelPlanFact is the plan and fact of each top-level category in
// month, in the tree's order.
func (c *ctx) topLevelPlanFact(month string) []pfLine {
	pf := c.planFactGrid(month, month)
	byRoot := map[string]*pfLine{}
	g := grid{}
	for _, part := range []struct {
		g      grid
		isPlan bool
	}{{pf.plan, true}, {pf.fact, false}} {
		for cat, ms := range part.g {
			root := c.root[cat]
			if root == "" {
				root = cat
			}
			x := byRoot[root]
			if x == nil {
				x = &pfLine{cat: root}
				byRoot[root] = x
				g.add(root, "x", 0)
			}
			if part.isPlan {
				x.plan += ms[month]
			} else {
				x.fact += ms[month]
			}
		}
	}
	var out []pfLine
	for _, n := range c.tree(g) {
		if x := byRoot[n.id]; x != nil {
			out = append(out, *x)
		}
	}
	return out
}

func (c *ctx) pfRow(l pfLine, month string) Row {
	return Row{Key: l.cat, Drill: c.drill("month", month, "category", l.cat),
		Cells: map[string]Cell{"category": Text(c.catName(l.cat)), "plan": Num(l.plan), "fact": Num(l.fact),
			"variance": Num(l.fact - l.plan), "variance_pct": numPtr(pct(l.fact-l.plan, l.plan))}}
}

var planFactColumns = []Column{
	text("category", "Category"), money("plan", "Plan"), money("fact", "Fact"),
	money("variance", "Variance"), {Key: "variance_pct", Label: "Variance, %", Kind: ColPct},
}
