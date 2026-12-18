package report

import (
	"sort"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// arItem is an open receivable (or payable) as of a date.
type arItem struct {
	inv         fin.Invoice
	status      string
	outstanding Dec // in the report currency
	days        int
	bucket      string
	customer    string
}

// openInvoices are the invoices of a direction in scope that were issued
// by date and still have something outstanding on it, valued at the rate
// of date.
func (c *ctx) openInvoices(direction, date string) []arItem {
	var out []arItem
	for _, inv := range c.d.Invoices {
		if inv.Direction != direction || !c.inScope(inv.EntityID) || inv.IssueDate > date {
			continue
		}
		st, _, left, days, _ := fin.InvoiceState(inv, c.allocInv[inv.ID], date)
		if st == fin.StatusDraft || st == fin.StatusWrittenOff || left == 0 {
			continue
		}
		out = append(out, arItem{inv: inv, status: st, outstanding: left.Mul(c.rate(inv.Currency, c.cur, date)),
			days: days, bucket: fin.AgingBucket(days), customer: fin.InvoiceCustomer(inv, c.cps)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].inv.DueDate != out[j].inv.DueDate {
			return out[i].inv.DueDate < out[j].inv.DueDate
		}
		return out[i].inv.ID < out[j].inv.ID
	})
	return out
}

// arTotals sums open receivables: all and overdue, with the overdue count.
func arTotals(items []arItem) (total, overdue Dec, overdueN int) {
	for _, it := range items {
		total += it.outstanding
		if it.days > 0 {
			overdue += it.outstanding
			overdueN++
		}
	}
	return
}

// mrrTable is MRR by month and customer.
type mrrTable map[string]map[string]Dec

// signed reports whether a contract counts as signed: probability 1, or
// none recorded (a contract typed in without a probability is a signed
// one; CRM deals in progress carry theirs).
func signed(k fin.Contract) bool { return k.Probability == 0 || k.Probability >= fin.One }

// mrr computes the MRR of each customer for the months from..to in the
// report currency (mrrIn).
func (c *ctx) mrr(from, to string) mrrTable { return c.mrrIn(from, to, c.cur) }

// mrrIn computes the MRR of each customer for the months from..to, in
// quote: recurring invoice lines (not drafts) normalised by the length of
// their service period (an annual line of 12000 is 1000 a month for its
// 12 months), converted at the invoice's issue date so that exchange
// rates do not move MRR; and signed contracts' monthly value for the
// months they run, converted at their start, for customer-months no
// recurring invoice line covers.
//
// Renewals are billed after the month starts, so a customer whose
// recurring service ended with the month before Today's month still
// counts in Today's month at that month's MRR: the renewal is due, not
// lost. Once Today's month is over without a new recurring line, the
// customer churns.
func (c *ctx) mrrIn(from, to, quote string) mrrTable {
	months := fin.MonthList(from, to)
	inMonths := map[string]bool{}
	for _, m := range months {
		inMonths[m] = true
	}
	out := mrrTable{}
	all := map[string]map[string]Dec{} // every month the lines cover, in range or not
	add := func(m, cu string, v Dec) {
		if all[m] == nil {
			all[m] = map[string]Dec{}
		}
		all[m][cu] += v
		if !inMonths[m] {
			return
		}
		if out[m] == nil {
			out[m] = map[string]Dec{}
		}
		out[m][cu] += v
	}
	covered := map[string]bool{}
	for _, inv := range c.d.Invoices {
		if inv.Direction != fin.InvoiceIssued || inv.Status == fin.StatusDraft || inv.Status == fin.StatusWrittenOff || !c.inScope(inv.EntityID) {
			continue
		}
		cu := fin.InvoiceCustomer(inv, c.cps)
		if cu == "" {
			cu = "cp:" + inv.CounterpartyID
		}
		rate := c.rate(inv.Currency, quote, inv.IssueDate)
		for _, l := range inv.Lines {
			if !l.Recurring {
				continue
			}
			start := l.ServiceFrom
			if start == "" {
				start = inv.IssueDate
			}
			n := fin.ServiceMonths(l.ServiceFrom, l.ServiceTo)
			per := l.Amount.Mul(rate).MulRat(1, int64(n))
			for i := 0; i < n; i++ {
				m := fin.ShiftMonth(fin.Month(start), i)
				add(m, cu, per)
				covered[m+"/"+cu] = true
			}
		}
	}
	if c.o.Today != "" {
		now := fin.Month(c.o.Today)
		prev := fin.ShiftMonth(now, -1)
		if inMonths[now] {
			for cu, v := range all[prev] {
				if covered[now+"/"+cu] {
					continue
				}
				if out[now] == nil {
					out[now] = map[string]Dec{}
				}
				out[now][cu] += v
				covered[now+"/"+cu] = true
				if c.renewals == nil {
					c.renewals = map[string]bool{}
				}
				c.renewals[cu] = true
			}
		}
	}
	for _, k := range c.d.Contracts {
		if !signed(k) || !c.inScope(k.EntityID) || k.MonthlyValue == 0 {
			continue
		}
		v := k.MonthlyValue.Mul(c.rate(k.Currency, quote, k.Start))
		for _, m := range months {
			if m < fin.Month(k.Start) || k.End != "" && m > fin.Month(k.End) || covered[m+"/"+k.CustomerID] {
				continue
			}
			add(m, k.CustomerID, v)
		}
	}
	return out
}

func (t mrrTable) total(m string) Dec {
	var s Dec
	for _, v := range t[m] {
		s += v
	}
	return s
}

// bridge is the MRR movement of one month.
type bridge struct {
	start, new, expansion, contraction, churn, reactivation, end Dec
}

// bridgeOf splits the change of MRR from the month before into new
// customers, expansion, contraction, churn and reactivation (a customer
// back after a month or more without MRR).
func (t mrrTable) bridgeOf(m string) bridge {
	prev := fin.ShiftMonth(m, -1)
	b := bridge{start: t.total(prev), end: t.total(m)}
	seen := map[string]bool{}
	for mm, cs := range t {
		if mm < prev {
			for cu, v := range cs {
				if v > 0 {
					seen[cu] = true
				}
			}
		}
	}
	cust := map[string]bool{}
	for cu := range t[prev] {
		cust[cu] = true
	}
	for cu := range t[m] {
		cust[cu] = true
	}
	for cu := range cust {
		p, n := t[prev][cu], t[m][cu]
		switch {
		case p == 0 && n > 0 && seen[cu]:
			b.reactivation += n
		case p == 0 && n > 0:
			b.new += n
		case p > 0 && n == 0:
			b.churn -= p
		case n > p:
			b.expansion += n - p
		case n < p:
			b.contraction -= p - n
		}
	}
	return b
}

// retention is NRR and GRR over the 12 months ending at m: the MRR now of
// the customers that had MRR 12 months before, with and without their
// expansion, over their MRR then.
func (t mrrTable) retention(m string) (nrr, grr Dec, ok bool) {
	base := fin.ShiftMonth(m, -12)
	var start, now, kept Dec
	for cu, v := range t[base] {
		if v <= 0 {
			continue
		}
		start += v
		n := t[m][cu]
		now += n
		if n < v {
			kept += n
		} else {
			kept += v
		}
	}
	if start == 0 {
		return 0, 0, false
	}
	return now.Div(start), kept.Div(start), true
}

// teamDebt is what the recurring people items (Recurring with a person)
// expected to be paid by asOf and was not: for each person, the
// occurrences due from the item's start (or the history's) up to asOf
// minus everything the person was paid over the same months, if more
// was due than paid. In the report currency.
func (c *ctx) teamDebt(asOf string) map[string]Dec {
	expected := map[string]Dec{}
	first := map[string]string{}
	histFrom := c.d.Settings.HistoryFrom
	for _, rc := range c.d.Recurring {
		person := rc.Dims[fin.DimPerson]
		if person == "" || !c.inScope(rc.EntityID) || rc.Amount >= 0 {
			continue
		}
		start := rc.Start
		if histFrom != "" && start < histFrom+"-01" {
			start = histFrom + "-01"
		}
		for _, due := range occurrences(rc, start, asOf) {
			expected[person] += rc.Amount.Abs().Mul(c.rate(rc.Currency, c.cur, due))
			if first[person] == "" || due < first[person] {
				first[person] = due
			}
		}
	}
	if len(expected) == 0 {
		return nil
	}
	paid := map[string]Dec{}
	from := ""
	for _, f := range first {
		if from == "" || f < from {
			from = f
		}
	}
	for _, pc := range fin.PeopleCosts(c.d, fin.Month(from), fin.Month(asOf)) {
		if pc.PersonID == "" || !c.inScope(pc.EntityID) || fin.Month(first[pc.PersonID]) > pc.Month {
			continue
		}
		if !c.paidBy(pc, asOf) {
			continue
		}
		paid[pc.PersonID] += c.usdTo(pc.USD, fin.MonthLast(pc.Month))
	}
	out := map[string]Dec{}
	for p, e := range expected {
		if left := e - paid[p]; left > 0 {
			out[p] = left
		}
	}
	return out
}

// paidBy reports whether any source payment of a people-cost row was
// made by asOf.
func (c *ctx) paidBy(pc fin.PersonCost, asOf string) bool {
	for _, id := range pc.Txns {
		if i, ok := c.txnIdx[id]; ok && c.d.Txns[i].Date <= asOf {
			return true
		}
	}
	return false
}

// usdTo converts USD into the report currency at date.
func (c *ctx) usdTo(usd Dec, date string) Dec {
	if c.cur == "USD" {
		return usd
	}
	return usd.Mul(c.rate("USD", c.cur, date))
}

// occurrences lists the due dates of a recurring item from..to
// (inclusive, "YYYY-MM-DD") within its own start and end.
func occurrences(rc fin.Recurring, from, to string) []string {
	if rc.Start > from {
		from = rc.Start
	}
	if rc.End != "" && rc.End < to {
		to = rc.End
	}
	if from > to || from == "" {
		return nil
	}
	var out []string
	if rc.Every == "week" {
		// Day is the weekday 1..7 (Monday 1); walk day by day to the first.
		d := from
		for i := 0; i < 7; i++ {
			if weekday(d) == rc.Day || rc.Day == 0 && i == 0 {
				break
			}
			d = fin.AddDays(d, 1)
		}
		for ; d <= to; d = fin.AddDays(d, 7) {
			out = append(out, d)
		}
		return out
	}
	step := 1
	switch rc.Every {
	case "quarter":
		step = 3
	case "year":
		step = 12
	}
	anchor := fin.Month(rc.Start)
	if anchor == "" {
		anchor = fin.Month(from)
	}
	for m := anchor; m <= fin.Month(to); m = fin.ShiftMonth(m, step) {
		d := dayIn(m, rc.Day)
		if d >= from && d <= to {
			out = append(out, d)
		}
	}
	return out
}

// dayIn is day n of month m, clamped to the month's length (31 → the last
// day); n 0 is the first.
func dayIn(m string, n int) string {
	last := fin.MonthLast(m)
	if n <= 0 {
		return m + "-01"
	}
	d := m + "-" + twoDigits(n)
	if d > last {
		return last
	}
	return d
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}

// weekday is 1 (Monday) .. 7 (Sunday).
func weekday(d string) int {
	// 2024-01-01 was a Monday.
	n := fin.DayDiff("2024-01-01", d) % 7
	if n < 0 {
		n += 7
	}
	return n + 1
}

// headcount is the number of people with a cost in month.
func (c *ctx) headcount(pcs []fin.PersonCost, month string) int {
	seen := map[string]bool{}
	for _, pc := range pcs {
		if pc.Month == month && pc.PersonID != "" && c.inScope(pc.EntityID) && pc.USD > 0 {
			seen[pc.PersonID] = true
		}
	}
	return len(seen)
}

// noteRenewals says which customers count in MRR before their renewal is
// invoiced.
func (c *ctx) noteRenewals() {
	if len(c.renewals) == 0 {
		return
	}
	names := make([]string, 0, len(c.renewals))
	for _, cu := range sortedKeys(c.renewals) {
		names = append(names, c.customerName(cu))
	}
	c.note("MRR of " + fin.Month(c.o.Today) + " counts " + plural(len(names), "customer", "customers") + " whose renewal is not invoiced yet: " + strings.Join(names, ", ") + ".")
}
