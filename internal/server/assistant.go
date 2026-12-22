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

// AssistantConfig wires the personal assistant: the users' spaces and the
// folder of their proposals and alerts. The assistant itself is each
// user's own Claude on /mcp.
type AssistantConfig struct {
	Spaces assistant.Spaces
	Dir    string
}

// assistantReadTools are the MCP tools a widget may read. Uploads,
// proposals of categories and invoices are left out: widgets only read.
var assistantReadTools = []string{
	"fin_meta", "fin_review_queue", "fin_find_txns", "fin_find_counterparty",
	"fin_report", "fin_investor_update", "fin_close_status",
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

Salaries per person are visible only to administrators: the reports hide them from everyone else, and you must not try to work them out from other figures. Over MCP nobody imports a statement, confirms categories or closes a month: explain how to do that in the interface.`

// assistantPrompts are aefin's own prompt templates for the user's Claude.
var assistantPrompts = []assistant.Prompt{
	{
		Name: "afford", Title: "Can we afford it?",
		Description: "Your Claude checks whether the company can afford a new cost against the runway and the 12-month cash forecast.",
		Args:        []assistant.PromptArg{{Name: "cost", Description: "the cost and its start, e.g. one more engineer at $8k a month from March", Required: true}},
		Text: func(_ assistant.Caller, args map[string]string) (string, error) {
			return "Can we afford this: " + strings.TrimSpace(args["cost"]) + `?

Read fin_meta, then fin_report runway and forecast12m for the group (or the entity that would pay). Add the cost to every forecast month from its start and tell me what the closing cash, the lowest cash and the runway become. List the assumptions (start month, cost per month with or without taxes and benefits, currency, paying entity, that the forecast holds the known invoices, contracts and budget) and answer with a plain yes, no or "yes, until <month>", every figure linked to its report.`, nil
		},
	},
	{
		Name: "month_close", Title: "What blocks the month close",
		Description: "Your Claude lists what stops each entity's last month from closing and where to fix it.",
		Text: func(_ assistant.Caller, _ map[string]string) (string, error) {
			return `For every entity in fin_meta, read fin_close_status for the last month and fin_review_queue. List what blocks the close (unconfirmed lines, missing statements, unpaired transfers), each item linked to the screen where I fix it (/close/<entity>/<month>, /review, /txns?…), and say which entity is closest to closing. If I keep checking this by hand, propose a dashboard with assistant_propose_dashboard or an alert with assistant_propose_rule.`, nil
		},
	},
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
		Name:    "aefin",
		Title:   "aefin",
		About:   assistantAbout,
		Catalog: assistantCatalog,
		Prompts: assistantPrompts,
		Tools: func(ctx context.Context, c assistant.Caller) (assistant.Toolset, error) {
			// Widgets read as an MCP caller: the service refuses it what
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
	return s.callerOf(v), nil
}

// callerOf is a visitor as the assistant's caller, with the display name
// from the access policy.
func (s *Server) callerOf(v service.Visitor) assistant.Caller {
	name := v.Login
	if p, err := s.svc.AccessPolicy(); err == nil {
		if n := p.DisplayNames()[v.Login]; n != "" {
			name = n
		}
	}
	return assistant.Caller{Login: v.Login, Name: name, Read: v.View, Write: v.Edit, Admin: v.Admin}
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

// newAssistant builds aefin's side of the assistant: the users' spaces,
// proposals and alerts; imported statements feed the alert rules.
func (s *Server) newAssistant() *assistant.Assistant {
	c := s.cfg.Assistant
	if c.Spaces == nil {
		c.Spaces = &assistant.MemSpaces{}
	}
	if c.Dir == "" {
		c.Dir = filepath.Join(os.TempDir(), "aefin-assistant")
	}
	mcpURL := ""
	if s.cfg.PublicURL != "" {
		mcpURL = strings.TrimRight(s.cfg.PublicURL, "/") + "/mcp"
	}
	a := assistant.New(assistant.Config{
		Product: s.assistantProduct(),
		Spaces:  c.Spaces,
		Files:   &assistant.Files{Dir: c.Dir},
		MCPURL:  mcpURL,
		Log:     s.cfg.Logger,
	})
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
	return a
}
