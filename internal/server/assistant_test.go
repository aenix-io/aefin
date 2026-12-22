package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aeman/pkg/gitstore"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"

	"github.com/aenix-io/aefin/internal/service"
	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

type noRates struct{}

func (noRates) Fetch(context.Context, string, string, string) ([]fin.Rate, error) {
	return nil, fmt.Errorf("no network in tests")
}

type finWorld struct {
	srv *httptest.Server
	s   *Server
	svc *service.Service
	st  *store.Store
}

// newFinWorld is aefin over an empty data repository with one invented
// entity and account, signed in as the dev owner, on a real socket: the
// UI calls the HTTP API and the owner's Claude calls /mcp.
func newFinWorld(t *testing.T) finWorld {
	t.Helper()
	remote := filepath.Join(t.TempDir(), "data.git")
	if _, err := git.PlainInit(remote, true); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(context.Background(), store.Options{
		Dir: filepath.Join(t.TempDir(), "clone"), Remote: gitstore.Remote{URL: remote},
		Git: gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}},
		Log: log, Init: service.Initial(),
	})
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc := service.New(st, blobs, log, func() time.Time { return now })
	svc.Rates = noRates{}
	owner := service.Visitor{Login: "owner", View: true, Edit: true, Admin: true}
	if _, _, err := svc.PutEntity(owner, fin.Entity{ID: "t-inc", Name: "Example Holdings Inc", Kind: fin.EntityCorporation, Country: "US", Currency: "USD", RateSource: fin.RateECB, Chart: "us", HistoryFrom: "2026-11", RegID: "00-0000000"}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PutAccount(owner, fin.Account{ID: "t-inc-wise", EntityID: "t-inc", Name: "Wise USD", Kind: fin.AccountProcessor, Currency: "USD", Bank: "Wise"}, true); err != nil {
		t.Fatal(err)
	}
	cfg := Config{DevLogin: "owner", PublicURL: "https://fin.test", Logger: log, UI: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	cfg.Assistant = AssistantConfig{Spaces: &assistant.GitSpaces{DB: st.DB()}, Dir: t.TempDir()}
	s := New(cfg, svc)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return finWorld{srv: srv, s: s, svc: svc, st: st}
}

func (w finWorld) do(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	rd := strings.NewReader("")
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	r, _ := http.NewRequest(method, w.srv.URL+path, rd)
	r.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (w finWorld) json(t *testing.T, method, path string, body any, want int) map[string]any {
	t.Helper()
	resp := w.do(t, method, path, body)
	defer resp.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: %d, want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	return out
}

// claude is the owner's own Claude connected to /mcp (the dev login
// stands in for the OAuth token).
func (w finWorld) claude(t *testing.T) *mcp.ClientSession {
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "claude", Version: "1"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: w.srv.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// propose calls a propose tool and returns the proposal's id.
func propose(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("%s: %s", tool, text)
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(text), &out); err != nil || out["proposal_id"] == "" {
		t.Fatalf("%s: %s", tool, text)
	}
	return out["proposal_id"]
}

func (w finWorld) importWise(t *testing.T) service.ImportResult {
	t.Helper()
	data, err := os.ReadFile("../api/testdata/firstmonth/inc_usd_wise_2026-11.csv")
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.svc.Import(context.Background(), service.Visitor{Login: "owner", View: true, Edit: true, Admin: true},
		service.ImportRequest{FileName: "inc_usd_wise_2026-11.csv", Data: data, Account: "t-inc-wise"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestAssistantStatus: the UI learns the MCP address and aefin's prompts;
// the old chat route is gone and the rest of aefin works.
func TestAssistantStatus(t *testing.T) {
	w := newFinWorld(t)
	st := w.json(t, "GET", "/api/assistant/status", nil, 200)
	if st["product"] != "aefin" || st["mcp_url"] != "https://fin.test/mcp" {
		t.Fatalf("status: %v", st)
	}
	var prompts []string
	for _, p := range st["prompts"].([]any) {
		prompts = append(prompts, p.(map[string]any)["name"].(string))
	}
	for _, want := range []string{"dashboard", "weekly_audit", "company_audit", "afford", "month_close"} {
		if !slices.Contains(prompts, want) {
			t.Fatalf("%s missing from %v", want, prompts)
		}
	}
	w.json(t, "POST", "/api/assistant/ask", map[string]any{"text": "hi"}, 404)
	w.json(t, "GET", "/api/assistant/space", nil, 200)
	w.json(t, "GET", "/api/meta", nil, 200)
}

// TestAssistantReadsOnlyWithTheCallersRights: the assistant gets the read
// tools only (no upload, no proposal of categories, no invoice), and a
// report through it hides the amounts per person from a non-admin as the
// screen does.
func TestAssistantReadsOnlyWithTheCallersRights(t *testing.T) {
	w := newFinWorld(t)
	p := w.s.assistantProduct()
	if len(p.Actions) != 0 {
		t.Fatalf("aefin offers no write action, got %v", p.Actions)
	}
	people := func(c assistant.Caller) map[string]any {
		set, err := p.Tools(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		defer set.Close()
		var names []string
		var report assistant.Tool
		for _, tl := range set.Tools {
			names = append(names, tl.Name)
			if tl.Name == "fin_report" {
				report = tl
			}
		}
		slices.Sort(names)
		want := []string{"fin_close_status", "fin_find_counterparty", "fin_find_txns", "fin_investor_update", "fin_meta", "fin_report", "fin_review_queue"}
		if !slices.Equal(names, want) {
			t.Fatalf("tools %v, want %v", names, want)
		}
		v, err := report.Run(context.Background(), json.RawMessage(`{"id":"people","from":"2026-11","to":"2026-11"}`))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	tables := func(m map[string]any) []string {
		var ids []string
		for _, x := range m["tables"].([]any) {
			ids = append(ids, x.(map[string]any)["id"].(string))
		}
		return ids
	}
	admin := people(assistant.Caller{Login: "owner", Read: true, Write: true, Admin: true})
	viewer := people(assistant.Caller{Login: "viewer", Read: true})
	if !slices.Contains(tables(admin), "persons") {
		t.Fatalf("an admin sees the cost by person: %v", tables(admin))
	}
	if slices.Contains(tables(viewer), "persons") || slices.Contains(tables(viewer), "detail") {
		t.Fatalf("a viewer must not see the cost by person through the assistant: %v", tables(viewer))
	}
}

// TestAssistantEndToEnd drives the owner's Claude over the real /mcp: it
// reads the reports, gets aefin's prompts, and its proposals of a
// dashboard, a preference and an alert rule are applied in the UI's API;
// the dashboard is evaluated, the preference undone and the alert fires
// when a statement is imported.
func TestAssistantEndToEnd(t *testing.T) {
	w := newFinWorld(t)
	w.importWise(t)
	cs := w.claude(t)
	ctx := context.Background()

	if res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "fin_report", Arguments: map[string]any{"id": "runway"}}); err != nil || res.IsError {
		t.Fatalf("the runway over MCP: %v", err)
	}
	pr, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "afford", Arguments: map[string]string{"cost": "one more engineer at $8k a month from March"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := pr.Messages[0].Content.(*mcp.TextContent).Text; !strings.Contains(text, "one more engineer") || !strings.Contains(text, "fin_report runway and forecast12m") {
		t.Fatalf("the afford prompt: %s", text)
	}

	// A dashboard: proposed, applied, evaluated.
	kpi := func(id, title, kpi string) map[string]any {
		return map[string]any{"id": id, "kind": "kpi", "title": title, "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "runway"}, "path": "kpis"}, "filters": []map[string]any{{"field": "id", "op": "eq", "value": kpi}}, "agg": "sum", "field": "value", "format": "money", "link": "/reports/runway"}
	}
	id := propose(t, cs, "assistant_propose_dashboard", map[string]any{"dashboard": map[string]any{
		"id": "cash-and-runway", "name": "Cash and runway", "pinned": true,
		"widgets": []map[string]any{
			kpi("cash", "Cash", "cash"), kpi("burn", "Average net burn", "net_burn_avg"), kpi("runway", "Runway, months", "runway"),
			{"id": "forecast", "kind": "chart", "title": "Closing cash, next 12 months", "size": "l", "chart": "line", "source": map[string]any{"tool": "fin_report", "args": map[string]any{"id": "forecast12m"}, "path": "series.0.points"}, "x": "x", "field": "y", "format": "money", "link": "/reports/forecast12m"},
		},
	}, "reason": "You open Burn and runway and the 12-month forecast every Monday."})
	if sp := w.json(t, "GET", "/api/assistant/space", nil, 200); len(sp["dashboards"].([]any)) != 0 {
		t.Fatal("a proposal changed the space before Apply")
	}
	w.json(t, "POST", "/api/assistant/proposals/"+id+"/apply", nil, 200)
	w.json(t, "POST", "/api/assistant/proposals/"+id+"/apply", nil, 409)
	data := w.json(t, "GET", "/api/assistant/dashboards/cash-and-runway/data", nil, 200)
	widgets := data["widgets"].([]any)
	if len(widgets) != 4 {
		t.Fatalf("widgets %v", widgets)
	}
	for _, x := range widgets {
		wd := x.(map[string]any)
		if e, _ := wd["error"].(string); e != "" {
			t.Fatalf("widget %v: %s", wd["id"], e)
		}
	}
	cash := widgets[0].(map[string]any)
	if cash["value"] == nil || cash["link"] != "/reports/runway" {
		t.Fatalf("the cash KPI: %v", cash)
	}
	if pts, _ := widgets[3].(map[string]any)["points"].([]any); len(pts) != 12 {
		t.Fatalf("the forecast has %d points", len(pts))
	}

	// A preference: applied, then undone.
	id = propose(t, cs, "assistant_propose_prefs", map[string]any{"summary": "Show unconfirmed lines in Transactions by default", "patch": map[string]any{"screens": map[string]any{"txns": map[string]any{"filters": map[string]any{"status": "unconfirmed"}}}}})
	out := w.json(t, "POST", "/api/assistant/proposals/"+id+"/apply", nil, 200)
	change := out["change"].(map[string]any)["id"].(string)
	space := w.json(t, "GET", "/api/assistant/space", nil, 200)
	if got := fmt.Sprint(space["prefs"]); !strings.Contains(got, "unconfirmed") {
		t.Fatalf("prefs %s", got)
	}
	w.json(t, "POST", "/api/assistant/changes/"+change+"/undo", nil, 200)
	space = w.json(t, "GET", "/api/assistant/space", nil, 200)
	if got := fmt.Sprint(space["prefs"]); strings.Contains(got, "unconfirmed") {
		t.Fatalf("the undo left %s", got)
	}

	// An alert rule, then a statement with money in: the alert arrives.
	id = propose(t, cs, "assistant_propose_rule", map[string]any{"rule": map[string]any{
		"id": "big-money-in", "name": "A statement brings more than $20k in", "event": "statement.imported",
		"conditions": []map[string]any{{"field": "money_in_usd", "op": "gt", "value": 20000}},
	}})
	w.json(t, "POST", "/api/assistant/proposals/"+id+"/apply", nil, 200)
	w.importBig(t)
	deadline := time.Now().Add(5 * time.Second)
	for {
		al := w.json(t, "GET", "/api/assistant/alerts", nil, 200)
		if list, _ := al["alerts"].([]any); len(list) > 0 {
			first := list[0].(map[string]any)
			if !strings.HasPrefix(first["link"].(string), "/txns?") {
				t.Fatalf("the alert's link: %v", first)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no alert: %v", al)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The space is one file in the data repository.
	raw, err := w.st.DB().Repo().ReadFile(assistant.SpacePath("owner"))
	if err != nil || !strings.Contains(string(raw), "cash-and-runway") {
		t.Fatalf("the space is not in the data repository: %v", err)
	}
}

// importBig imports an invented Wise statement with a large payment in.
func (w finWorld) importBig(t *testing.T) {
	t.Helper()
	csv := "TransferWise ID,Date,Amount,Currency,Description,Payment Reference,Running Balance,Exchange From,Exchange To,Exchange Rate,Exchange To Amount,Payer Name,Payee Name,Payee Account Number,Merchant,Card Last Four Digits,Card Holder Full Name,Attachment,Note,Total fees\n" +
		"TRANSFER-9200001,03-12-2026,25000.00,USD,Received money from Example Customer Ltd,Invoice 2026-031,73921.51,,,,,Example Customer Ltd,,,,,,,,0.00\n"
	res, err := w.svc.Import(context.Background(), service.Visitor{Login: "owner", View: true, Edit: true, Admin: true},
		service.ImportRequest{FileName: "wise_2026-12.csv", Data: []byte(csv), Account: "t-inc-wise"})
	if err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v, %d added", err, len(res.Added))
	}
}
