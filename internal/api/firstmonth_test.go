package api

// The first month, end to end over HTTP: three invented entities (a US
// corporation in USD, a Czech s.r.o. with CZK and EUR accounts and a Czech
// sole proprietor in CZK) import one statement each, the review splits a
// payment, follows a payout chain and pairs transfers, a rule takes over a
// repeated payment, every month closes, and every report is read back.
//
// The test runs against an in-process server. AEFIN_E2E_URL runs the same
// path against a running aefin started with --dev-login on an empty data
// repository, for example http://127.0.0.1:8191.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"

	"github.com/aenix-io/aeman/pkg/gitstore"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"

	"github.com/aenix-io/aefin/internal/service"
	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

type noRates struct{}

func (noRates) Fetch(context.Context, string, string, string) ([]fin.Rate, error) {
	return nil, fmt.Errorf("no network in tests")
}

// newTestServer serves the API over a fresh empty data repository to an
// owner, as of 10 December 2026.
func newTestServer(t *testing.T) (*httptest.Server, *Handler) {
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
	h := New(svc, func(*http.Request) (service.Visitor, error) {
		return service.Visitor{Login: "owner", View: true, Edit: true, Admin: true}, nil
	})
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, h
}

type client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

func (c *client) raw(method, path, ctype string, body io.Reader) (int, []byte) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("Origin", c.base)
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

// call sends JSON and decodes the answer into out; any answer but 200 fails.
func (c *client) call(method, path string, in, out any) {
	c.t.Helper()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			c.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	code, data := c.raw(method, path, "application/json", body)
	if code != http.StatusOK {
		c.t.Fatalf("%s %s: %d %s", method, path, code, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: %v in %s", method, path, err, data)
		}
	}
}

func (c *client) upload(path, file string, fields map[string]string, out any) {
	c.t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		c.t.Fatal(err)
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile("file", filepath.Base(file))
	_, _ = fw.Write(data)
	_ = w.Close()
	code, resp := c.raw(http.MethodPost, path, w.FormDataContentType(), &b)
	if code != http.StatusOK {
		c.t.Fatalf("POST %s %s: %d %s", path, filepath.Base(file), code, resp)
	}
	if out != nil {
		if err := json.Unmarshal(resp, out); err != nil {
			c.t.Fatal(err)
		}
	}
}

// firstMonth is the state the path leaves behind, for other tests.
type firstMonth struct {
	c        *client
	txns     map[string]fin.Txn // by description
	invoices map[string]string  // number → id
	chain    string
	rule     string
	imports  []string
	docs     []string
}

func (f *firstMonth) txn(desc string) fin.Txn {
	f.c.t.Helper()
	t, ok := f.txns[desc]
	if !ok {
		f.c.t.Fatalf("no line %q among %d", desc, len(f.txns))
	}
	return t
}

func (f *firstMonth) reload(entity string) {
	f.c.t.Helper()
	var page struct {
		Items []fin.Txn `json:"items"`
	}
	f.c.call(http.MethodGet, "/api/txns?limit=5000"+ifSet("&entity=", entity), nil, &page)
	if entity == "" {
		f.txns = map[string]fin.Txn{}
	}
	for _, t := range page.Items {
		f.txns[t.Description] = t
	}
}

func ifSet(prefix, v string) string {
	if v == "" {
		return ""
	}
	return prefix + v
}

func dec(s string) fin.Dec { return fin.MustDec(s) }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const fixtures = "testdata/firstmonth"

