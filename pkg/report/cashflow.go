package report

import (
	"strconv"

	"github.com/aenix-io/aefin/pkg/fin"
)

// CashFlow is the direct cash-flow statement by month from the statement
// lines: operating receipts and payments, investing, financing and
// internal movements (transfers and exchanges, which net to their fees
// and FX differences; in the group view intercompany payments are
// internal too), the opening and closing cash, and the effect of exchange
// rates (the closing cash valued at the month-end rate minus the opening
// and the flows valued at their own rates).
func CashFlow(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("cash_flow", "Cash flow")
	months := c.months()
	ps := c.postings(BasisCash, c.o.From, c.o.To)
	type flows struct{ opIn, opOut, inv, fin_, internal Dec }
	by := map[string]*flows{}
	for _, m := range months {
		by[m] = &flows{}
	}
	for _, p := range ps {
		f := by[p.Month]
		if f == nil || p.Source != srcTxn {
			continue
		}
		switch {
		case p.Internal || p.Elim:
			f.internal += p.Amount
		case p.Class == fin.CashInvesting:
			f.inv += p.Amount
		case p.Class == fin.CashFinancing:
			f.fin_ += p.Amount
		case p.Amount >= 0:
			f.opIn += p.Amount
		default:
			f.opOut += p.Amount
		}
	}
	cols := []Column{text("label", "")}
	for _, m := range months {
		cols = append(cols, money(m, m))
	}
	lines := []struct{ key, label, kind string }{
		{"opening", "Opening cash", RowSubtotal},
		{"operating_in", "Operating receipts", ""},
		{"operating_out", "Operating payments", ""},
		{"operating", "Net operating cash flow", RowSubtotal},
		{"investing", "Investing", ""},
		{"financing", "Financing", ""},
		{"internal", "Internal transfers and exchanges (fees and FX)", ""},
		{"fx_effect", "Effect of exchange rates", ""},
		{"closing", "Closing cash", RowTotal},
	}
	vals := map[string]map[string]Dec{}
	for _, l := range lines {
		vals[l.key] = map[string]Dec{}
	}
	closingS := Series{ID: "closing", Label: "Closing cash", Kind: "area"}
	opS := Series{ID: "operating", Label: "Net operating cash flow", Kind: "bar"}
	for _, m := range months {
		f := by[m]
		opening := c.cashMonthEnd(fin.ShiftMonth(m, -1))
		closing := c.cashMonthEnd(m)
		sum := f.opIn + f.opOut + f.inv + f.fin_ + f.internal
		v := map[string]Dec{"opening": opening, "operating_in": f.opIn, "operating_out": f.opOut, "operating": f.opIn + f.opOut,
			"investing": f.inv, "financing": f.fin_, "internal": f.internal, "fx_effect": closing - opening - sum, "closing": closing}
		for k, x := range v {
			vals[k][m] = x
		}
		closingS.Points = append(closingS.Points, Point{X: m, Y: closing})
		opS.Points = append(opS.Points, Point{X: m, Y: f.opIn + f.opOut})
	}
	t := Table{ID: "cash_flow", Title: "Cash flow, direct method", Columns: cols}
	classOf := map[string]string{"operating_in": fin.CashOperating, "operating_out": fin.CashOperating, "investing": fin.CashInvesting, "financing": fin.CashFinancing, "internal": fin.CashInternal}
	for _, l := range lines {
		row := Row{Key: l.key, Kind: l.kind, Cells: map[string]Cell{"label": Text(l.label)}}
		if cl := classOf[l.key]; cl != "" {
			row.Drill = c.drill("cash_class", cl, "from", c.o.From, "to", c.o.To)
		}
		for _, m := range months {
			row.Cells[m] = Num(vals[l.key][m])
		}
		t.Rows = append(t.Rows, row)
	}
	r.Tables = []Table{t}
	r.Series = []Series{closingS, opS}
	if len(months) > 0 {
		last := months[len(months)-1]
		r.KPIs = []KPI{
			{ID: "closing", Label: "Closing cash " + last, Value: vals["closing"][last], Unit: UnitMoney},
			{ID: "operating", Label: "Net operating cash flow " + last, Value: vals["operating"][last], Unit: UnitMoney, Tone: tone(vals["operating"][last])},
		}
	}
	return c.finish(r)
}

// Forecast event kinds.
const (
	fcReceipts  = "receipts"  // open issued invoices
	fcPayables  = "payables"  // open received invoices
	fcContracts = "contracts" // contracts and won deals, weighted by probability
	fcRecurIn   = "recurring_in"
	fcRecurOut  = "recurring_out"
	fcBudget    = "budget" // budget lines of categories without recurring items
)

var fcLines = []struct{ key, label string }{
	{fcReceipts, "Open invoices issued"},
	{fcContracts, "Contracts and deals (weighted)"},
	{fcRecurIn, "Recurring receipts"},
	{fcRecurOut, "Recurring payments"},
	{fcPayables, "Open invoices received"},
	{fcBudget, "Budget lines without recurring items"},
}

