package fin

import (
	"fmt"
	"strings"
	"testing"
)

func matchInvoices() []Invoice {
	inv := func(id, num, vs, cp, issue, due, cur, total string) Invoice {
		return Invoice{ID: id, EntityID: "sro", Direction: InvoiceIssued, Number: num, VS: vs, CounterpartyID: cp,
			IssueDate: issue, DueDate: due, Currency: cur, Total: MustDec(total), Status: StatusOpen}
	}
	return []Invoice{
		inv("i1", "FV-2026-0041", "20260041", "cp-a", "2026-03-01", "2026-03-15", "CZK", "12100"),
		inv("i2", "FV-2026-0042", "", "cp-b", "2026-03-02", "2026-03-16", "EUR", "1000"),
		inv("i3", "FV-2026-0043", "", "cp-c", "2026-03-03", "2026-03-17", "EUR", "300"),
		inv("i4", "FV-2026-0044", "", "cp-c", "2026-03-04", "2026-03-18", "EUR", "200"),
		inv("i5", "FV-2026-0045", "", "cp-c", "2026-03-05", "2026-03-19", "EUR", "450"),
		inv("i6", "FV-2026-0046", "", "cp-d", "2026-03-06", "2026-03-20", "EUR", "5000"),
		inv("i7", "FV-2026-0047", "20260047", "cp-a", "2026-05-01", "2026-05-15", "CZK", "999"), // issued after the payment
		{ID: "i8", EntityID: "sro", Direction: InvoiceReceived, Number: "R-1", CounterpartyID: "cp-a", IssueDate: "2026-03-01", Currency: "CZK", Total: D(12100), Status: StatusOpen},
		{ID: "i9", EntityID: "sro", Direction: InvoiceIssued, Number: "FV-2026-0049", VS: "20260049", CounterpartyID: "cp-a", IssueDate: "2026-03-01", Currency: "CZK", Total: D(500), Status: StatusDraft},
	}
}

func TestProposeMatches(t *testing.T) {
	invs := matchInvoices()
	allocs := []Allocation{{InvoiceID: "i6", Amount: D(2000)}}
	cps := []Counterparty{{ID: "cp-b", Accounts: []string{"DE89370400440532013000"}}}
	cases := []struct {
		name  string
		t     Txn
		first string // "i3+i4" for a subset; "" for none
		amts  string
		fee   string
		why   string
	}{
		{"variable symbol and exact amount", Txn{Amount: D(12100), Currency: "CZK", VS: "0020260041", Date: "2026-03-14"},
			"i1", "[12100.00]", "0", "Variable symbol 0020260041, amount equals"},
		{"number in the reference, fee withheld, counterparty by account", Txn{Amount: D(985), Currency: "EUR", Reference: "Invoice FV 2026 0042",
			CounterpartyAccount: "DE89 3704 0044 0532 0130 00", Date: "2026-03-20"},
			"i2", "[1000.00]", "15", "Invoice number FV-2026-0042 in the payment text, same counterparty, 1000.00 EUR less a bank fee of 15.00"},
		{"one payment for two invoices", Txn{Amount: D(500), Currency: "EUR", CounterpartyID: "cp-c", Date: "2026-03-25"},
			"i3+i4", "[300.00 200.00]", "0", "Invoices FV-2026-0043, FV-2026-0044 of the same counterparty add up to the payment"},
		{"partial payment of what is left", Txn{Amount: D(1000), Currency: "EUR", CounterpartyID: "cp-d", Reference: "FV-2026-0046", Date: "2026-03-25"},
			"i6", "[1000.00]", "0", "Invoice number FV-2026-0046 in the payment text, same counterparty, partial payment of 1000.00 of 3000.00 EUR"},
		{"card payment converted by the bank: the instructed amount counts", Txn{Amount: D(24000), Currency: "CZK", OrigAmount: D(1000), OrigCurrency: "EUR",
			Reference: "FV-2026-0042", Date: "2026-03-20"}, "i2", "[1000.00]", "0", "Invoice number FV-2026-0042 in the payment text, amount equals"},
		{"unknown payment", Txn{Amount: D(777), Currency: "CZK", Date: "2026-03-20"}, "", "", "", ""},
		{"draft and later invoices are skipped", Txn{Amount: D(500), Currency: "CZK", VS: "20260049", Date: "2026-03-20"}, "", "", "", ""},
		{"later invoice is skipped", Txn{Amount: D(999), Currency: "CZK", VS: "20260047", Date: "2026-03-20"}, "", "", "", ""},
	}
	for _, c := range cases {
		c.t.ID, c.t.EntityID = "pay", "sro"
		got := ProposeMatchesWith(c.t, invs, allocs, cps)
		if c.first == "" {
			if len(got) != 0 {
				t.Errorf("%s: want none, got %+v", c.name, got)
			}
			continue
		}
		if len(got) == 0 {
			t.Errorf("%s: no proposal", c.name)
			continue
		}
		p := got[0]
		if strings.Join(p.Invoices, "+") != c.first || fmt.Sprint(p.Amounts) != c.amts || p.Fee != MustDec(c.fee) ||
			!strings.HasPrefix(p.Reason, c.why) || p.TxnID != "pay" {
			t.Errorf("%s: got %+v", c.name, p)
		}
	}
	got := ProposeMatches(Txn{ID: "p", EntityID: "sro", Amount: D(-12100), Currency: "CZK", CounterpartyID: "cp-a", Date: "2026-03-20"}, invs, nil)
	if len(got) != 1 || got[0].Invoices[0] != "i8" {
		t.Errorf("an outgoing payment must match received invoices only: %+v", got)
	}
}

