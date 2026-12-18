package report

import (
	"strconv"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// People is the full cost of each person and team by month, through every
// channel: bank and card payments, the company's own wallets, and chains
// through intermediaries (what an intermediary kept is a row of its own).
// Only admins see amounts per person: for everyone else the person tables
// are left out and the report shows team totals and headcount.
func People(d *fin.Dataset, o Options) Report {
	c := newCtx(d, o)
	r := c.report("people", "People and teams")
	months := c.months()
	var pcs []fin.PersonCost
	for _, pc := range fin.PeopleCosts(c.d, c.o.From, c.o.To) {
		if c.inScope(pc.EntityID) {
			pc.USD = c.usdTo(pc.USD, fin.MonthLast(pc.Month))
			pcs = append(pcs, pc)
		}
	}
	monthCols := func(first ...Column) []Column {
		cols := append([]Column{}, first...)
		for _, m := range months {
			cols = append(cols, money(m, m))
		}
		return append(cols, money("total", "Total"))
	}
	type acc map[string]Dec
	addTo := func(m map[string]acc, key, month string, v Dec) {
		if m[key] == nil {
			m[key] = acc{}
		}
		m[key][month] += v
		m[key]["total"] += v
	}
	persons, teams, channels := map[string]acc{}, map[string]acc{}, map[string]acc{}
	personTeam := map[string]string{}
	var total acc = acc{}
	for _, pc := range pcs {
		team := pc.TeamID
		switch pc.Kind {
		case fin.CostIntermediary:
			team = "_intermediary"
		case fin.CostPerson:
			addTo(persons, pc.PersonID, pc.Month, pc.USD)
			if personTeam[pc.PersonID] == "" {
				personTeam[pc.PersonID] = pc.TeamID
			}
		}
		addTo(teams, team, pc.Month, pc.USD)
		addTo(channels, pc.Channel, pc.Month, pc.USD)
		total[pc.Month] += pc.USD
		total["total"] += pc.USD
	}
	fill := func(row Row, vals acc) Row {
		for _, m := range months {
			row.Cells[m] = Num(vals[m])
		}
		row.Cells["total"] = Num(vals["total"])
		return row
	}

	teamT := Table{ID: "teams", Title: "Cost by team", Columns: monthCols(text("team", "Team"))}
	for _, tm := range sortedKeys(teams) {
		name := c.dimName(fin.DimTeam, tm)
		switch tm {
		case "":
			name = "No team"
		case "_intermediary":
			name = "Kept by intermediaries"
		}
		teamT.Rows = append(teamT.Rows, fill(Row{Key: tm, Drill: c.drill("dim.team", tm, "from", c.o.From, "to", c.o.To), Cells: map[string]Cell{"team": Text(name)}}, teams[tm]))
	}
	teamT.Rows = append(teamT.Rows, fill(Row{Key: "total", Kind: RowTotal, Cells: map[string]Cell{"team": Text("Total")}}, total))

	chT := Table{ID: "channels", Title: "Cost by payment channel", Columns: monthCols(text("channel", "Channel"))}
	for _, ch := range sortedKeys(channels) {
		chT.Rows = append(chT.Rows, fill(Row{Key: ch, Cells: map[string]Cell{"channel": Text(ch)}}, channels[ch]))
	}

	hcT := Table{ID: "headcount", Title: "Headcount", Columns: []Column{text("month", "Month"), {Key: "headcount", Label: "People with a cost", Kind: ColInt}}}
	hcS := Series{ID: "headcount", Label: "Headcount", Kind: "line"}
	costS := Series{ID: "cost", Label: "People cost", Kind: "bar"}
	for _, m := range months {
		n := c.headcount(pcs, m)
		hcT.Rows = append(hcT.Rows, Row{Key: m, Cells: map[string]Cell{"month": Text(m), "headcount": Num(fin.D(int64(n)))}})
		hcS.Points = append(hcS.Points, Point{X: m, Y: fin.D(int64(n))})
		costS.Points = append(costS.Points, Point{X: m, Y: total[m]})
	}
	r.Tables = []Table{teamT, chT, hcT}
	r.Series = []Series{costS, hcS}

	if c.o.Admin {
		pt := Table{ID: "persons", Title: "Cost by person", Columns: monthCols(text("person", "Person"), text("team", "Team"))}
		for _, p := range sortedKeys(persons) {
			pt.Rows = append(pt.Rows, fill(Row{Key: p, Drill: c.drill("dim.person", p, "from", c.o.From, "to", c.o.To), Cells: map[string]Cell{
				"person": Text(c.dimName(fin.DimPerson, p)), "team": Text(c.dimName(fin.DimTeam, personTeam[p]))}}, persons[p]))
		}
		dt := Table{ID: "detail", Title: "Cost lines with their sources", Columns: []Column{
			{Key: "month", Label: "Month", Kind: ColText}, text("person", "Person"), text("team", "Team"), text("kind", "Kind"),
			text("category", "Category"), text("channel", "Channel"), text("chain", "Chain"), money("amount", "Amount"), text("txns", "Transactions")}}
		for i, pc := range pcs {
			dt.Rows = append(dt.Rows, Row{Key: strconv.Itoa(i), Drill: "ids=" + strings.Join(pc.Txns, ","), Cells: map[string]Cell{
				"month": Text(pc.Month), "person": Text(c.dimName(fin.DimPerson, pc.PersonID)), "team": Text(c.dimName(fin.DimTeam, pc.TeamID)),
				"kind": Text(pc.Kind), "category": Text(c.catName(pc.Category)), "channel": Text(pc.Channel), "chain": Text(pc.ChainID),
				"amount": Num(pc.USD), "txns": Text(joinIDs(pc.Txns))}})
		}
		r.Tables = append([]Table{pt}, append(r.Tables, dt)...)
	} else {
		r.Notes = append(r.Notes, "Amounts per person are shown to admins only.")
	}
	last := c.o.To
	r.KPIs = []KPI{
		{ID: "cost", Label: "People cost " + last, Value: total[last], Unit: UnitMoney},
		{ID: "headcount", Label: "Headcount " + last, Value: fin.D(int64(c.headcount(pcs, last))), Unit: UnitCount},
		{ID: "cost_period", Label: "People cost, period", Value: total["total"], Unit: UnitMoney},
	}
	return c.finish(r)
}
