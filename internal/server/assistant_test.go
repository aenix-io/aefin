package server

import (
	"bufio"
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
// entity and account, signed in as the dev owner, with the demo model (or
// none), on a real socket so answers stream as in the browser.
func newFinWorld(t *testing.T, connected bool) finWorld {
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
	cfg := Config{DevLogin: "owner", Logger: log, UI: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	cfg.Assistant = AssistantConfig{Spaces: &assistant.GitSpaces{DB: st.DB()}, Dir: t.TempDir()}
	if connected {
		cfg.Assistant.Model, cfg.Assistant.ModelID = DemoAssistant(), "demo"
	}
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

type event struct {
	name string
	data map[string]any
}

func (w finWorld) ask(t *testing.T, text string) []event {
	t.Helper()
	resp := w.do(t, "POST", "/api/assistant/ask", map[string]any{"text": text, "route": "/"})
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("ask: %d", resp.StatusCode)
	}
	var out []event
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	name := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &d)
			out = append(out, event{name, d})
		}
	}
	return out
}

func of(evs []event, name string) []map[string]any {
	var out []map[string]any
	for _, e := range evs {
		if e.name == name {
			out = append(out, e.data)
		}
	}
	return out
}

func answer(evs []event) string {
	var b strings.Builder
	for _, d := range of(evs, "text") {
		b.WriteString(d["delta"].(string))
	}
	return b.String()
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

// TestAssistantNotConnected: without a key the status says so, asking
// answers 503 with the reason, and the rest of aefin works.
func TestAssistantNotConnected(t *testing.T) {
	w := newFinWorld(t, false)
	st := w.json(t, "GET", "/api/assistant/status", nil, 200)
	if st["connected"] != false || st["product"] != "aefin" {
		t.Fatalf("status: %v", st)
	}
	if out := w.json(t, "POST", "/api/assistant/ask", map[string]any{"text": "hi"}, 503); out["code"] != "notConnected" {
		t.Fatalf("the reason: %v", out)
	}
	w.json(t, "GET", "/api/assistant/space", nil, 200)
	w.json(t, "GET", "/api/meta", nil, 200)
}

// TestAssistantReadsOnlyWithTheCallersRights: the assistant gets the read
// tools only (no upload, no proposal of categories, no invoice), and a
// report through it hides the amounts per person from a non-admin as the
// screen does.
func TestAssistantReadsOnlyWithTheCallersRights(t *testing.T) {
	w := newFinWorld(t, false)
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

// TestAssistantEndToEnd drives the demo model over the real server: the
// affordability answer reads the reports and states its assumptions, a
// dashboard is proposed, applied and evaluated, a preference is applied
// and undone, and an alert rule fires when a statement is imported.
func TestAssistantEndToEnd(t *testing.T) {
	w := newFinWorld(t, true)
	w.importWise(t)

	evs := w.ask(t, "Can we afford one more engineer at $8k a month from March?")
	var tools []string
	for _, d := range of(evs, "tool") {
		if d["status"] == "done" {
			tools = append(tools, d["name"].(string))
		}
	}
	if !slices.Equal(tools, []string{"fin_report", "fin_report"}) {
		t.Fatalf("tools %v", tools)
	}
	a := answer(evs)
	for _, want := range []string{"8,000 USD a month", "2027-03", "](/reports/forecast12m)", "Assumptions:"} {
		if !strings.Contains(a, want) {
			t.Fatalf("the answer lacks %q:\n%s", want, a)
		}
	}
	if len(of(evs, "done")) != 1 {
		t.Fatalf("no done event: %v", evs)
	}

	// A dashboard: proposed, applied, evaluated.
	evs = w.ask(t, "Make me a dashboard of cash and runway")
	props := of(evs, "proposal")
	if len(props) != 1 || props[0]["kind"] != "dashboard" {
		t.Fatalf("proposals %v", props)
	}
	conv := of(evs, "conversation")[0]["id"].(string)
	base := "/api/assistant/conversations/" + conv + "/proposals/" + props[0]["id"].(string)
	w.json(t, "POST", base+"/apply", nil, 200)
	w.json(t, "POST", base+"/apply", nil, 409)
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
	evs = w.ask(t, "Show only unconfirmed lines in Transactions by default")
	props = of(evs, "proposal")
	if len(props) != 1 {
		t.Fatalf("no proposal: %v", evs)
	}
	conv = of(evs, "conversation")[0]["id"].(string)
	out := w.json(t, "POST", "/api/assistant/conversations/"+conv+"/proposals/"+props[0]["id"].(string)+"/apply", nil, 200)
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
	evs = w.ask(t, "Tell me when a statement brings more than $20k in")
	props = of(evs, "proposal")
	conv = of(evs, "conversation")[0]["id"].(string)
	w.json(t, "POST", "/api/assistant/conversations/"+conv+"/proposals/"+props[0]["id"].(string)+"/apply", nil, 200)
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
