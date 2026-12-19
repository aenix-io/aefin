package report

import (
	"github.com/aenix-io/aefin/pkg/fin"
)

// investorMetrics are the numbers of the investor screen and letter.
type investorMetrics struct {
	mt                    mrrTable
	bridges               map[string]bridge
	nrr, grr              Dec
	retentionOK           bool
	burnMultiple          Dec
	burnMultipleOK        bool
	netBurn, netNewARR    Dec
	rev12, revPerHead     Dec
	headcount             int
	streamRev, streamCOGS map[string]Dec
}

func (c *ctx) investorMetrics() investorMetrics {
	months := c.months()
	im := investorMetrics{bridges: map[string]bridge{}, streamRev: map[string]Dec{}, streamCOGS: map[string]Dec{}}
	im.mt = c.mrr(fin.ShiftMonth(c.o.From, -36), c.o.To)
	for _, m := range months {
		im.bridges[m] = im.mt.bridgeOf(m)
	}
	im.nrr, im.grr, im.retentionOK = im.mt.retention(c.o.To)

	_, net := c.burnSeries(months)
	for _, m := range months {
		im.netBurn += net[m]
	}
	im.netNewARR = (im.mt.total(c.o.To) - im.mt.total(fin.ShiftMonth(c.o.From, -1))).Mul(fin.D(12))
	if im.netNewARR > 0 && im.netBurn > 0 {
		im.burnMultiple, im.burnMultipleOK = im.netBurn.Div(im.netNewARR), true
	}

	t12 := fin.ShiftMonth(c.o.To, -11)
	from := c.o.From
	if t12 < from {
		from = t12
	}
	for _, p := range c.postings(c.o.Basis, from, c.o.To) {
		if !inPL(p) {
			continue
		}
		if p.Kind == fin.KindIncome && p.Month >= t12 {
			im.rev12 += p.Amount
		}
		if p.Month < c.o.From {
			continue
		}
		stream := p.Dims[fin.DimStream]
		switch {
		case p.Kind == fin.KindIncome:
			im.streamRev[stream] += p.Amount
		case p.Kind == fin.KindCOGS || p.Dims[fin.DimCostType] == fin.KindCOGS:
			im.streamCOGS[stream] += p.Amount
		}
	}
	im.headcount = c.headcount(fin.PeopleCosts(c.d, c.o.To, c.o.To), c.o.To)
	if im.headcount > 0 {
		im.revPerHead = im.rev12.MulRat(1, int64(im.headcount))
	}
	return im
}

