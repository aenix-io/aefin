package report

import (
	"fmt"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// InvestorUpdate drafts the monthly investor update for month To in the
// YC style: Metrics filled in from MonthlyPack and Investor (cash, burn,
// runway, revenue, ARR and its bridge, retention, burn multiple,
// receivables, headcount), Highlights, Lowlights and Asks for the owner
// to write (marked "_to write_"), and Team with the headcount change. In
// Markdown, in English.
func InvestorUpdate(d *fin.Dataset, o Options) string {
	o = o.Resolve(d)
	pack := MonthlyPack(d, o)
	io := o
	io.From = fin.ShiftMonth(o.To, -11)
	inv := Investor(d, io)
	k := func(r Report, id string) KPI {
		for _, x := range r.KPIs {
			if x.ID == id {
				return x
			}
		}
		return KPI{Missing: "not computed"}
	}
	cur := pack.Currency
	moneyOf := func(x KPI) string {
		if x.Missing != "" {
			return "n/a"
		}
		return fmtMoney(x.Value, cur)
	}
	monthsOf := func(x KPI) string {
		if x.Missing != "" {
			return "n/a (" + strings.TrimSuffix(x.Missing, ".") + ")"
		}
		return x.Value.Fixed(1) + " months"
	}
	pctOf := func(x KPI) string {
		if x.Missing != "" {
			return "n/a"
		}
		return x.Value.Mul(fin.D(100)).Fixed(0) + "%"
	}
	delta := func(x KPI) string {
		if x.Delta == nil || x.Missing != "" {
			return ""
		}
		sign := "+"
		if *x.Delta < 0 {
			sign = "−"
		}
		return " (" + sign + fmtMoney(x.Delta.Abs(), cur) + " on the month before)"
	}
	name := "the group"
	for _, e := range d.Entities {
		if e.ID == o.Entity {
			name = e.Name
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Investor update, %s\n\n", monthName(o.To))
	fmt.Fprintf(&b, "Figures for %s in %s, %s basis.\n\n", name, cur, o.Basis)

	b.WriteString("## Metrics\n\n")
	cash, gross, net := k(pack, "cash"), k(pack, "gross_burn"), k(pack, "net_burn")
	fmt.Fprintf(&b, "- Cash at the end of the month: %s%s\n", moneyOf(cash), delta(cash))
	fmt.Fprintf(&b, "- Burn: %s gross, %s net\n", moneyOf(gross), moneyOf(net))
	fmt.Fprintf(&b, "- Runway: %s at the current burn, %s at the planned burn\n", monthsOf(k(pack, "runway")), monthsOf(k(pack, "runway_plan")))
	rev := k(pack, "revenue")
	fmt.Fprintf(&b, "- Revenue: %s%s\n", moneyOf(rev), delta(rev))
	arr := k(pack, "arr")
	fmt.Fprintf(&b, "- ARR: %s%s\n", moneyOf(arr), delta(arr))
	for _, t := range pack.Tables {
		if t.ID != "arr_bridge" {
			continue
		}
		var parts []string
		for _, row := range t.Rows {
			if row.Kind != "" || row.Cells["arr"].N == nil || row.Cells["arr"].N.IsZero() {
				continue
			}
			parts = append(parts, strings.ToLower(row.Cells["label"].T)+" "+fmtMoney(*row.Cells["arr"].N, cur))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "- ARR movements: %s\n", strings.Join(parts, ", "))
		}
	}
	fmt.Fprintf(&b, "- Net revenue retention: %s, gross: %s\n", pctOf(k(inv, "nrr")), pctOf(k(inv, "grr")))
	if bm := k(inv, "burn_multiple"); bm.Missing == "" {
		fmt.Fprintf(&b, "- Burn multiple over 12 months: %s\n", bm.Value.Fixed(1))
	}
	if gm := k(inv, "gross_margin"); gm.Missing == "" {
		fmt.Fprintf(&b, "- Gross margin over 12 months: %s\n", pctOf(gm))
	}
	fmt.Fprintf(&b, "- Receivables: %s, of which overdue %s\n", moneyOf(k(pack, "ar_total")), moneyOf(k(pack, "ar_overdue")))
	b.WriteString("\n## Highlights\n\n_to write_\n")
	b.WriteString("\n## Lowlights\n\n_to write_\n")
	b.WriteString("\n## Asks\n\n_to write_\n")
	b.WriteString("\n## Team\n\n")
	hc := k(pack, "headcount")
	change := ""
	if hc.Delta != nil && !hc.Delta.IsZero() {
		change = fmt.Sprintf(" (%+d on the month before)", int(hc.Delta.Float()))
	}
	fmt.Fprintf(&b, "Headcount: %s%s.\n\n_to write_\n", hc.Value.Fixed(0), change)
	return b.String()
}

// fmtMoney writes 1234567.8 USD as "USD 1,234,568".
func fmtMoney(v Dec, cur string) string {
	s := v.Abs().Fixed(0)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	sign := ""
	if v.Round(0) < 0 {
		sign = "−"
	}
	return sign + cur + " " + strings.Join(parts, ",")
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

func monthName(m string) string {
	if len(m) != 7 {
		return m
	}
	var n int
	_, _ = fmt.Sscanf(m[5:], "%d", &n)
	if n < 1 || n > 12 {
		return m
	}
	return monthNames[n-1] + " " + m[:4]
}
