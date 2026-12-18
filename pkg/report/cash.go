package report

import (
	"sort"

	"github.com/aenix-io/aefin/pkg/fin"
)

// ledger is an account's movements by date with running sums.
type ledger struct {
	dates []string
	cum   []Dec
}

func (c *ctx) ledgerOf(account string) *ledger {
	if c.ledgers == nil {
		c.ledgers = map[string]*ledger{}
		type mv struct {
			date string
			amt  Dec
		}
		by := map[string][]mv{}
		for _, t := range c.d.Txns {
			a := c.accts[t.AccountID]
			if a.OpeningDate != "" && t.Date < a.OpeningDate {
				continue // before the opening balance: already in it
			}
			by[t.AccountID] = append(by[t.AccountID], mv{t.Date, t.Amount})
		}
		for id, ms := range by {
			sort.SliceStable(ms, func(i, j int) bool { return ms[i].date < ms[j].date })
			l := &ledger{}
			var run Dec
			for _, m := range ms {
				run += m.amt
				l.dates = append(l.dates, m.date)
				l.cum = append(l.cum, run)
			}
			c.ledgers[id] = l
		}
	}
	if l := c.ledgers[account]; l != nil {
		return l
	}
	return &ledger{}
}

// balance is an account's balance at the end of date, in its currency:
// the opening balance plus every movement up to date.
func (c *ctx) balance(a fin.Account, date string) Dec {
	var b Dec
	if a.OpeningDate == "" || a.OpeningDate <= date {
		b = a.Opening
	}
	l := c.ledgerOf(a.ID)
	i := sort.Search(len(l.dates), func(i int) bool { return l.dates[i] > date })
	if i > 0 {
		b += l.cum[i-1]
	}
	return b
}

// closed reports whether entity's month is closed (and not reopened).
func (c *ctx) closed(entity, month string) *fin.Close {
	cl := c.closes[entity+"/"+month]
	if cl == nil || cl.Open {
		return nil
	}
	return cl
}

// accountValue is an account's balance at the end of date in quote: the
// closing balance of a closed month at its month end (valued as the close
// recorded it), otherwise opening + movements at the rate of date.
func (c *ctx) accountValue(a fin.Account, date, quote string) Dec {
	if date == fin.MonthLast(fin.Month(date)) {
		if cl := c.closed(a.EntityID, fin.Month(date)); cl != nil {
			for _, b := range cl.Balances {
				if b.AccountID != a.ID {
					continue
				}
				switch quote {
				case "USD":
					if b.USD != 0 || b.Statement == 0 {
						return b.USD
					}
				case c.ents[a.EntityID].Currency:
					if b.EntityAmount != 0 || b.Statement == 0 {
						return b.EntityAmount
					}
				}
				return b.Statement.Mul(c.rate(a.Currency, quote, date))
			}
		}
	}
	bal := c.balance(a, date)
	if bal == 0 {
		return 0
	}
	return bal.Mul(c.rate(a.Currency, quote, date))
}

// cashAt is the cash of each entity in scope at the end of date, in quote,
// and their total.
func (c *ctx) cashAt(date, quote string) (map[string]Dec, Dec) {
	per := map[string]Dec{}
	var total Dec
	for _, a := range c.d.Accounts {
		if !c.inScope(a.EntityID) {
			continue
		}
		if a.OpeningDate != "" && a.OpeningDate > date {
			continue
		}
		v := c.accountValue(a, date, quote)
		per[a.EntityID] += v
		total += v
	}
	return per, total
}

// cashMonthEnd is the cash at the end of month in the report currency.
func (c *ctx) cashMonthEnd(month string) Dec {
	_, t := c.cashAt(fin.MonthLast(month), c.cur)
	return t
}

// burn is the gross and net burn of a month in the report currency: gross
// is the operating cash that went out (plus what transfers lost in fees and
// FX), net is gross minus the operating cash that came in. Transfers,
// exchanges, financing, investing and, in the group, intercompany legs
// are left out.
func (c *ctx) burn(ps []posting, month string) (gross, net Dec) {
	var in Dec
	for _, p := range ps {
		if p.Month != month || p.Elim {
			continue
		}
		if p.Source == srcPair {
			gross -= p.Amount
			continue
		}
		if p.Source != srcTxn || p.Internal || p.Class != fin.CashOperating {
			continue
		}
		if p.Amount < 0 {
			gross -= p.Amount
		} else {
			in += p.Amount
		}
	}
	return gross, gross - in
}