// runFirstMonth walks the whole first month and checks each step.
func runFirstMonth(t *testing.T, c *client) *firstMonth {
	f := &firstMonth{c: c, txns: map[string]fin.Txn{}, invoices: map[string]string{}}

	// 1. Entities and accounts, as the owner sets them up.
	for _, e := range []fin.Entity{
		{ID: "e2e-inc", Name: "Example Holdings Inc", Kind: fin.EntityCorporation, Country: "US", Currency: "USD", RateSource: fin.RateECB, Chart: "us", HistoryFrom: "2026-11", RegID: "00-0000000"},
		{ID: "e2e-sro", Name: "Example Cloud s.r.o.", Kind: fin.EntitySRO, Country: "CZ", Currency: "CZK", RateSource: fin.RateCNB, Chart: "cz", HistoryFrom: "2026-11", VATPayer: true, RegID: "00000001", VATID: "CZ00000001"},
		{ID: "e2e-ip", Name: "Jan Example", Kind: fin.EntitySoleProprietor, Country: "CZ", Currency: "CZK", RateSource: fin.RateCNB, HistoryFrom: "2026-11", RegID: "00000002", TaxRegime: map[string]string{"2026": "flat_rate_expenses"}},
	} {
		c.call(http.MethodPost, "/api/entities", e, nil)
	}
	for _, a := range []fin.Account{
		{ID: "e2e-inc-wise", EntityID: "e2e-inc", Name: "Wise USD", Kind: fin.AccountProcessor, Currency: "USD", Bank: "Wise"},
		{ID: "e2e-sro-czk", EntityID: "e2e-sro", Name: "Main CZK", Kind: fin.AccountBank, Currency: "CZK", Number: "2801234500/0800", IBAN: "CZ5408000000002801234500"},
		{ID: "e2e-sro-eur", EntityID: "e2e-sro", Name: "Main EUR", Kind: fin.AccountBank, Currency: "EUR", IBAN: "CZ6855000000001234500999"},
		{ID: "e2e-ip-czk", EntityID: "e2e-ip", Name: "Fio CZK", Kind: fin.AccountBank, Currency: "CZK", Number: "2900111222/2010", IBAN: "CZ4220100000002900111222"},
	} {
		c.call(http.MethodPost, "/api/accounts", a, nil)
	}

	// 2. Rates: ČNB for the Czech entities, the ECB for the corporation.
	for _, day := range []string{"2026-10-30", "2026-11-02", "2026-11-05", "2026-11-09", "2026-11-12", "2026-11-16", "2026-11-19", "2026-11-23", "2026-11-26", "2026-11-30", "2026-12-03", "2026-12-07", "2026-12-10"} {
		for _, r := range []fin.Rate{
			{Date: day, Base: "USD", Quote: "CZK", Rate: dec("23.50"), Source: fin.RateCNB},
			{Date: day, Base: "EUR", Quote: "CZK", Rate: dec("24.30"), Source: fin.RateCNB},
			{Date: day, Base: "EUR", Quote: "USD", Rate: dec("1.16"), Source: fin.RateECB},
			{Date: day, Base: "EUR", Quote: "CZK", Rate: dec("24.30"), Source: fin.RateECB},
		} {
			c.call(http.MethodPost, "/api/rates", r, nil)
		}
	}

	// 3. Statements: sniffed, then imported into the guessed account.
	for _, st := range []struct{ file, format, account string }{
		{"inc_usd_wise_2026-11.csv", fin.FormatWise, "e2e-inc-wise"},
		{"sro_czk_gpc_2026-11.gpc", fin.FormatGPC, "e2e-sro-czk"},
		{"sro_eur_camt053_2026-11.xml", fin.FormatCAMT053, "e2e-sro-eur"},
		{"ip_czk_fio_2026-11.json", fin.FormatFio, "e2e-ip-czk"},
	} {
		path := filepath.Join(fixtures, st.file)
		var sn service.SniffResult
		c.upload("/api/imports/sniff", path, nil, &sn)
		// A Wise CSV names neither the account nor the period: the
		// person picks the account, and the period is the lines' dates.
		guess := sn.AccountGuess == st.account || st.format == fin.FormatWise && sn.AccountGuess == ""
		if sn.Format != st.format || !guess || sn.From < "2026-11-01" || sn.To > "2026-11-30" {
			t.Fatalf("sniff %s: format %q, account %q, period %s..%s", st.file, sn.Format, sn.AccountGuess, sn.From, sn.To)
		}
		var res service.ImportResult
		c.upload("/api/imports", path, map[string]string{"account": st.account}, &res)
		if res.Import.Status != fin.ImportAccepted || len(res.Added) != sn.Count || res.Duplicates != 0 {
			t.Fatalf("import %s: %s %q, added %d of %d", st.file, res.Import.Status, res.Import.Problem, len(res.Added), sn.Count)
		}
		f.imports = append(f.imports, res.Import.ID)
		var again service.ImportResult
		c.upload("/api/imports", path, map[string]string{"account": st.account}, &again)
		if len(again.Added) != 0 || again.Duplicates != sn.Count {
			t.Fatalf("re-import %s added %d, duplicates %d", st.file, len(again.Added), again.Duplicates)
		}
	}
	var all struct {
		Total int `json:"total"`
	}
	c.call(http.MethodGet, "/api/txns?limit=1", nil, &all)
	if all.Total != 21 {
		t.Fatalf("21 lines imported, %d found", all.Total)
	}
	f.reload("")
	for _, tx := range f.txns {
		if tx.USDAmount == 0 || tx.EntityAmount == 0 {
			t.Fatalf("%s %s was not converted: entity %s, usd %s", tx.Date, tx.Description, tx.EntityAmount, tx.USDAmount)
		}
	}
	if got := f.txn("Faktura 20260201").USDAmount; got != dec("72600").Div(dec("23.50")).Round(2) && (got-dec("3089.36")).Abs() > dec("0.01") {
		t.Fatalf("72 600 CZK at 23.50 is 3 089.36 USD, got %s", got)
	}

	// 4. Customers and people as dimension values.
	for _, v := range []struct{ kind, id, name string }{
		{"customer", "contoso", "Contoso Inc"}, {"customer", "tailspin", "Tailspin Toys"},
		{"customer", "wwi", "Wide World Importers"}, {"customer", "fabrikam", "Fabrikam CZ"},
		{"person", "carol", "Carol Example"}, {"person", "dave", "Dave Example"}, {"person", "alice", "Alice Example"},
	} {
		c.call(http.MethodPost, "/api/dims/"+v.kind+"/values", fin.DimValue{ID: v.id, Name: v.name}, nil)
	}
	cpID := func(name string) string {
		var cps []fin.Counterparty
		c.call(http.MethodGet, "/api/counterparties?q="+strings.ReplaceAll(name, " ", "+"), nil, &cps)
		for _, x := range cps {
			if x.Name == name {
				return x.ID
			}
		}
		t.Fatalf("no counterparty %q after the import", name)
		return ""
	}

	// 5. Invoices: recurring subscriptions (monthly and annual), a
	// recurring support plan in EUR, one-off services, an intercompany
	// invoice, and one typed in with only the customer.
	for _, inv := range []fin.Invoice{
		{EntityID: "e2e-inc", Direction: fin.InvoiceIssued, Number: "INV-101", CounterpartyID: cpID("Contoso Inc"), CustomerID: "contoso", IssueDate: "2026-11-01", DueDate: "2026-11-15", Currency: "USD", Total: dec("6000"),
			Lines: []fin.InvoiceLine{{Description: "Platform subscription, November", Amount: dec("6000"), Category: "subscriptions", ServiceFrom: "2026-11-01", ServiceTo: "2026-11-30", Recurring: true}}},
		{EntityID: "e2e-inc", Direction: fin.InvoiceIssued, Number: "INV-102", CustomerID: "tailspin", IssueDate: "2026-11-20", DueDate: "2026-12-20", Currency: "USD", Total: dec("12000"),
			Lines: []fin.InvoiceLine{{Description: "Annual support, Nov 2026 to Oct 2027", Amount: dec("12000"), Category: "subscriptions", ServiceFrom: "2026-11-01", ServiceTo: "2027-10-31", Recurring: true}}},
		{EntityID: "e2e-sro", Direction: fin.InvoiceIssued, Number: "2026-0202", VS: "20260202", CounterpartyName: "Wide World Importers", Recurring: true, IssueDate: "2026-11-01", DueDate: "2026-11-15", Currency: "EUR", Total: dec("1210"), VATTotal: dec("210"),
			Lines: []fin.InvoiceLine{{Description: "Support plan, November", Amount: dec("1000"), VATRate: dec("21"), VAT: dec("210"), Category: "subscriptions", ServiceFrom: "2026-11-01", ServiceTo: "2026-11-30"}}},
		{EntityID: "e2e-sro", Direction: fin.InvoiceIssued, Number: "2026-0201", VS: "20260201", CounterpartyID: cpID("Fabrikam CZ s.r.o."), CustomerID: "fabrikam", IssueDate: "2026-10-25", DueDate: "2026-11-08", Currency: "CZK", Total: dec("72600"), VATTotal: dec("12600"),
			Lines: []fin.InvoiceLine{{Description: "Migration project", Amount: dec("60000"), VATRate: dec("21"), VAT: dec("12600"), Category: "services", ServiceFrom: "2026-10-01", ServiceTo: "2026-10-31"}}},
		{EntityID: "e2e-ip", Direction: fin.InvoiceIssued, Number: "2026011", VS: "20260011", CounterpartyID: cpID("Example Cloud s.r.o."), IssueDate: "2026-11-05", DueDate: "2026-11-25", Currency: "CZK", Total: dec("90000"),
			Lines: []fin.InvoiceLine{{Description: "Engineering services, November", Amount: dec("90000"), Category: "services", ServiceFrom: "2026-11-01", ServiceTo: "2026-11-30"}}},
	} {
		var out struct {
			Invoice fin.Invoice `json:"invoice"`
		}
		c.call(http.MethodPost, "/api/invoices", inv, &out)
		f.invoices[inv.Number] = out.Invoice.ID
	}
	nameless := fin.Invoice{EntityID: "e2e-inc", Direction: fin.InvoiceIssued, Number: "INV-999", IssueDate: "2026-11-30", Currency: "USD", Total: dec("10")}
	if code, body := c.raw(http.MethodPost, "/api/invoices", "application/json", strings.NewReader(mustJSON(t, nameless))); code != http.StatusUnprocessableEntity {
		t.Fatalf("an issued invoice without a customer answered %d %s, want 422", code, body)
	}
	var issued []service.InvoiceRow
	c.call(http.MethodGet, "/api/invoices?direction=issued", nil, &issued)
	if len(issued) != 5 {
		t.Fatalf("5 issued invoices, %d listed", len(issued))
	}
	wantNames := map[string]string{"INV-101": "Contoso Inc", "INV-102": "Tailspin Toys", "2026-0202": "Wide World Importers", "2026-0201": "Fabrikam CZ s.r.o.", "2026011": "Example Cloud s.r.o."}
	for _, r := range issued {
		if r.CustomerName != wantNames[r.Number] {
			t.Fatalf("issued invoice %s shows the customer %q, want %q", r.Number, r.CustomerName, wantNames[r.Number])
		}
		if r.Number == "2026-0202" && (r.CounterpartyID != cpID("Wide World Importers") || !r.Lines[0].Recurring) {
			t.Fatalf("the invoice typed with a counterparty name and recurring: counterparty %q, line recurring %v", r.CounterpartyID, r.Lines[0].Recurring)
		}
	}

	// 6. Payments settle invoices.
	for _, a := range []struct{ desc, inv, amount string }{
		{"Received money from Contoso Inc with reference INV-101", "INV-101", "6000"},
		{"Invoice 2026-0202 support November", "2026-0202", "1210"},
		{"Faktura 20260201", "2026-0201", "72600"},
	} {
		c.call(http.MethodPost, "/api/allocations", map[string]any{"txn": f.txn(a.desc).ID, "invoice": f.invoices[a.inv], "amount": a.amount}, nil)
	}

	// 7. Pairs: the s.r.o.'s own EUR → CZK exchange and two intercompany
	// payments (Inc → s.r.o., s.r.o. → the sole proprietor).
	for _, p := range []struct{ out, in, kind, meaning string }{
		{"Transfer to CZK account", "Prevod z EUR uctu", fin.PairExchange, ""},
		{"Sent money to Example Cloud s.r.o.", "Intercompany services November", fin.PairIntercompany, fin.ICService},
		{"Faktura 2026011", "Faktura 2026011", fin.PairIntercompany, fin.ICService},
	} {
		out, in := f.txn(p.out), f.txn(p.in)
		if p.out == p.in { // the same text on both sides: pick by sign
			out, in = f.findBy(p.out, "e2e-sro"), f.findBy(p.in, "e2e-ip")
		}
		c.call(http.MethodPost, "/api/pairs", map[string]any{"out": out.ID, "in": in.ID, "kind": p.kind, "meaning": p.meaning}, nil)
	}
	// The sole proprietor's invoice to the s.r.o. is settled by the
	// intercompany payment it received.
	c.call(http.MethodPost, "/api/allocations", map[string]any{"txn": f.findBy("Faktura 2026011", "e2e-ip").ID, "invoice": f.invoices["2026011"], "amount": "90000"}, nil)

	// 8. A payout chain: the corporation pays an agent who pays two
	// contractors in USDC.
	payout := f.txn("Sent money to Payout Agent LLC")
	var ch struct {
		Chain fin.Chain `json:"chain"`
	}
	c.call(http.MethodPost, "/api/chains", map[string]any{"name": "November contractors", "source": []string{payout.ID}, "links": []map[string]any{
		{"person": "carol", "amount": "700.00", "currency": "USDC", "date": "2026-11-10", "purpose": "Frontend work", "category": "contractors"},
		{"person": "dave", "amount": "480.00", "currency": "USDC", "date": "2026-11-10", "purpose": "QA", "category": "contractors"},
	}}, &ch)
	f.chain = ch.Chain.ID
	var chd struct {
		Summary map[string]fin.Dec `json:"summary"`
	}
	c.call(http.MethodGet, "/api/chains/"+f.chain, nil, &chd)
	if chd.Summary["kept_usd"] != dec("20") {
		t.Fatalf("the agent kept 20 USD of 1 200, the chain says %v", chd.Summary)
	}

	// 9. A rule from the first coffee takes over the second one.
	f.reload("")
	coffee := f.txn("Card transaction of 15.99 USD issued by Fourth Coffee")
	split := []fin.Split{{Amount: coffee.Amount, Category: "travel"}}
	var conf service.ConfirmResult
	c.call(http.MethodPost, "/api/review/confirm", map[string]any{"items": []service.ConfirmItem{{ID: coffee.ID, Version: coffee.Version, Splits: &split}}}, &conf)
	var draft service.RuleDraft
	c.call(http.MethodPost, "/api/rules/from-txn", map[string]any{"txn": coffee.ID, "name": "Fourth Coffee is travel"}, &draft)
	if draft.WouldApply < 1 {
		t.Fatalf("the coffee rule would apply to %d other lines, want the second coffee", draft.WouldApply)
	}
	var tested struct {
		Matches []fin.Txn `json:"matches"`
		Total   int       `json:"total"`
	}
	c.call(http.MethodPost, "/api/rules/test", draft.Rule, &tested)
	if tested.Total < 2 {
		t.Fatalf("the coffee rule matches %d lines, want both coffees", tested.Total)
	}
	var made struct {
		Rule fin.Rule `json:"rule"`
	}
	c.call(http.MethodPost, "/api/rules", draft.Rule, &made)
	f.rule = made.Rule.ID
	c.call(http.MethodPost, "/api/review/suggest", map[string]any{}, nil)
	f.reload("")
	second := f.txn("Card transaction of 12.50 USD issued by Fourth Coffee")
	if second.Suggestion == nil || second.Suggestion.Source != fin.SourceRule || len(second.Splits) != 1 || second.Splits[0].Category != "travel" {
		t.Fatalf("the second coffee was not suggested by the rule: %+v %+v", second.Suggestion, second.Splits)
	}

	// 10. Review: split the rent, categorise the rest, confirm everything.
	cats := map[string][]fin.Split{
		"Sent money to Office Share Ltd": {
			{Amount: dec("-1800"), Category: "office"},
			{Amount: dec("-600"), Category: "marketing", Memo: "Event space"},
		},
		"Card transaction of 450.00 USD issued by Amazon Web Services": {{Category: "infrastructure"}},
		"Received money from Contoso Inc with reference INV-101":       {{Category: "subscriptions", Dims: map[string]string{"customer": "contoso", "stream": "subscription"}}},
		"Faktura 20260201":                   {{Category: "services", Dims: map[string]string{"customer": "fabrikam", "stream": "services"}}},
		"Mzda listopad":                      {{Category: "payroll-salaries", Dims: map[string]string{"person": "alice"}}},
		"Najem listopad":                     {{Category: "office"}},
		"Poplatek za vedeni uctu":            {{Category: "bank-fees"}},
		"Invoice 2026-0202 support November": {{Category: "subscriptions", Dims: map[string]string{"customer": "wwi", "stream": "subscription"}}},
		"Card payment GITHUB INC":            {{Category: "saas"}},
		"Zaloha socialni pojisteni":          {{Category: "payroll-taxes"}},
		"Zaloha zdravotni pojisteni":         {{Category: "payroll-taxes"}},
		"Telefon listopad":                   {{Category: "saas"}},
		"Sent money to Payout Agent LLC":     {{Category: "contractors"}},
	}
	var review struct {
		Items  []fin.Txn `json:"items"`
		Counts []struct {
			Entity, Month string
			Count         int
		} `json:"counts"`
	}
	c.call(http.MethodGet, "/api/review", nil, &review)
	var items []service.ConfirmItem
	for _, tx := range review.Items {
		var sp []fin.Split
		if want, ok := cats[tx.Description]; ok {
			sp = append([]fin.Split(nil), want...)
			if len(sp) == 1 {
				sp[0].Amount = tx.Amount
			}
		} else {
			sp = tx.Splits // pairs and the rule already set these
		}
		for _, s := range sp {
			if s.Category == "" {
				t.Fatalf("%s %s %s is left without a category in the review", tx.Date, tx.Description, tx.Amount)
			}
		}
		items = append(items, service.ConfirmItem{ID: tx.ID, Version: tx.Version, Splits: &sp})
	}
	c.call(http.MethodPost, "/api/review/confirm", map[string]any{"items": items}, &conf)
	c.call(http.MethodGet, "/api/review", nil, &review)
	if len(review.Items) != 0 {
		t.Fatalf("%d lines still wait in the review", len(review.Items))
	}
	f.reload("")
	rent := f.txn("Sent money to Office Share Ltd")
	if len(rent.Splits) != 2 || rent.Status != fin.TxnConfirmed {
		t.Fatalf("the rent was not split: %+v", rent.Splits)
	}

	// 11. Close November for every entity, oldest first.
	for _, e := range []string{"e2e-inc", "e2e-sro", "e2e-ip"} {
		var st struct {
			Ready    bool `json:"ready"`
			Problems []struct {
				Kind, Detail string
				Blocking     bool
			} `json:"problems"`
		}
		c.call(http.MethodGet, "/api/closes/"+e+"/2026-11", nil, &st)
		body := map[string]any{}
		for _, p := range st.Problems {
			// A Wise CSV has no closing balance: the owner types the
			// one Wise shows.
			if p.Blocking && !(p.Kind == "no_statement" && e == "e2e-inc") {
				t.Fatalf("November of %s is not ready to close: %+v", e, st.Problems)
			}
		}
		if e == "e2e-inc" {
			body["statement_balances"] = map[string]string{"e2e-inc-wise": "48921.51"}
		}
		c.call(http.MethodPost, "/api/closes/"+e+"/2026-11", body, nil)
	}
	code, body := c.raw(http.MethodPut, "/api/txns/"+rent.ID, "application/json", strings.NewReader(`{"version":"`+rent.Version+`","note":"late"}`))
	if code != http.StatusLocked {
		t.Fatalf("an edit in a closed month answered %d %s, want 423", code, body)
	}
	return f
}

