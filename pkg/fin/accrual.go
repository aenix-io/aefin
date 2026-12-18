package fin

import (
	"fmt"
	"time"
)

// MonthAmount is the part of an amount recognised in one month.
type MonthAmount struct {
	Month  string `json:"month"` // YYYY-MM
	Amount Dec    `json:"amount"`
}

const dateLayout = "2006-01-02"

// accDate parses a "YYYY-MM-DD" date; ok is false for anything else.
func accDate(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, s)
	return t, err == nil
}

// DayDiff is the number of days from a to b (b − a), both "YYYY-MM-DD";
// 0 when either is not a date.
func DayDiff(a, b string) int {
	ta, ok1 := accDate(a)
	tb, ok2 := accDate(b)
	if !ok1 || !ok2 {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// AddDays is the date n days after d ("YYYY-MM-DD"); d itself when it is
// not a date.
func AddDays(d string, n int) string {
	t, ok := accDate(d)
	if !ok {
		return d
	}
	return t.AddDate(0, 0, n).Format(dateLayout)
}

// ShiftMonth is the month n months after m ("YYYY-MM"); m itself when it
// is not a month.
func ShiftMonth(m string, n int) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return t.AddDate(0, n, 0).Format("2006-01")
}

// MonthList lists the months from..to inclusive ("YYYY-MM"); empty when
// to is before from or either is not a month.
func MonthList(from, to string) []string {
	f, err1 := time.Parse("2006-01", from)
	t, err2 := time.Parse("2006-01", to)
	if err1 != nil || err2 != nil || t.Before(f) {
		return nil
	}
	var out []string
	for m := f; !m.After(t); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

// MonthFirst is the first day of month m ("2026-03" → "2026-03-01").
func MonthFirst(m string) string { return m + "-01" }

// MonthLast is the last day of month m ("2026-02" → "2026-02-28").
func MonthLast(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return t.AddDate(0, 1, -1).Format(dateLayout)
}

// Spread recognises amount straight-line by days over the service period
// from..to (both inclusive, "YYYY-MM-DD"): each month gets amount × its
// days in the period ÷ the period's days, and the last month takes the
// rounding remainder, so the parts always sum to amount exactly. An
// invalid or reversed period, or an empty to, puts the whole amount in
// from's month.
func Spread(amount Dec, from, to string) []MonthAmount {
	f, okF := accDate(from)
	t, okT := accDate(to)
	if !okF {
		return []MonthAmount{{Month: Month(from), Amount: amount}}
	}
	if !okT || t.Before(f) {
		return []MonthAmount{{Month: Month(from), Amount: amount}}
	}
	total := int64(t.Sub(f).Hours()/24) + 1
	var out []MonthAmount
	var used Dec
	for cur := f; !cur.After(t); {
		monthEnd := time.Date(cur.Year(), cur.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		end := monthEnd
		if t.Before(end) {
			end = t
		}
		days := int64(end.Sub(cur).Hours()/24) + 1
		part := amount.MulRat(days, total)
		out = append(out, MonthAmount{Month: cur.Format("2006-01"), Amount: part})
		used += part
		cur = monthEnd.AddDate(0, 0, 1)
	}
	out[len(out)-1].Amount += amount - used
	return out
}

// Recognize spreads amount over the service period when one is set, and
// otherwise recognises it whole in the month of date (a split or invoice
// line without a period belongs to its own date's month). A period with
// only a start date is recognised in the start's month.
func Recognize(amount Dec, date, from, to string) []MonthAmount {
	if from == "" {
		return []MonthAmount{{Month: Month(date), Amount: amount}}
	}
	if to == "" {
		to = from
	}
	return Spread(amount, from, to)
}

// ServiceMonths is the length of a service period in whole months, for
// normalising a recurring line into MRR: the days of the period divided by
// the average month (30.4375 days), rounded, at least 1. A yearly
// subscription from 2026-01-01 to 2026-12-31 is 12 months.
func ServiceMonths(from, to string) int {
	f, okF := accDate(from)
	t, okT := accDate(to)
	if !okF || !okT || t.Before(f) {
		return 1
	}
	days := t.Sub(f).Hours()/24 + 1
	n := int(days/30.4375 + 0.5)
	if n < 1 {
		n = 1
	}
	return n
}

// CheckServicePeriod validates a split's or invoice line's service period:
// both ends empty, or two dates with the end not before the start.
func CheckServicePeriod(from, to string) error {
	if from == "" && to == "" {
		return nil
	}
	if _, ok := accDate(from); !ok {
		return fmt.Errorf("service period start %q is not a date (YYYY-MM-DD): set it or clear both ends", from)
	}
	if _, ok := accDate(to); !ok {
		return fmt.Errorf("service period end %q is not a date (YYYY-MM-DD): set it or clear both ends", to)
	}
	if to < from {
		return fmt.Errorf("service period ends (%s) before it starts (%s): swap the dates", to, from)
	}
	return nil
}
