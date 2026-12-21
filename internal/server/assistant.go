package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/pkg/platform/assistant"

	"github.com/aenix-io/aefin/internal/mcptools"
	"github.com/aenix-io/aefin/internal/service"
)

// AssistantConfig wires the personal assistant: the model (nil when no
// key is configured), the users' spaces and the conversations' folder.
type AssistantConfig struct {
	Model   assistant.Model
	ModelID string
	Spaces  assistant.Spaces
	Dir     string
}

// assistantReadTools are the MCP tools the assistant may call. Uploads,
// proposals of categories and invoices are left out: the assistant reads,
// and the owner imports, confirms and closes in the browser.
var assistantReadTools = []assistant.ReadTool{
	{Name: "fin_meta", Label: "Reading the entities, accounts and categories"},
	{Name: "fin_review_queue", Label: "Reading the review queue"},
	{Name: "fin_find_txns", Label: "Searching the transactions"},
	{Name: "fin_find_counterparty", Label: "Searching the counterparties"},
	{Name: "fin_report", Label: "Reading a report"},
	{Name: "fin_investor_update", Label: "Drafting the investor update"},
	{Name: "fin_close_status", Label: "Checking the month close"},
}

const assistantAbout = `aefin is the finance portal of Ænix's legal entities: bank, card and wallet statements become transactions (lines) that are categorised, paired and confirmed; invoices, contracts and recurring items feed the forecasts; months are closed per entity.

Which tool answers what:
- fin_meta first: the entities (id, currency), accounts, categories and dimensions; other tools take these ids.
- fin_report with id home, monthly, planfact, pnl, cashflow, forecast13w, forecast12m, runway, customers, investor, intercompany or people; entity empty means the whole group in USD; from and to are months (YYYY-MM); basis cash or accrual.
- fin_find_txns for lines; fin_review_queue for what waits for review; fin_close_status for what blocks closing a month.

A report is JSON with kpis (id, label, value, unit), tables (rows with cells; a cell's number is n) and series (points x, y). The runway report has cash, net_burn_avg (the average net burn), runway (months at the current burn) and runway_plan (at the budget); forecast12m has the closing cash of each month in the series closing and the lowest cash in the KPI lowest.

Whether the company can afford a new cost ("can we hire one more engineer at $8k a month from March"): read runway and forecast12m for the group (or the entity that would pay), then add the new monthly cost to each forecast month from its start and say what the closing cash, the lowest cash and the runway become. State the assumptions you made (the start month, the cost per month with or without taxes and benefits, the currency, which entity pays, that the forecast holds the known invoices, contracts and budget) and give the answer as a plain yes, no or "yes, until <month>".

Links inside aefin (use them for every number):
- a report: /reports/<id> (runway, forecast12m, forecast13w, pnl, cashflow, monthly, planfact, customers, investor, intercompany, people); add ?entity=<entity id>&from=YYYY-MM&to=YYYY-MM when they are not the defaults
- a line: /txns/<line id>; lines by a filter: /txns?entity=<id>&account=<id>&month=YYYY-MM&category=<id>&status=unconfirmed; a KPI's drill is a query string for /txns?
- an invoice: /invoices/<invoice id>; the review queue: /review; the budget: /plan; the month close: /close/<entity id>/<YYYY-MM>; setup: /setup/<section>

Salaries per person are visible only to administrators: the reports hide them from everyone else, and the assistant must not try to work them out from other figures. The assistant cannot import, confirm categories or close months; it explains how to do that in the interface.`

var assistantSuggestions = []string{
	"Can we afford one more engineer at $8k a month from March?",
	"What is our runway at the current burn?",
	"What is waiting for review this month?",
	"Make me a dashboard of cash and runway",
	"Tell me when a statement brings more than $20k in",
	"Show only unconfirmed lines in Transactions by default",
}