func TestAllocate(t *testing.T) {
	book := NewRateBook([]Rate{
		{Date: "2026-03-02", Base: "EUR", Quote: "CZK", Rate: D(25), Source: RateCNB},
		{Date: "2026-03-20", Base: "EUR", Quote: "CZK", Rate: MustDec("25.5"), Source: RateCNB},
	})
	sro := Entity{ID: "sro", Currency: "CZK", RateSource: RateCNB}
	issued := Invoice{ID: "i", Direction: InvoiceIssued, Currency: "EUR", IssueDate: "2026-03-02", Total: D(1000)}
	received := issued
	received.Direction = InvoiceReceived
	cases := []struct {
		name             string
		t                Txn
		inv              Invoice
		amount           string
		pay, fee, fxdiff string
	}{
		{"EUR payment of an EUR invoice: rate rose, gain", Txn{ID: "t", Amount: D(1000), Currency: "EUR", EntityAmount: D(25500)}, issued, "1000", "1000", "0", "500"},
		{"same for a supplier invoice: loss", Txn{ID: "t", Amount: D(-1000), Currency: "EUR", EntityAmount: D(-25500)}, received, "1000", "1000", "0", "-500"},
		{"fee withheld", Txn{ID: "t", Amount: D(985), Currency: "EUR", EntityAmount: MustDec("25117.50")}, issued, "1000", "985", "15", "492.50"},
		{"half of a payment for two invoices", Txn{ID: "t", Amount: D(2000), Currency: "EUR", EntityAmount: D(51000)}, issued, "1000", "1000", "0", "500"},
		{"CZK payment of an EUR invoice", Txn{ID: "t", Date: "2026-03-20", Amount: D(25500), Currency: "CZK", EntityAmount: D(25500)}, issued, "1000", "25500", "0", "500"},
		{"CZK invoice in a CZK entity: no FX", Txn{ID: "t", Amount: D(100), Currency: "CZK", EntityAmount: D(100)},
			Invoice{ID: "c", Direction: InvoiceIssued, Currency: "CZK", Total: D(100)}, "100", "100", "0", "0"},
	}
	for _, c := range cases {
		a, err := AllocateChecked(c.t, c.inv, MustDec(c.amount), sro, book)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if a.PaymentAmount != MustDec(c.pay) || a.Fee != MustDec(c.fee) || a.FXDiff != MustDec(c.fxdiff) || a.TxnID != "t" || a.Amount != MustDec(c.amount) {
			t.Errorf("%s: got pay %s fee %s fx %s", c.name, a.PaymentAmount, a.Fee, a.FXDiff)
		}
		if b := Allocate(c.t, c.inv, MustDec(c.amount), sro, book); b != a {
			t.Errorf("%s: Allocate differs from AllocateChecked", c.name)
		}
	}
	if _, err := AllocateChecked(Txn{Amount: D(1), Currency: "EUR", EntityAmount: D(25)}, Invoice{Currency: "EUR", IssueDate: "2025-01-01"}, D(1), sro, book); err == nil {
		t.Error("a missing issue-date rate was not reported")
	}
	if o := Outstanding(Invoice{ID: "x", Total: D(100)}, []Allocation{{InvoiceID: "x", Amount: D(30)}, {InvoiceID: "y", Amount: D(5)}}); o != D(70) {
		t.Errorf("Outstanding = %s", o)
	}
}