// Investor is the investor metrics: MRR and ARR from recurring invoice
// lines (normalised over their service periods) and signed contracts,
// the MRR bridge of every month (new, expansion, reactivation,
// contraction, churn), net and gross revenue retention over the 12 months
// to To, gross margin by revenue stream (revenue minus the cost of
// revenue carrying the same stream), the burn multiple (net burn of the
// period ÷ net new ARR) and revenue per employee (trailing 12 months ÷
// headcount in To).
func Investor(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("investor", "Investor metrics")
	im := c.investorMetrics()
	months := c.months()

	mt := Table{ID: "mrr", Title: "MRR bridge", Columns: []Column{
		text("month", "Month"), money("start", "Start"), money("new", "New"), money("expansion", "Expansion"),
		money("reactivation", "Reactivation"), money("contraction", "Contraction"), money("churn", "Churn"),
		money("end", "End"), money("arr", "ARR"),
	}}
	mrrS := Series{ID: "mrr", Label: "MRR", Kind: "area"}
	arrS := Series{ID: "arr", Label: "ARR", Kind: "line"}
	for _, m := range months {
		b := im.bridges[m]
		mt.Rows = append(mt.Rows, Row{Key: m, Cells: map[string]Cell{
			"month": Text(m), "start": Num(b.start), "new": Num(b.new), "expansion": Num(b.expansion),
			"reactivation": Num(b.reactivation), "contraction": Num(b.contraction), "churn": Num(b.churn),
			"end": Num(b.end), "arr": Num(b.end.Mul(fin.D(12)))}})
		mrrS.Points = append(mrrS.Points, Point{X: m, Y: b.end})
		arrS.Points = append(arrS.Points, Point{X: m, Y: b.end.Mul(fin.D(12))})
	}

	gm := Table{ID: "gross_margin", Title: "Gross margin by stream", Columns: []Column{
		text("stream", "Stream"), money("revenue", "Revenue"), money("cogs", "Cost of revenue"),
		money("margin", "Gross margin"), {Key: "margin_pct", Label: "Gross margin, %", Kind: ColPct},
	}}
	streams := map[string]bool{}
	for s := range im.streamRev {
		streams[s] = true
	}
	for s := range im.streamCOGS {
		streams[s] = true
	}
	var tr, tc Dec
	for _, s := range sortedKeys(streams) {
		rv, cg := im.streamRev[s], im.streamCOGS[s]
		tr, tc = tr+rv, tc+cg
		name := c.dimName(fin.DimStream, s)
		if s == "" {
			name = "Unassigned"
		}
		gm.Rows = append(gm.Rows, Row{Key: s, Drill: c.drill("dim.stream", s, "from", c.o.From, "to", c.o.To), Cells: map[string]Cell{
			"stream": Text(name), "revenue": Num(rv), "cogs": Num(cg), "margin": Num(rv + cg), "margin_pct": numPtr(pct(rv+cg, rv))}})
	}
	gm.Rows = append(gm.Rows, Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{
		"stream": Text("Total"), "revenue": Num(tr), "cogs": Num(tc), "margin": Num(tr + tc), "margin_pct": numPtr(pct(tr+tc, tr))}})
	r.Tables = []Table{mt, gm}
	r.Series = []Series{mrrS, arrS}

	end := im.mt.total(c.o.To)
	nrr := KPI{ID: "nrr", Label: "Net revenue retention, 12 months", Unit: UnitPct}
	grr := KPI{ID: "grr", Label: "Gross revenue retention, 12 months", Unit: UnitPct}
	if im.retentionOK {
		nrr.Value, grr.Value = im.nrr, im.grr
		if im.nrr < fin.One {
			nrr.Tone = "warn"
		} else {
			nrr.Tone = "good"
		}
	} else {
		nrr.Missing = "No recurring revenue 12 months before " + c.o.To + "."
		grr.Missing = nrr.Missing
	}
	bm := KPI{ID: "burn_multiple", Label: "Burn multiple", Unit: UnitRatio, Hint: "Net burn ÷ net new ARR over the period"}
	if im.burnMultipleOK {
		bm.Value = im.burnMultiple
		switch {
		case im.burnMultiple <= fin.D(1):
			bm.Tone = "good"
		case im.burnMultiple > fin.D(2):
			bm.Tone = "bad"
		default:
			bm.Tone = "warn"
		}
	} else if im.netBurn <= 0 {
		bm.Missing = "No net burn over the period."
	} else {
		bm.Missing = "ARR did not grow over the period."
	}
	rpe := KPI{ID: "revenue_per_employee", Label: "Revenue per employee, 12 months", Value: im.revPerHead, Unit: UnitMoney}
	if im.headcount == 0 {
		rpe.Missing = "Nobody has a cost in " + c.o.To + "."
	}
	mrrHint := "Recurring invoice lines over their service months, and signed contracts, in " + c.o.To
	r.KPIs = []KPI{
		{ID: "mrr", Label: "MRR", Value: end, Unit: UnitMoney, Hint: mrrHint},
		{ID: "arr", Label: "ARR", Value: end.Mul(fin.D(12)), Unit: UnitMoney, Hint: "MRR × 12"},
	}
	if c.cur != "USD" {
		usd := c.mrrIn(c.o.To, c.o.To, "USD").total(c.o.To)
		r.KPIs = append(r.KPIs,
			KPI{ID: "mrr_usd", Label: "MRR in USD", Value: usd, Unit: UnitMoney, Currency: "USD", Hint: "Converted at each invoice's issue date"},
			KPI{ID: "arr_usd", Label: "ARR in USD", Value: usd.Mul(fin.D(12)), Unit: UnitMoney, Currency: "USD", Hint: "MRR in USD × 12"})
	}
	r.KPIs = append(r.KPIs,
		KPI{ID: "net_new_arr", Label: "Net new ARR, period", Value: im.netNewARR, Unit: UnitMoney, Tone: tone(im.netNewARR)},
		nrr, grr, bm, rpe,
	)
	c.noteRenewals()
	if p := pct(tr+tc, tr); p != nil {
		r.KPIs = append(r.KPIs, KPI{ID: "gross_margin", Label: "Gross margin", Value: *p, Unit: UnitPct})
	}
	return c.finish(r)
}
