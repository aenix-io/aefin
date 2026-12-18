package report

import (
	"sort"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Home is the finance home screen as of Today: cash by entity and in
// total, this month's burn and the trailing average of the complete
// months before it, runway, this month's five largest deviations from
// plan, overdue receivables, the review queue (unconfirmed transactions)
// of each entity, the next month to close per entity and whether it is
// ready, and the statements: which accounts still lack one for last month
// and how many were imported this month.
func Home(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	today := c.o.Today
	month := fin.Month(today)
	lastMonth := fin.ShiftMonth(month, -1)
	r := c.report("home", "Finance", "month", month)

	cashT, cash := c.cashTable(today)
	r.Tables = append(r.Tables, cashT)
	w := c.runwayWindow(lastMonth)
	gross, net := c.burnSeries(fin.MonthList(fin.ShiftMonth(month, -w), month))
	avg := trailing(net, lastMonth, w)
	rw := KPI{ID: "runway", Label: "Runway", Unit: UnitMonths, Hint: "At the average net burn of the last " + plural(w, "complete month", "complete months")}
	if v, ok := runwayMonths(cash, avg); ok {
		rw.Value, rw.Tone = v, runwayTone(v)
	} else {
		rw.Missing = "No net burn on average."
	}
	ar := c.openInvoices(fin.InvoiceIssued, today)
	_, overdue, overdueN := arTotals(ar)
	r.KPIs = []KPI{
		{ID: "cash", Label: "Cash", Value: cash, Unit: UnitMoney, Drill: "/accounts"},
		{ID: "burn_month", Label: "Net burn this month so far", Value: net[month], Unit: UnitMoney, Hint: "Gross " + moneyText(gross[month], c.cur)},
		{ID: "burn_trailing", Label: "Average net burn", Value: avg, Unit: UnitMoney, Hint: plural(w, "month", "months") + " to " + lastMonth},
		rw,
		{ID: "ar_overdue", Label: "Overdue receivables", Value: overdue, Unit: UnitMoney, Hint: plural(overdueN, "invoice", "invoices"), Tone: warnIf(overdueN > 0), Drill: "/invoices?direction=issued&status=overdue"},
	}

	// Plan and fact: the five largest deviations.
	lines := c.topLevelPlanFact(month)
	sort.SliceStable(lines, func(i, j int) bool {
		return (lines[i].fact - lines[i].plan).Abs() > (lines[j].fact - lines[j].plan).Abs()
	})
	if len(lines) > 5 {
		lines = lines[:5]
	}
	pft := Table{ID: "plan_fact", Title: "Largest deviations from plan, " + month, Columns: planFactColumns}
	for _, l := range lines {
		pft.Rows = append(pft.Rows, c.pfRow(l, month))
	}
	r.Tables = append(r.Tables, pft)

	// Review queue and closes.
	unconfirmed := map[string]int{}
	unconfirmedIn := map[string]int{}
	first := map[string]string{}
	for _, t := range c.d.Txns {
		if !c.inScope(t.EntityID) {
			continue
		}
		if m := fin.Month(t.Date); first[t.EntityID] == "" || m < first[t.EntityID] {
			first[t.EntityID] = m
		}
		if t.Status != fin.TxnConfirmed {
			unconfirmed[t.EntityID]++
			unconfirmedIn[t.EntityID+"/"+fin.Month(t.Date)]++
		}
	}
	queue := 0
	ct := Table{ID: "closes", Title: "Review and close", Columns: []Column{
		text("entity", "Entity"), {Key: "review", Label: "To review", Kind: ColInt}, text("next_close", "Next month to close"),
		{Key: "open_lines", Label: "Unconfirmed in it", Kind: ColInt}, text("ready", "Ready to close"),
	}}
	for _, id := range c.entityIDs() {
		e := c.ents[id]
		queue += unconfirmed[id]
		start := e.HistoryFrom
		if start == "" {
			start = c.d.Settings.HistoryFrom
		}
		if start == "" {
			start = first[id]
		}
		next := ""
		for _, m := range fin.MonthList(start, lastMonth) {
			if c.closed(id, m) == nil {
				next = m
				break
			}
		}
		cells := map[string]Cell{"entity": Text(e.Name), "review": Num(fin.D(int64(unconfirmed[id])))}
		if next == "" {
			cells["next_close"] = Text("all closed to " + lastMonth)
		} else {
			n := unconfirmedIn[id+"/"+next]
			cells["next_close"] = Text(next)
			cells["open_lines"] = Num(fin.D(int64(n)))
			ready := "yes"
			if n > 0 {
				ready = "no: " + plural(n, "line", "lines") + " to confirm"
			} else if miss := c.missingStatements(id, next); len(miss) > 0 {
				ready = "no: statements missing"
			}
			cells["ready"] = Text(ready)
		}
		ct.Rows = append(ct.Rows, Row{Key: id, Drill: "/review?entity=" + id, Cells: cells})
	}
	r.Tables = append(r.Tables, ct)
	r.KPIs = append(r.KPIs, KPI{ID: "review", Label: "To review", Value: fin.D(int64(queue)), Unit: UnitCount, Tone: warnIf(queue > 0), Drill: "/review"})

	// Statements.
	st := Table{ID: "statements", Title: "Statements", Columns: []Column{
		text("entity", "Entity"), text("account", "Account"), {Key: "last_to", Label: "Statement up to", Kind: ColDate},
		text("last_month", "Has "+lastMonth), {Key: "imports", Label: "Imports this month", Kind: ColInt},
	}}
	lacking := 0
	lastTo, importsNow := map[string]string{}, map[string]int{}
	for _, im := range c.d.Imports {
		if im.Status != fin.ImportAccepted {
			continue
		}
		if im.To > lastTo[im.AccountID] {
			lastTo[im.AccountID] = im.To
		}
		if len(im.At) >= 7 && im.At[:7] == month {
			importsNow[im.AccountID]++
		}
	}
	for _, a := range c.d.Accounts {
		if !c.inScope(a.EntityID) || a.Archived || a.Kind == fin.AccountCash {
			continue
		}
		has := "yes"
		// A closed month has the balance the owner confirmed at the close
		// (a Wise CSV carries none), so it needs no other statement.
		if lastTo[a.ID] < fin.MonthLast(lastMonth) && c.closed(a.EntityID, lastMonth) == nil && a.OpeningDate <= fin.MonthLast(lastMonth) {
			has = "no"
			lacking++
		}
		st.Rows = append(st.Rows, Row{Key: a.ID, Drill: "/imports?account=" + a.ID, Cells: map[string]Cell{
			"entity": Text(c.ents[a.EntityID].Name), "account": Text(a.Name), "last_to": Text(lastTo[a.ID]),
			"last_month": Text(has), "imports": Num(fin.D(int64(importsNow[a.ID])))}})
	}
	r.Tables = append(r.Tables, st)
	r.KPIs = append(r.KPIs, KPI{ID: "statements_missing", Label: "Accounts without a statement for " + lastMonth, Value: fin.D(int64(lacking)), Unit: UnitCount, Tone: warnIf(lacking > 0), Drill: "/imports"})
	return c.finish(r)
}

// missingStatements lists the accounts of an entity whose accepted
// statements do not reach the end of month.
func (c *ctx) missingStatements(entity, month string) []string {
	lastTo := map[string]string{}
	for _, im := range c.d.Imports {
		if im.Status == fin.ImportAccepted && im.EntityID == entity && im.To > lastTo[im.AccountID] {
			lastTo[im.AccountID] = im.To
		}
	}
	var out []string
	for _, a := range c.d.Accounts {
		if a.EntityID != entity || a.Archived || a.Kind == fin.AccountCash || a.OpeningDate > fin.MonthLast(month) {
			continue
		}
		if lastTo[a.ID] < fin.MonthLast(month) {
			out = append(out, a.ID)
		}
	}
	return out
}
