package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"

	"github.com/aenix-io/aeman/pkg/gitstore"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/importer"
)

// Invented fixtures only: Northwind s.r.o. and Example Hosting GmbH.

var (
	owner  = Visitor{Login: "owner", View: true, Edit: true, Admin: true}
	editor = Visitor{Login: "editor", View: true, Edit: true}
	viewer = Visitor{Login: "viewer", View: true}
	claude = Visitor{Login: "owner", View: true, Edit: true, Admin: true, MCP: true}
)

type fixedRates struct{}

func (fixedRates) Fetch(context.Context, string, string, string) ([]fin.Rate, error) {
	return nil, errors.New("no network in tests")
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	remote := filepath.Join(t.TempDir(), "data.git")
	if _, err := git.PlainInit(remote, true); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(context.Background(), store.Options{
		Dir: filepath.Join(t.TempDir(), "clone"), Remote: gitstore.Remote{URL: remote},
		Git: gitstore.Options{Committer: gitstore.Identity{Name: "t", Email: "t@test"}},
		Log: log, Init: Initial(),
	})
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	s := New(st, blobs, log, func() time.Time { return now })
	s.Rates = fixedRates{}
	return s
}

func must[T any](t *testing.T) func(T, string, error) T {
	return func(v T, _ string, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// setup makes Northwind s.r.o. (CZK, ČNB rates) with a CZK account and the
// ČNB rates of February 2026.
func setup(t *testing.T) *Service {
	s := newTestService(t)
	must[fin.Entity](t)(s.PutEntity(owner, fin.Entity{ID: "northwind", Name: "Northwind s.r.o.", Kind: fin.EntitySRO, Country: "CZ", Currency: "CZK", Chart: "cz", HistoryFrom: "2026-02"}, true))
	must[fin.Account](t)(s.PutAccount(owner, fin.Account{ID: "nw-czk", EntityID: "northwind", Name: "Main CZK", Kind: fin.AccountBank, Currency: "CZK", IBAN: "CZ65 0800 0000 1920 0014 5399"}, true))
	must[fin.Account](t)(s.PutAccount(owner, fin.Account{ID: "nw-eur", EntityID: "northwind", Name: "EUR", Kind: fin.AccountBank, Currency: "EUR"}, true))
	for _, day := range []string{"2026-02-02", "2026-02-03", "2026-02-04", "2026-02-05", "2026-02-06"} {
		for _, r := range []fin.Rate{{Date: day, Base: "USD", Quote: "CZK", Rate: fin.MustDec("24.000"), Source: fin.RateCNB}, {Date: day, Base: "EUR", Quote: "CZK", Rate: fin.MustDec("25.000"), Source: fin.RateCNB}} {
			if _, _, _, err := s.AddRate(owner, r); err != nil {
				t.Fatal(err)
			}
		}
	}
	return s
}

func february(rows ...importer.Row) RowsRequest {
	var sum fin.Dec
	for _, r := range rows {
		sum += r.Amount
	}
	return RowsRequest{Account: "nw-czk", From: "2026-02-01", To: "2026-02-28", Currency: "CZK", Opening: fin.D(100000), Closing: fin.D(100000) + sum, Rows: rows}
}

func row(date, amount, cp, desc, bankID string) importer.Row {
	return importer.Row{Date: date, Amount: fin.MustDec(amount), Currency: "CZK", Counterparty: cp, Description: desc, BankID: bankID}
}

func statusOf(t *testing.T, err error) int {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want a service error, got %v", err)
	}
	return e.Status
}

func TestImportChecksBalancesAndSkipsDuplicates(t *testing.T) {
	s := setup(t)
	ctx := context.Background()
	req := february(row("2026-02-03", "-2400.00", "Example Hosting GmbH", "Servers February", "b1"), row("2026-02-05", "48000.00", "Contoso Ltd", "Invoice 2026-001", "b2"))

	bad := req
	bad.Closing += fin.D(1)
	if _, err := s.ImportRows(ctx, editor, bad); err == nil || statusOf(t, err) != 422 {
		t.Fatalf("a statement whose balances do not add up must be rejected, got %v", err)
	}
	if n := len(s.Store().Data().Txns); n != 0 {
		t.Fatalf("a rejected statement added %d lines", n)
	}

	res, err := s.ImportRows(ctx, editor, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 2 || res.Duplicates != 0 {
		t.Fatalf("added %d, duplicates %d", len(res.Added), res.Duplicates)
	}
	for _, tx := range res.Added {
		want := tx.Amount.Div(fin.MustDec("24"))
		if tx.EntityAmount != tx.Amount || (tx.USDAmount-want).Abs() > fin.MustDec("0.01") {
			t.Fatalf("amounts of %s: entity %s, usd %s", tx.Description, tx.EntityAmount, tx.USDAmount)
		}
	}

	again, err := s.ImportRows(ctx, editor, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Added) != 0 || again.Duplicates != 2 {
		t.Fatalf("re-import added %d, duplicates %d", len(again.Added), again.Duplicates)
	}
}

func importFeb(t *testing.T, s *Service) []fin.Txn {
	t.Helper()
	res, err := s.ImportRows(context.Background(), editor, february(
		row("2026-02-03", "-2400.00", "Example Hosting GmbH", "Servers February", "b1"),
		row("2026-02-05", "48000.00", "Contoso Ltd", "Invoice 2026-001", "b2"),
	))
	if err != nil {
		t.Fatal(err)
	}
	return res.Added
}

func TestSplitsMustSumToTheLine(t *testing.T) {
	s := setup(t)
	tx := importFeb(t, s)[0]
	bad := []fin.Split{{Amount: fin.MustDec("-2000"), Category: "infrastructure"}, {Amount: fin.MustDec("-300"), Category: "bank-fees"}}
	if _, _, err := s.EditTxn(editor, tx.ID, TxnEdit{Splits: &bad}); err == nil {
		t.Fatal("splits that do not add up to the line were accepted")
	}
	good := []fin.Split{{Amount: fin.MustDec("-2000"), Category: "infrastructure"}, {Amount: fin.MustDec("-400"), Category: "bank-fees"}}
	got, _, err := s.EditTxn(editor, tx.ID, TxnEdit{Splits: &good})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status == fin.TxnConfirmed {
		t.Fatal("an editor's split confirmed the line")
	}
}

func TestOnlyTheOwnerConfirmsAndNeverOverMCP(t *testing.T) {
	s := setup(t)
	tx := importFeb(t, s)[0]
	splits := []fin.Split{{Amount: tx.Amount, Category: "infrastructure"}}
	for _, v := range []Visitor{editor, claude} {
		if _, err := s.Confirm(v, []ConfirmItem{{ID: tx.ID, Splits: &splits}}); err == nil || statusOf(t, err) != 403 {
			t.Fatalf("%+v confirmed a line: %v", v, err)
		}
	}
	if _, err := s.Confirm(owner, []ConfirmItem{{ID: tx.ID, Splits: &splits}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Close(claude, "northwind", "2026-02", nil); err == nil || statusOf(t, err) != 403 {
		t.Fatalf("MCP closed a month: %v", err)
	}
}

func TestProposalsStaySuggestions(t *testing.T) {
	s := setup(t)
	tx := importFeb(t, s)[0]
	ts, _, err := s.Propose(claude, []Proposal{{ID: tx.ID, Splits: []fin.Split{{Amount: tx.Amount, Category: "infrastructure"}}, Why: "Monthly servers"}})
	if err != nil {
		t.Fatal(err)
	}
	if ts[0].Status != fin.TxnSuggested || ts[0].Suggestion == nil || ts[0].Suggestion.Source != fin.SourceClaude {
		t.Fatalf("a proposal became %s from %+v", ts[0].Status, ts[0].Suggestion)
	}
}

func TestCloseLocksTheMonth(t *testing.T) {
	s := setup(t)
	added := importFeb(t, s)
	if _, _, err := s.Close(owner, "northwind", "2026-02", nil); err == nil || statusOf(t, err) != 409 {
		t.Fatalf("a month with unconfirmed lines closed: %v", err)
	}
	var items []ConfirmItem
	for _, tx := range added {
		cat := "infrastructure"
		if tx.Amount > 0 {
			cat = "services"
		}
		sp := []fin.Split{{Amount: tx.Amount, Category: cat}}
		items = append(items, ConfirmItem{ID: tx.ID, Splits: &sp})
	}
	if _, err := s.Confirm(owner, items); err != nil {
		t.Fatal(err)
	}
	// The EUR account had no statement for February: its closing balance
	// is entered by hand.
	if _, _, err := s.Close(owner, "northwind", "2026-02", map[string]fin.Dec{"nw-eur": 0}); err != nil {
		t.Fatalf("a ready month did not close: %v", err)
	}
	note := "late note"
	if _, _, err := s.EditTxn(owner, added[0].ID, TxnEdit{Note: &note}); err == nil || statusOf(t, err) != 423 {
		t.Fatalf("a line of a closed month was edited: %v", err)
	}
	if _, _, err := s.AddTxn(owner, ManualTxn{Entity: "northwind", Account: "nw-czk", Date: "2026-02-10", Amount: fin.D(-100), Currency: "CZK", Description: "Correction"}); err == nil {
		t.Fatal("an adjustment without a reason went into a closed month")
	}
	if _, _, err := s.AddTxn(owner, ManualTxn{Entity: "northwind", Account: "nw-czk", Date: "2026-02-10", Amount: fin.D(-100), Currency: "CZK", Description: "Correction", Reason: "Bank fee booked late"}); err != nil {
		t.Fatalf("an adjustment with a reason was refused: %v", err)
	}
	if _, _, err := s.Reopen(owner, "northwind", "2026-02", ""); err == nil {
		t.Fatal("a month reopened without a reason")
	}
	if _, _, err := s.Reopen(owner, "northwind", "2026-02", "The bank corrected a line"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.EditTxn(owner, added[0].ID, TxnEdit{Note: &note}); err != nil {
		t.Fatalf("a reopened month stays locked: %v", err)
	}
}

func TestUndoRestoresTheLine(t *testing.T) {
	s := setup(t)
	tx := importFeb(t, s)[0]
	note := "servers"
	_, token, err := s.EditTxn(editor, tx.ID, TxnEdit{Note: &note})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(viewer, token); err == nil {
		t.Fatal("another visitor undid the edit")
	}
	if _, err := s.Undo(editor, token); err != nil {
		t.Fatal(err)
	}
	got, err := s.Txn(owner, tx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Txn.Note != "" {
		t.Fatalf("undo left the note %q", got.Txn.Note)
	}
}

func TestViewerCannotWrite(t *testing.T) {
	s := setup(t)
	if _, _, err := s.PutCounterparty(viewer, fin.Counterparty{Name: "Contoso Ltd"}, true); err == nil || statusOf(t, err) != 403 {
		t.Fatalf("a viewer wrote: %v", err)
	}
}

func TestTransferPairAndChain(t *testing.T) {
	s := setup(t)
	out := must[fin.Txn](t)(s.AddTxn(owner, ManualTxn{Entity: "northwind", Account: "nw-czk", Date: "2026-02-04", Amount: fin.D(-25000), Currency: "CZK", Description: "To EUR"}))
	in := must[fin.Txn](t)(s.AddTxn(owner, ManualTxn{Entity: "northwind", Account: "nw-eur", Date: "2026-02-04", Amount: fin.D(1000), Currency: "EUR", Description: "From CZK"}))
	p, _, err := s.MakePair(editor, PairRequest{Out: out.ID, In: in.ID})
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != fin.PairExchange {
		t.Fatalf("pair kind %s", p.Kind)
	}
	if _, _, err := s.MakePair(editor, PairRequest{Out: out.ID, In: in.ID}); err == nil {
		t.Fatal("a line was paired twice")
	}

	pay := must[fin.Txn](t)(s.AddTxn(owner, ManualTxn{Entity: "northwind", Account: "nw-czk", Date: "2026-02-05", Amount: fin.D(-24000), Currency: "CZK", Description: "Payout via agent"}))
	c := fin.Chain{Name: "February payouts", SourceTxns: []string{pay.ID}, Links: []fin.ChainLink{
		{PersonID: "alice", Amount: fin.D(600), Currency: "USDC", Date: "2026-02-06"},
		{PersonID: "bob", Amount: fin.D(380), Currency: "USDC", Date: "2026-02-06"},
	}}
	got, _, err := s.PutChain(editor, c, true)
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.Chain(owner, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Summary.DeliveredUSD != fin.D(980) || view.Summary.KeptUSD != fin.D(20) {
		t.Fatalf("chain summary %+v", view.Summary)
	}
	hidden, _ := s.Chain(editor, got.ID)
	if !hidden.Chain.Links[0].Amount.IsZero() {
		t.Fatal("a non-admin sees what each person received")
	}
}

func TestBudgetCSV(t *testing.T) {
	cats := fin.DefaultCategories()
	lines, unknown, err := ParseBudgetCSV("category;Jan;Feb\ninfrastructure;2 400,00;2 400,00\nNo such;1;1\n", 2026, cats)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].Amount != fin.D(-2400) || lines[1].Month != "2026-02" {
		t.Fatalf("lines %+v", lines)
	}
	if len(unknown) != 1 {
		t.Fatalf("unknown %v", unknown)
	}
}