// fcEvent is an expected cash movement: on one day, or spread evenly over
// the days from..to of a period of span days (a monthly budget line).
type fcEvent struct {
	kind     string
	from, to string
	span     int
	amount   Dec
}

// forecastEvents are the expected movements from Today to end, in the
// report currency at Today's rates.
func (c *ctx) forecastEvents(end string) []fcEvent {
	today := c.o.Today
	var ev []fcEvent
	one := func(kind, date string, v Dec) {
		if date < today {
			date = today
		}
		if date <= end && v != 0 {
			ev = append(ev, fcEvent{kind: kind, from: date, to: date, span: 1, amount: v})
		}
	}
	overdue := 0
	invoicedMonth := map[string]bool{}
	for _, dir := range []string{fin.InvoiceIssued, fin.InvoiceReceived} {
		kind, sign := fcReceipts, fin.One
		if dir == fin.InvoiceReceived {
			kind, sign = fcPayables, -fin.One
		}
		for _, it := range c.openInvoices(dir, today) {
			if it.days > 0 && dir == fin.InvoiceIssued {
				overdue++
			}
			due := it.inv.DueDate
			if due == "" {
				due = it.inv.IssueDate
			}
			one(kind, due, it.outstanding.Mul(sign))
		}
	}
	for _, inv := range c.d.Invoices {
		if inv.Direction == fin.InvoiceIssued && inv.Status != fin.StatusDraft {
			invoicedMonth[fin.InvoiceCustomer(inv, c.cps)+"/"+fin.Month(inv.IssueDate)] = true
		}
	}
	if overdue > 0 {
		c.note(plural(overdue, "overdue issued invoice is", "overdue issued invoices are") + " expected in the first period of the forecast.")
	}
	for _, k := range c.d.Contracts {
		if !c.inScope(k.EntityID) {
			continue
		}
		prob := k.Probability
		if prob == 0 || prob > fin.One {
			prob = fin.One
		}
		rate := c.rate(k.Currency, c.cur, today)
		step := 1
		switch k.Billing {
		case "quarterly":
			step = 3
		case "yearly":
			step = 12
		}
		if k.OneTime != 0 && k.Start >= today {
			one(fcContracts, fin.AddDays(k.Start, k.PaymentDays), k.OneTime.Mul(rate).Mul(prob))
		}
		if k.MonthlyValue == 0 || k.Start == "" {
			continue
		}
		for m := fin.Month(k.Start); m <= fin.Month(end); m = fin.ShiftMonth(m, step) {
			bill := dayIn(m, atoiDay(k.Start))
			if k.End != "" && bill > k.End {
				break
			}
			pay := fin.AddDays(bill, k.PaymentDays)
			if pay < today || invoicedMonth[k.CustomerID+"/"+m] {
				continue // already billed: the invoice carries it
			}
			one(fcContracts, pay, k.MonthlyValue.Mul(fin.D(int64(step))).Mul(rate).Mul(prob))
		}
	}
	hasRecurring := map[string]bool{}
	for _, rc := range c.d.Recurring {
		if !c.inScope(rc.EntityID) {
			continue
		}
		hasRecurring[rc.EntityID+"/"+rc.Category] = true
		rate := c.rate(rc.Currency, c.cur, today)
		kind := fcRecurOut
		if rc.Amount > 0 {
			kind = fcRecurIn
		}
		for _, due := range occurrences(rc, today, end) {
			one(kind, due, rc.Amount.Mul(rate))
		}
	}
	for _, b := range c.activeBudgets(c.o.Version) {
		cur := c.ents[b.EntityID].Currency
		rate := c.rate(cur, c.cur, today)
		for _, l := range b.Lines {
			switch c.kind[l.Category] {
			case fin.KindCOGS, fin.KindExpense, fin.KindTax:
			default:
				continue // income comes from invoices and contracts
			}
			if hasRecurring[b.EntityID+"/"+l.Category] {
				continue
			}
			first, last := fin.MonthFirst(l.Month), fin.MonthLast(l.Month)
			if last < today || first > end {
				continue
			}
			ev = append(ev, fcEvent{kind: fcBudget, from: first, to: last, span: fin.DayDiff(first, last) + 1, amount: l.Amount.Mul(rate)})
		}
	}
	return ev
}

// fcBucket is a period of the forecast.
type fcBucket struct{ key, label, from, to string }

// share is the part of an event inside the bucket from..to (a spread
// event counts its days in the bucket, never days before Today).
func (e fcEvent) share(from, to, today string) Dec {
	if e.span <= 1 {
		if e.from >= from && e.from <= to {
			return e.amount
		}
		return 0
	}
	lo, hi := e.from, e.to
	if lo < from {
		lo = from
	}
	if lo < today {
		lo = today
	}
	if hi > to {
		hi = to
	}
	if hi < lo {
		return 0
	}
	return e.amount.MulRat(int64(fin.DayDiff(lo, hi)+1), int64(e.span))
}

