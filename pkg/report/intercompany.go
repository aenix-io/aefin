package report

import (
	"fmt"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Intercompany shows both sides of every intercompany pair of the months
// From..To (by the outgoing leg's date) with their USD amounts and the
// difference (what was lost on the way, which consolidation does not
// eliminate), and every transaction with an intercompany category that is
// not in a pair: a mismatch to resolve before the group view is right.
// An entity's view lists the pairs and mismatches it takes part in.
func Intercompany(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("intercompany", "Intercompany")
	r.Currency = "USD"
	txn := func(id string) (fin.Txn, bool) {
		i, ok := c.txnIdx[id]
		if !ok {
			return fin.Txn{}, false
		}
		return c.d.Txns[i], true
	}
	pt := Table{ID: "pairs", Title: "Intercompany pairs", Columns: []Column{
		text("month", "Month"), text("meaning", "Meaning"),
		text("out_entity", "Paid by"), {Key: "out_date", Label: "Paid on", Kind: ColDate}, text("out_amount", "Amount paid"), money("out_usd", "Paid, USD"),
		text("in_entity", "Received by"), {Key: "in_date", Label: "Received on", Kind: ColDate}, text("in_amount", "Amount received"), money("in_usd", "Received, USD"),
		money("difference", "Difference, USD"), money("fee", "Fee, USD"), money("fx", "FX difference, USD"), text("status", "Status"),
	}}
	byMonth := map[string]Dec{}
	paired := map[string]bool{}
	var diffTotal Dec
	nPairs := 0
	for _, p := range c.d.Pairs {
		if p.Kind != fin.PairIntercompany {
			continue
		}
		paired[p.Out], paired[p.In] = true, true
		out, okOut := txn(p.Out)
		in, okIn := txn(p.In)
		m := fin.Month(out.Date)
		if !okOut {
			m = fin.Month(in.Date)
		}
		if m < c.o.From || m > c.o.To || !c.inScope(out.EntityID) && !c.inScope(in.EntityID) {
			continue
		}
		nPairs++
		diff := out.USDAmount + in.USDAmount
		status := "matched"
		switch {
		case !okOut || !okIn:
			status = "a leg is missing"
		case out.EntityID == in.EntityID:
			status = "both legs in one entity: a transfer, not intercompany"
		case diff.Abs() > (p.Fee+p.FXDiff).Abs()+fin.MustDec("0.01"):
			status = "the difference is not explained by the fee and FX"
		}
		diffTotal += diff
		byMonth[m] += out.USDAmount.Abs()
		pt.Rows = append(pt.Rows, Row{Key: p.ID, Drill: "ids=" + p.Out + "," + p.In, Cells: map[string]Cell{
			"month": Text(m), "meaning": Text(p.Meaning),
			"out_entity": Text(c.ents[out.EntityID].Name), "out_date": Text(out.Date), "out_amount": Text(amountText(out)), "out_usd": Num(out.USDAmount),
			"in_entity": Text(c.ents[in.EntityID].Name), "in_date": Text(in.Date), "in_amount": Text(amountText(in)), "in_usd": Num(in.USDAmount),
			"difference": Num(diff), "fee": Num(p.Fee), "fx": Num(p.FXDiff), "status": Text(status),
		}})
	}
	mt := Table{ID: "mismatches", Title: "Intercompany transactions without a pair", Columns: []Column{
		{Key: "date", Label: "Date", Kind: ColDate}, text("entity", "Entity"), text("counterparty", "Counterparty"),
		text("category", "Category"), text("amount", "Amount"), money("usd", "USD"), text("problem", "Problem"),
	}}
	for _, t := range c.d.Txns {
		m := fin.Month(t.Date)
		if paired[t.ID] || !c.inScope(t.EntityID) || m < c.o.From || m > c.o.To {
			continue
		}
		var cats []string
		for _, s := range t.Splits {
			if isICCategory(s.Category) {
				cats = append(cats, c.catName(s.Category))
			}
		}
		if len(cats) == 0 {
			continue
		}
		problem := "no pair: find the other entity's leg and pair them"
		if p := c.pairOf[t.ID]; p != nil {
			problem = fmt.Sprintf("paired as %s, not as intercompany", p.Kind)
		}
		mt.Rows = append(mt.Rows, Row{Key: t.ID, Drill: "ids=" + t.ID, Cells: map[string]Cell{
			"date": Text(t.Date), "entity": Text(c.ents[t.EntityID].Name), "counterparty": Text(firstNonEmpty(c.cps[t.CounterpartyID].Name, t.Counterparty)),
			"category": Text(strings.Join(cats, ", ")), "amount": Text(amountText(t)), "usd": Num(t.USDAmount), "problem": Text(problem),
		}})
	}
	r.Tables = []Table{pt, mt}
	s := Series{ID: "volume", Label: "Intercompany volume", Kind: "bar"}
	for _, m := range c.months() {
		s.Points = append(s.Points, Point{X: m, Y: byMonth[m]})
	}
	r.Series = []Series{s}
	r.KPIs = []KPI{
		{ID: "pairs", Label: "Intercompany pairs", Value: fin.D(int64(nPairs)), Unit: UnitCount},
		{ID: "difference", Label: "Lost between the legs", Value: diffTotal, Unit: UnitMoney},
		{ID: "mismatches", Label: "Without a pair", Value: fin.D(int64(len(mt.Rows))), Unit: UnitCount, Tone: warnIf(len(mt.Rows) > 0)},
	}
	return c.finish(r)
}

func amountText(t fin.Txn) string {
	if t.ID == "" {
		return ""
	}
	return t.Amount.Fixed(2) + " " + t.Currency
}