func (f *firstMonth) findBy(desc, entity string) fin.Txn {
	f.c.t.Helper()
	var page struct {
		Items []fin.Txn `json:"items"`
	}
	f.c.call(http.MethodGet, "/api/txns?entity="+entity+"&limit=500", nil, &page)
	for _, t := range page.Items {
		if t.Description == desc {
			return t
		}
	}
	f.c.t.Fatalf("no line %q in %s", desc, entity)
	return fin.Txn{}
}

// report fetches a report and indexes its KPIs.
func (f *firstMonth) report(id, query string) (map[string]any, map[string]map[string]any) {
	f.c.t.Helper()
	var r map[string]any
	f.c.call(http.MethodGet, "/api/reports/"+id+"?"+query, nil, &r)
	kpis := map[string]map[string]any{}
	if list, ok := r["kpis"].([]any); ok {
		for _, k := range list {
			m := k.(map[string]any)
			kpis[m["id"].(string)] = m
		}
	}
	return r, kpis
}

var reportIDs = []string{"home", "monthly", "planfact", "pnl", "cashflow", "forecast13w", "forecast12m", "runway", "people", "customers", "investor", "accountant", "intercompany"}

func checkReports(t *testing.T, f *firstMonth) {
	// MRR and ARR from recurring invoice lines by service period:
	// Contoso 6 000 USD a month, Tailspin 12 000 USD a year (1 000 a
	// month), Wide World 1 000 EUR without VAT (1 160 USD at the ECB rate).
	_, inv := f.report("investor", "from=2026-11&to=2026-11")
	if got := dec(inv["mrr"]["value"].(string)); got != dec("8160") {
		t.Fatalf("group MRR for November: %s USD, want 8 160", got)
	}
	if got := dec(inv["arr"]["value"].(string)); got != dec("97920") {
		t.Fatalf("group ARR for November: %s USD, want 97 920", got)
	}
	_, pack := f.report("monthly", "from=2026-11&to=2026-11")
	if got := dec(pack["arr"]["value"].(string)); got != dec("97920") {
		t.Fatalf("the monthly pack's ARR: %s, want 97 920", got)
	}
	r, sro := f.report("investor", "entity=e2e-sro&from=2026-11&to=2026-11")
	if r["currency"] != "CZK" {
		t.Fatalf("the s.r.o.'s investor report is in %v, want its own currency CZK", r["currency"])
	}
	if got := dec(sro["mrr"]["value"].(string)); got != dec("24300") {
		t.Fatalf("the s.r.o.'s MRR: %s CZK, want 24 300 (1 000 EUR at 24.30)", got)
	}
	if got := dec(sro["mrr_usd"]["value"].(string)); got != dec("1160") {
		t.Fatalf("the s.r.o.'s MRR in USD: %s, want 1 160", got)
	}
	// Today is 10 December: the monthly renewals of Contoso and Wide World
	// are due and not invoiced yet, so December still counts them; January
	// keeps only the annual support.
	dr, dec12 := f.report("investor", "from=2026-12&to=2026-12")
	if got := dec(dec12["mrr"]["value"].(string)); got != dec("8160") {
		t.Fatalf("group MRR for December: %s, want 8 160 with two renewals due", got)
	}
	if notes := fmt.Sprint(dr["notes"]); !strings.Contains(notes, "2 customers whose renewal is not invoiced yet: Contoso Inc, Wide World Importers") {
		t.Fatalf("December does not say which renewals it counts: %s", notes)
	}
	_, jan := f.report("investor", "from=2027-01&to=2027-01")
	if got := dec(jan["mrr"]["value"].(string)); got != dec("1000") {
		t.Fatalf("group MRR for January: %s, want 1 000 (only the annual support runs on)", got)
	}

	// The first month of history: the average burn is November alone, and
	// the corporation's Wise account, closed with the balance the owner
	// typed, needs no other statement.
	_, home := f.report("home", "")
	if h := home["burn_trailing"]["hint"]; h != "1 month to 2026-11" {
		t.Fatalf("the average burn is over %q, want November alone", h)
	}
	if n := dec(home["statements_missing"]["value"].(string)); n != 0 {
		t.Fatalf("%v accounts lack a November statement after the close", n)
	}

	// Every report, for the group and each entity, reads back and its
	// texts carry currencies and agree in number.
	bad := regexp.MustCompile(`\b1 (invoices|lines|people|months|days|transactions|statements)\b|\b([02-9]|\d{2,}) (invoice|line|person|month|day|transaction|statement)\b`)
	bare := regexp.MustCompile(`(?:^|[^A-Z$€£\d.,−-])\d[\d,]*\.\d{2}(?:$|[^\d A-Z]| [^A-Z])`)
	for _, scope := range []string{"", "entity=e2e-inc", "entity=e2e-sro", "entity=e2e-ip"} {
		for _, id := range reportIDs {
			for _, basis := range []string{"cash", "accrual"} {
				q := strings.Trim(scope+"&from=2026-11&to=2026-11&basis="+basis, "&")
				r, kpis := f.report(id, q)
				texts := []string{}
				for _, k := range kpis {
					for _, key := range []string{"label", "hint", "missing"} {
						if s, _ := k[key].(string); s != "" {
							texts = append(texts, s)
						}
					}
				}
				if notes, ok := r["notes"].([]any); ok {
					for _, n := range notes {
						if s, ok := n.(string); ok {
							texts = append(texts, s)
						}
					}
				}
				for _, s := range texts {
					if bad.MatchString(s) {
						t.Errorf("%s %s: %q does not agree in number", id, q, s)
					}
					if bare.MatchString(s) {
						t.Errorf("%s %s: %q has an amount without its currency", id, q, s)
					}
				}
			}
		}
	}
	var upd struct{ Markdown string }
	f.c.call(http.MethodGet, "/api/reports/investor-update?month=2026-11", nil, &upd)
	if !strings.Contains(upd.Markdown, "ARR: USD 97,920") {
		t.Fatalf("the investor letter does not carry the ARR:\n%s", upd.Markdown)
	}
}

func TestFirstMonth(t *testing.T) {
	c := &client{t: t, hc: &http.Client{Timeout: time.Minute}}
	if u := os.Getenv("AEFIN_E2E_URL"); u != "" {
		c.base = strings.TrimRight(u, "/")
	} else {
		srv, _ := newTestServer(t)
		c.base = srv.URL
	}
	f := runFirstMonth(t, c)
	checkReports(t, f)
}