// forecast builds a forecast report over the buckets.
func (c *ctx) forecast(id, title string, buckets []fcBucket) Report {
	r := c.report(id, title)
	if c.o.Today == "" || len(buckets) == 0 {
		r.Notes = append(r.Notes, "There is no data to start the forecast from: set today's date.")
		return r
	}
	_, opening := c.cashAt(c.o.Today, c.cur)
	ev := c.forecastEvents(buckets[len(buckets)-1].to)
	vals := map[string]map[string]Dec{}
	for _, l := range fcLines {
		vals[l.key] = map[string]Dec{}
	}
	for _, e := range ev {
		for _, b := range buckets {
			vals[e.kind][b.key] += e.share(b.from, b.to, c.o.Today)
		}
	}
	cols := []Column{text("label", "")}
	for _, b := range buckets {
		cols = append(cols, money(b.key, b.label))
	}
	t := Table{ID: id, Title: title, Columns: cols}
	openRow := Row{Key: "opening", Kind: RowSubtotal, Cells: map[string]Cell{"label": Text("Opening cash")}}
	netRow := Row{Key: "net", Kind: RowSubtotal, Cells: map[string]Cell{"label": Text("Net change")}}
	closeRow := Row{Key: "closing", Kind: RowTotal, Cells: map[string]Cell{"label": Text("Closing cash")}}
	closingS := Series{ID: "closing", Label: "Closing cash", Kind: "area"}
	netS := Series{ID: "net", Label: "Net change", Kind: "bar"}
	cash := opening
	var lowest *Dec
	lowAt := ""
	for _, b := range buckets {
		openRow.Cells[b.key] = Num(cash)
		var net Dec
		for _, l := range fcLines {
			net += vals[l.key][b.key]
		}
		cash += net
		netRow.Cells[b.key] = Num(net)
		closeRow.Cells[b.key] = Num(cash)
		closingS.Points = append(closingS.Points, Point{X: b.label, Y: cash})
		netS.Points = append(netS.Points, Point{X: b.label, Y: net})
		if lowest == nil || cash < *lowest {
			v := cash
			lowest, lowAt = &v, b.label
		}
	}
	t.Rows = append(t.Rows, openRow)
	for _, l := range fcLines {
		row := Row{Key: l.key, Cells: map[string]Cell{"label": Text(l.label)}}
		for _, b := range buckets {
			row.Cells[b.key] = Num(vals[l.key][b.key])
		}
		t.Rows = append(t.Rows, row)
	}
	t.Rows = append(t.Rows, netRow, closeRow)
	r.Tables = []Table{t}
	r.Series = []Series{closingS, netS}
	r.KPIs = []KPI{
		{ID: "opening", Label: "Cash on " + c.o.Today, Value: opening, Unit: UnitMoney},
		{ID: "closing", Label: "Cash at the end of the forecast", Value: cash, Unit: UnitMoney, Tone: tone(cash - opening)},
	}
	if lowest != nil {
		k := KPI{ID: "lowest", Label: "Lowest cash", Value: *lowest, Unit: UnitMoney, Hint: lowAt}
		if *lowest < 0 {
			k.Tone = "bad"
		}
		r.KPIs = append(r.KPIs, k)
	}
	return c.finish(r)
}

// Forecast13W is the cash forecast for 13 weeks from Today: the opening
// cash, receipts of open issued invoices by due date (overdue ones in
// week 1), contracts and won deals weighted by probability, recurring
// receipts and payments, open received invoices, and the budget's
// expense lines of categories that have no recurring item, with the
// closing cash of every week.
func Forecast13W(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	var buckets []fcBucket
	for i := 0; i < 13; i++ {
		from := fin.AddDays(c.o.Today, 7*i)
		buckets = append(buckets, fcBucket{key: "w" + strconv.Itoa(i+1), label: "Week " + strconv.Itoa(i+1) + " (" + from + ")", from: from, to: fin.AddDays(from, 6)})
	}
	return c.forecast("forecast_13w", "Cash forecast, 13 weeks", buckets)
}

// Forecast12M is the same forecast by month for 12 months: the current
// month from Today to its end, then eleven whole months.
func Forecast12M(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	var buckets []fcBucket
	m := fin.Month(c.o.Today)
	for i := 0; i < 12; i++ {
		mm := fin.ShiftMonth(m, i)
		from := fin.MonthFirst(mm)
		if i == 0 {
			from = c.o.Today
		}
		buckets = append(buckets, fcBucket{key: mm, label: mm, from: from, to: fin.MonthLast(mm)})
	}
	return c.forecast("forecast_12m", "Cash forecast, 12 months", buckets)
}

func atoiDay(date string) int {
	if len(date) < 10 {
		return 1
	}
	n, err := strconv.Atoi(date[8:10])
	if err != nil {
		return 1
	}
	return n
}
