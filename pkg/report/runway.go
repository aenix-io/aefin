package report

import (
	"math"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Runway is the burn by month (gross and net) with its trailing averages
// over 1, 3 and 6 months, the cash at each month end, the runway in months
// now (at the Settings window's average, default 3) and at the budget's
// planned burn, and the month the cash runs out.
func Runway(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("runway", "Burn and runway")
	months := c.months()
	all := fin.MonthList(fin.ShiftMonth(c.o.From, -6), c.o.To)
	gross, net := c.burnSeries(all)

	t := Table{ID: "burn", Title: "Burn by month", Columns: []Column{
		text("month", "Month"), money("gross", "Gross burn"), money("net", "Net burn"),
		money("avg1", "Net burn, 1 month"), money("avg3", "Net burn, 3-month average"), money("avg6", "Net burn, 6-month average"),
		money("cash", "Cash at month end"), {Key: "runway", Label: "Runway, months (3-month average)", Kind: ColMonths},
	}}
	grossS := Series{ID: "gross_burn", Label: "Gross burn", Kind: "bar"}
	netS := Series{ID: "net_burn", Label: "Net burn", Kind: "bar"}
	avgS := Series{ID: "net_burn_avg3", Label: "Net burn, 3-month average", Kind: "line"}
	cashS := Series{ID: "cash", Label: "Cash", Kind: "area"}
	for _, m := range months {
		cash := c.cashMonthEnd(m)
		a3 := trailing(net, m, 3)
		row := Row{Key: m, Drill: c.drill("month", m, "cash_class", fin.CashOperating), Cells: map[string]Cell{
			"month": Text(m), "gross": Num(gross[m]), "net": Num(net[m]), "avg1": Num(net[m]), "avg3": Num(a3),
			"avg6": Num(trailing(net, m, 6)), "cash": Num(cash)}}
		if v, ok := runwayMonths(cash, a3); ok {
			row.Cells["runway"] = Num(v)
		}
		t.Rows = append(t.Rows, row)
		grossS.Points = append(grossS.Points, Point{X: m, Y: gross[m]})
		netS.Points = append(netS.Points, Point{X: m, Y: net[m]})
		avgS.Points = append(avgS.Points, Point{X: m, Y: a3})
		cashS.Points = append(cashS.Points, Point{X: m, Y: cash})
	}
	r.Tables = []Table{t}
	r.Series = []Series{grossS, netS, avgS, cashS}

	month := c.o.To
	asOf := c.asOf(month)
	_, cash := c.cashAt(asOf, c.cur)
	w := c.runwayWindow(month)
	avg := trailing(net, month, w)
	now := KPI{ID: "runway", Label: "Runway at current burn", Unit: UnitMonths}
	out := KPI{ID: "cash_out", Label: "Cash runs out", Unit: UnitMonths}
	if v, ok := runwayMonths(cash, avg); ok {
		now.Value, now.Tone = v, runwayTone(v)
		out.Value = v
		out.Hint = fin.ShiftMonth(month, int(math.Floor(v.Float())))
	} else {
		now.Missing = "No net burn on average: the cash does not run out at the current pace."
		out.Missing = now.Missing
	}
	plan := KPI{ID: "runway_plan", Label: "Runway at planned burn", Unit: UnitMonths}
	if v, m, ok := c.runwayAtPlan(cash, month); ok {
		plan.Value, plan.Tone, plan.Hint = v, runwayTone(v), "runs out in "+m
	} else {
		plan.Missing = planMissing(month, m)
	}
	r.KPIs = []KPI{
		{ID: "cash", Label: "Cash on " + asOf, Value: cash, Unit: UnitMoney},
		{ID: "gross_burn", Label: "Gross burn " + month, Value: gross[month], Unit: UnitMoney},
		{ID: "net_burn", Label: "Net burn " + month, Value: net[month], Unit: UnitMoney, Tone: burnTone(net[month])},
		{ID: "net_burn_avg", Label: "Average net burn", Value: avg, Unit: UnitMoney},
		now, plan, out,
	}
	return c.finish(r)
}