// burnSeries is the gross and net burn of each month.
func (c *ctx) burnSeries(months []string) (gross, net map[string]Dec) {
	gross, net = map[string]Dec{}, map[string]Dec{}
	if len(months) == 0 {
		return
	}
	ps := c.postings(BasisCash, months[0], months[len(months)-1])
	byMonth := map[string][]posting{}
	for _, p := range ps {
		byMonth[p.Month] = append(byMonth[p.Month], p)
	}
	for _, m := range months {
		gross[m], net[m] = c.burn(byMonth[m], m)
	}
	return
}

// trailing is the average of the n months ending at month.
func trailing(series map[string]Dec, month string, n int) Dec {
	if n <= 0 {
		return 0
	}
	var s Dec
	for i := 0; i < n; i++ {
		s += series[fin.ShiftMonth(month, -i)]
	}
	return s.MulRat(1, int64(n))
}

// runwayMonths divides cash by a monthly net burn; ok is false when
// nothing burns.
func runwayMonths(cash, netBurn Dec) (Dec, bool) {
	if netBurn <= 0 {
		return 0, false
	}
	if cash <= 0 {
		return 0, true
	}
	return cash.Div(netBurn), true
}

// runwayWindow is the trailing window of the runway ending with month
// last (Settings, default 3), shortened to the months aefin holds: in the
// first month of history the average is that month alone, not a third of
// it.
func (c *ctx) runwayWindow(last string) int {
	n := 3
	if c.d.Settings.RunwayMonths > 0 {
		n = c.d.Settings.RunwayMonths
	}
	if start := c.historyStart(); start != "" && start <= last {
		if k := len(fin.MonthList(start, last)); k < n {
			n = k
		}
	}
	return n
}

// historyStart is the first month any entity in scope holds: its own
// history start, else the settings'.
func (c *ctx) historyStart() string {
	out := ""
	for _, id := range c.entityIDs() {
		m := c.ents[id].HistoryFrom
		if m == "" {
			m = c.d.Settings.HistoryFrom
		}
		if m != "" && (out == "" || m < out) {
			out = m
		}
	}
	return out
}

// plannedNet is the net burn the active budgets plan for each month (the
// operating categories: income, COGS, expenses, taxes), in the report
// currency.
func (c *ctx) plannedNet(months []string) map[string]Dec {
	out := map[string]Dec{}
	want := map[string]bool{}
	for _, m := range months {
		want[m] = true
	}
	for _, b := range c.activeBudgets(c.o.Version) {
		cur := c.ents[b.EntityID].Currency
		for _, l := range b.Lines {
			if !want[l.Month] {
				continue
			}
			switch c.kind[l.Category] {
			case fin.KindIncome, fin.KindCOGS, fin.KindExpense, fin.KindTax:
			default:
				continue
			}
			amt := l.Amount
			if cur != c.cur {
				amt = amt.Mul(c.monthEndRate(cur, c.cur, l.Month))
			}
			out[l.Month] -= amt
		}
	}
	return out
}

// activeBudgets are the budgets in scope of the named version, or the
// active ones when version is "".
func (c *ctx) activeBudgets(version string) []fin.Budget {
	var out []fin.Budget
	for _, b := range c.d.Budgets {
		if !c.inScope(b.EntityID) {
			continue
		}
		if version != "" && b.Name != version && b.ID != version {
			continue
		}
		if version == "" && !b.Active {
			continue
		}
		out = append(out, b)
	}
	return out
}

// runwayAtPlan walks the cash forward month by month from after month
// with the planned net burn; it returns the months until the cash runs
// out (fractional in the last month) and the cash-out month. When the
// budget ends first, ok is false and out is the budget's last month.
func (c *ctx) runwayAtPlan(cash Dec, month string) (months Dec, out string, ok bool) {
	var plan []string
	for i := 1; i <= 60; i++ {
		plan = append(plan, fin.ShiftMonth(month, i))
	}
	net := c.plannedNet(plan)
	left := cash
	last := ""
	for i, m := range plan {
		b, has := net[m]
		if !has {
			return 0, last, false
		}
		last = m
		if b > 0 && left <= b {
			return fin.D(int64(i)) + left.Div(b), m, true
		}
		left -= b
	}
	return 0, last, false
}

// planMissing explains a runway at plan that could not be computed.
func planMissing(month, lastBudget string) string {
	if lastBudget == "" {
		return "There is no active budget after " + month + ": add the next months to see the runway at plan."
	}
	return "The cash lasts beyond the budget's last month, " + lastBudget + "."
}
