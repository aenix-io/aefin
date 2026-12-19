package server

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/assistant"
)

// DemoAssistant is the scripted model of --dev-assistant-fake: it calls
// aefin's real tools over the local data, so the panel, the proposals,
// the dashboards and the settings can be shown and tested without the
// Claude API. It is never used with a real key.
func DemoAssistant() assistant.Model {
	return assistant.NewDemoModel([]assistant.DemoRule{
		{
			Match: []string{"afford", "hire"},
			Calls: []assistant.DemoCall{
				{Tool: "fin_report", Input: map[string]any{"id": "runway"}},
				{Tool: "fin_report", Input: map[string]any{"id": "forecast12m"}},
			},
			Answer: affordAnswer,
		},
		{
			Match: []string{"dashboard"},
			Calls: []assistant.DemoCall{{Tool: "propose_dashboard", Input: map[string]any{"dashboard": map[string]any{
				"id": "cash-and-runway", "name": "Cash and runway", "pinned": true,
				"widgets": []map[string]any{
					{"id": "cash", "kind": "kpi", "title": "Cash", "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "runway"}, "path": "kpis"}, "filters": []map[string]any{{"field": "id", "op": "eq", "value": "cash"}}, "agg": "sum", "field": "value", "format": "money", "link": "/reports/runway"},
					{"id": "burn", "kind": "kpi", "title": "Average net burn", "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "runway"}, "path": "kpis"}, "filters": []map[string]any{{"field": "id", "op": "eq", "value": "net_burn_avg"}}, "agg": "sum", "field": "value", "format": "money", "link": "/reports/runway"},
					{"id": "runway", "kind": "kpi", "title": "Runway, months", "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "runway"}, "path": "kpis"}, "filters": []map[string]any{{"field": "id", "op": "eq", "value": "runway"}}, "agg": "sum", "field": "value", "link": "/reports/runway"},
					{"id": "forecast", "kind": "chart", "title": "Closing cash, next 12 months", "size": "l", "chart": "line", "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "forecast12m"}, "path": "series.0.points"}, "x": "x", "field": "y", "format": "money", "link": "/reports/forecast12m"},
				},
			}}}},
			Answer: func([]string) string {
				return "I prepared the dashboard **Cash and runway**: the cash, the average net burn, the runway and the closing cash of the next 12 months. Apply it to save it under My dashboards and pin it to the sidebar."
			},
		},
		{
			Match: []string{"tell me when", "notify", "alert"},
			Calls: []assistant.DemoCall{{Tool: "propose_alert_rule", Input: map[string]any{"rule": map[string]any{
				"id": "big-money-in", "name": "A statement brings more than $20k in", "event": "statement.imported",
				"conditions": []map[string]any{{"field": "money_in_usd", "op": "gt", "value": 20000}},
			}}}},
			Answer: func([]string) string {
				return "I prepared the rule: when an imported statement brings more than 20,000 USD in, you get an alert in the assistant's Alerts tab. Apply it to switch it on."
			},
		},
		{
			Match: []string{"by default", "landing", "only unconfirmed", "show only"},
			Calls: []assistant.DemoCall{{Tool: "propose_preferences", Input: map[string]any{
				"summary": "Open Transactions on unconfirmed lines by default",
				"patch":   map[string]any{"screens": map[string]any{"txns": map[string]any{"filters": map[string]any{"status": "unconfirmed"}}}},
			}}},
			Answer: func([]string) string {
				return "I prepared the change: Transactions will open on **unconfirmed** lines. Apply it; you can undo it in My settings."
			},
		},
		{
			Match: []string{"runway", "burn"},
			Calls: []assistant.DemoCall{{Tool: "fin_report", Input: map[string]any{"id": "runway"}}},
			Answer: func(r []string) string {
				rep := demoReport(r[0])
				cash, avg, runway := rep.kpi("cash"), rep.kpi("net_burn_avg"), rep.kpi("runway")
				if avg <= 0 {
					return fmt.Sprintf("The group holds [%s USD](/reports/runway) and has no net burn on average, so the cash does not run out at the current pace.", amount(cash))
				}
				return fmt.Sprintf("The group holds [%s USD](/reports/runway) and burns [%s USD a month](/reports/runway) on average, so the runway is **%.1f months** at the current burn.", amount(cash), amount(avg), runway)
			},
		},
		{
			Match: []string{"review", "waiting"},
			Calls: []assistant.DemoCall{{Tool: "fin_review_queue", Input: map[string]any{}}},
			Answer: func(r []string) string {
				v := assistant.DemoValue(r[0])
				n := 0
				if m, ok := v.(map[string]any); ok {
					for _, x := range m {
						if l, ok := x.([]any); ok {
							n += len(l)
						}
					}
				}
				if l, ok := v.([]any); ok {
					n = len(l)
				}
				if n == 0 {
					return "Nothing waits for review: every imported line is confirmed. See [Review](/review)."
				}
				return fmt.Sprintf("**%d lines** wait for review; open [Review](/review) to confirm them.", n)
			},
		},
	}, "This is the demo model of a local run: it knows a few scripted questions (can we afford a hire, the runway, what waits for review, make a dashboard, tell me when money comes in, show unconfirmed lines by default). Connect the Claude API key for real answers.")
}

type demoRep struct{ m map[string]any }

func demoReport(raw string) demoRep {
	m, _ := assistant.DemoValue(raw).(map[string]any)
	return demoRep{m}
}

func (r demoRep) kpi(id string) float64 {
	list, _ := r.m["kpis"].([]any)
	for _, x := range list {
		k, _ := x.(map[string]any)
		if k["id"] == id {
			s, _ := k["value"].(string)
			f, _ := strconv.ParseFloat(s, 64)
			return f
		}
	}
	return 0
}

// closing is the forecast's closing cash by month.
func (r demoRep) closing() ([]string, []float64) {
	series, _ := r.m["series"].([]any)
	for _, x := range series {
		s, _ := x.(map[string]any)
		if s["id"] != "closing" {
			continue
		}
		pts, _ := s["points"].([]any)
		var months []string
		var vals []float64
		for _, p := range pts {
			pm, _ := p.(map[string]any)
			m, _ := pm["x"].(string)
			var v float64
			switch y := pm["y"].(type) {
			case string:
				v, _ = strconv.ParseFloat(y, 64)
			case float64:
				v = y
			}
			months, vals = append(months, m), append(vals, v)
		}
		return months, vals
	}
	return nil, nil
}

var (
	costRe  = regexp.MustCompile(`\$\s?(\d+(?:[.,]\d+)?)\s*(k|K)?`)
	monthRe = regexp.MustCompile(`(?i)\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\b`)
)

var monthNo = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

// affordAnswer reads the question the demo rule kept in its first result
// and answers with the forecast after the new monthly cost.
func affordAnswer(r []string) string {
	rw, fc := demoReport(r[0]), demoReport(r[1])
	q := ""
	if len(r) > 2 {
		q = r[2]
	}
	cost := 8000.0
	if m := costRe.FindStringSubmatch(q); m != nil {
		cost, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if m[2] != "" {
			cost *= 1000
		}
	}
	months, closing := fc.closing()
	start := 0
	if m := monthRe.FindStringSubmatch(q); m != nil {
		want := monthNo[strings.ToLower(m[1][:3])]
		for i, mm := range months {
			if len(mm) == 7 && mm[5:] == fmt.Sprintf("%02d", want) {
				start = i
				break
			}
		}
	}
	cash, avg := rw.kpi("cash"), rw.kpi("net_burn_avg")
	var b strings.Builder
	startMonth := "now"
	if start < len(months) {
		startMonth = months[start]
	}
	fmt.Fprintf(&b, "I added **%s USD a month** from %s to the [12-month cash forecast](/reports/forecast12m).\n\n", amount(cost), startMonth)
	lowest, lowAt, out := math.Inf(1), "", ""
	if len(months) > 0 {
		b.WriteString("| Month | Closing cash now | With the new cost |\n|---|--:|--:|\n")
		for i, mm := range months {
			extra := 0.0
			if i >= start {
				extra = cost * float64(i-start+1)
			}
			after := closing[i] - extra
			fmt.Fprintf(&b, "| %s | %s | %s |\n", mm, amount(closing[i]), amount(after))
			if after < lowest {
				lowest, lowAt = after, mm
			}
			if after < 0 && out == "" {
				out = mm
			}
		}
		b.WriteString("\n")
	}
	switch {
	case len(months) == 0:
		b.WriteString("The forecast has no months yet: import statements and set the budget first, then ask again.\n")
	case out != "":
		fmt.Fprintf(&b, "**No**: with the new cost the cash runs out in %s.\n", out)
	default:
		fmt.Fprintf(&b, "**Yes**: the lowest cash with the new cost is %s USD in %s.\n", amount(lowest), lowAt)
	}
	if avg+cost > 0 {
		fmt.Fprintf(&b, "\nAt the [current burn](/reports/runway) of %s USD a month plus the new cost, the cash of %s USD lasts %.1f months.", amount(avg), amount(cash), cash/(avg+cost))
	}
	b.WriteString("\n\nAssumptions: the cost is the full monthly cost to the company in USD, paid by the group from the start month; the forecast holds the known invoices, contracts, recurring items and the budget, and nothing else changes.")
	return b.String()
}

func amount(f float64) string {
	neg := f < 0
	s := strconv.FormatFloat(math.Abs(math.Round(f)), 'f', 0, 64)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "−" + string(out)
	}
	return string(out)
}