var assistantCatalog = assistant.Catalog{
	Sections: []assistant.Option{{ID: "finance", Label: "Finance"}},
	Landings: []assistant.Option{
		{ID: "/", Label: "Home"},
		{ID: "/review", Label: "Review"},
		{ID: "/txns", Label: "Transactions"},
		{ID: "/invoices", Label: "Invoices"},
		{ID: "/reports/monthly", Label: "Reports › Monthly pack"},
		{ID: "/reports/runway", Label: "Reports › Burn and runway"},
		{ID: "/reports/forecast12m", Label: "Reports › Cash forecast, 12 months"},
		{ID: "/plan", Label: "Plan"},
		{ID: "/close", Label: "Close"},
	},
	Screens: []assistant.Screen{
		{
			ID: "txns", Label: "Transactions",
			Filters: []assistant.ScreenFilter{
				{ID: "status", Label: "Status shown by default", Values: []assistant.Option{
					{ID: "unconfirmed", Label: "Unconfirmed"}, {ID: "new", Label: "New"}, {ID: "suggested", Label: "Suggested"}, {ID: "confirmed", Label: "Confirmed"},
				}},
				{ID: "view", Label: "View opened by default", Values: []assistant.Option{
					{ID: "lines", Label: "Lines"}, {ID: "chains", Label: "Chains"}, {ID: "transfers", Label: "Transfers and intercompany"},
				}},
			},
		},
	},
	Events: []assistant.Event{
		{ID: "statement.imported", Label: "A statement is imported", Fields: []assistant.Option{
			{ID: "entity", Label: "Entity id"},
			{ID: "account", Label: "Account id"},
			{ID: "lines", Label: "New lines"},
			{ID: "money_in_usd", Label: "Money in, USD"},
			{ID: "money_out_usd", Label: "Money out, USD"},
		}},
	},
}

func (s *Server) assistantProduct() assistant.Product {
	return assistant.Product{
		Name:        "aefin",
		Title:       "aefin",
		About:       assistantAbout,
		Suggestions: assistantSuggestions,
		Catalog:     assistantCatalog,
		Tools: func(ctx context.Context, c assistant.Caller) (assistant.Toolset, error) {
			// The assistant is an MCP caller: the service refuses it what
			// it refuses Claude over MCP (closing, confirming).
			v := service.Visitor{Login: c.Login, Name: c.Name, View: c.Read, Edit: c.Write, Admin: c.Admin, MCP: true}
			srv := mcp.NewServer(&mcp.Implementation{Name: "aefin", Version: "1"}, nil)
			mcptools.AddTools(srv, s.svc, func(context.Context) (service.Visitor, error) { return v, nil })
			return assistant.MCPTools(ctx, srv, assistantReadTools)
		},
	}
}

func (s *Server) assistantCaller(r *http.Request) (assistant.Caller, error) {
	v, err := s.visitor(r)
	if err != nil {
		return assistant.Caller{}, err
	}
	if !v.View {
		return assistant.Caller{}, errors.New("view access required")
	}
	name := v.Login
	if p, err := s.svc.AccessPolicy(); err == nil {
		if n := p.DisplayNames()[v.Login]; n != "" {
			name = n
		}
	}
	return assistant.Caller{Login: v.Login, Name: name, Read: v.View, Write: v.Edit, Admin: v.Admin}, nil
}

// canRead tells whether a user of the policy still has access, so an
// alert reaches only users who can open what it links to.
func (s *Server) canRead(login string) bool {
	if s.cfg.DevLogin != "" && login == s.cfg.DevLogin {
		return true
	}
	p, err := s.svc.AccessPolicy()
	if err != nil {
		return false
	}
	if u, ok := p.Users[login]; ok {
		var emails []string
		for _, e := range u.Emails {
			emails = append(emails, strings.ToLower(e))
		}
		principal := ""
		if u.GitHub != "" {
			principal = "github:" + strings.ToLower(u.GitHub)
		}
		return p.Resolve(principal, emails, nil, s.cfg.Admins).View
	}
	return p.Resolve("github:"+strings.ToLower(login), nil, nil, s.cfg.Admins).View
}

func (s *Server) registerAssistant(mux *http.ServeMux) {
	c := s.cfg.Assistant
	if c.Spaces == nil {
		c.Spaces = &assistant.MemSpaces{}
	}
	if c.Dir == "" {
		c.Dir = filepath.Join(os.TempDir(), "aefin-assistant")
	}
	a := assistant.New(assistant.Config{
		Product: s.assistantProduct(),
		Model:   c.Model,
		ModelID: c.ModelID,
		Spaces:  c.Spaces,
		Files:   &assistant.Files{Dir: c.Dir},
		Log:     s.cfg.Logger,
	})
	a.Register(mux, s.assistantCaller)
	prev := s.svc.Event
	s.svc.Event = func(e service.Event) {
		if prev != nil {
			prev(e)
		}
		// A statement is news about the money, not about who uploaded
		// it (often the owner, or Claude acting for them): the uploader
		// is told too.
		go a.Notify(assistant.Occurrence{Event: e.Kind, Title: e.Title, Link: e.Link, Fields: e.Fields, Actor: e.Actor, Self: true}, s.canRead)
	}
}
