package fin

import (
	"fmt"
	"sort"
	"strings"
)

// Invoice matching limits.
const (
	matchMinScore     = 0.4
	matchMaxSubset    = 6  // invoices one payment may settle
	matchSubsetPool   = 20 // open invoices of a counterparty tried for a subset
	matchFeeFixedUnit = 30 // a withheld bank fee up to 30 units of the currency...
)

// ...or up to 1% of the amount, whichever is larger.
var matchFeeShare = MustDec("0.01")

// MatchProposal proposes settling invoices with a payment. Amounts are
// what each invoice is settled by, in the invoice's currency; Fee is the
// part of them the bank withheld (the payment is that much smaller).
type MatchProposal struct {
	TxnID    string   `yaml:"txn" json:"txn"`
	Invoices []string `yaml:"invoices" json:"invoices"`
	Amounts  []Dec    `yaml:"amounts" json:"amounts"`
	Fee      Dec      `yaml:"fee,omitempty" json:"fee"`
	Score    float64  `yaml:"score" json:"score"`
	Reason   string   `yaml:"reason" json:"reason"`
}

// Outstanding is what is still to be paid on inv after allocs, in the
// invoice's currency.
func Outstanding(inv Invoice, allocs []Allocation) Dec {
	o := inv.Total
	for _, a := range allocs {
		if a.InvoiceID == inv.ID {
			o -= a.Amount
		}
	}
	return o
}

// ProposeMatches is ProposeMatchesWith without counterparty records.
func ProposeMatches(t Txn, invoices []Invoice, allocs []Allocation) []MatchProposal {
	return ProposeMatchesWith(t, invoices, allocs, nil)
}

// ProposeMatchesWith proposes the invoices a payment settles. An incoming
// payment settles issued invoices, an outgoing one received invoices, of
// the same entity, issued on or before the payment date and still open.
// The signals: the Czech variable symbol equal to the invoice's VS or the
// digits of its number; the invoice number in the reference or
// description; the payment's counterparty (by id, or its account among the
// counterparty's accounts); the amount equal to what is outstanding,
// exactly or less a withheld bank fee (up to 1% or 30 units), or smaller
// (a partial payment). One payment may also settle up to six open invoices
// of its counterparty whose outstanding amounts add up to it. Proposals
// come best first.
func ProposeMatchesWith(t Txn, invoices []Invoice, allocs []Allocation, cps []Counterparty) []MatchProposal {
	if t.Amount == 0 {
		return nil
	}
	dir := InvoiceReceived
	if t.Amount > 0 {
		dir = InvoiceIssued
	}
	paid := map[string]Dec{}
	for _, a := range allocs {
		paid[a.InvoiceID] += a.Amount
	}
	cpAccts := map[string]bool{}
	cpByAcct := map[string]string{}
	for _, c := range cps {
		for _, a := range c.Accounts {
			for _, k := range AccountNumberKeys(a) {
				cpByAcct[k] = c.ID
			}
		}
	}
	for _, k := range AccountNumberKeys(t.CounterpartyAccount) {
		if id, ok := cpByAcct[k]; ok {
			cpAccts[id] = true
		}
	}
	vs := strings.TrimLeft(matchDigits(t.VS), "0")
	text := matchAlnum(t.Reference + " " + t.Description)

	var out []MatchProposal
	var pool []matchOpen
	for _, inv := range invoices {
		if inv.Direction != dir || inv.EntityID != t.EntityID || inv.Status == StatusDraft || inv.Status == StatusWrittenOff {
			continue
		}
		if inv.IssueDate != "" && t.Date < inv.IssueDate {
			continue
		}
		left := inv.Total - paid[inv.ID]
		if left <= 0 {
			continue
		}
		pay := matchPaymentIn(t, inv.Currency)
		var score float64
		var why []string
		ident, textHit := false, false
		if vs != "" && (vs == strings.TrimLeft(matchDigits(inv.VS), "0") || vs == strings.TrimLeft(matchDigits(inv.Number), "0")) {
			score += 0.5
			ident, textHit = true, true
			why = append(why, fmt.Sprintf("variable symbol %s", t.VS))
		} else if n := matchAlnum(inv.Number); len(n) >= 4 && strings.Contains(text, n) {
			score += 0.4
			ident, textHit = true, true
			why = append(why, fmt.Sprintf("invoice number %s in the payment text", inv.Number))
		}
		sameCP := inv.CounterpartyID != "" && (inv.CounterpartyID == t.CounterpartyID || cpAccts[inv.CounterpartyID])
		if sameCP {
			score += 0.15
			ident = true
			why = append(why, "same counterparty")
		}
		amount, fee := left, Dec(0)
		switch {
		case pay == 0:
			// A payment in another currency: the amount cannot be compared.
		case pay == left:
			score += 0.35
			why = append(why, fmt.Sprintf("amount equals the outstanding %s %s", left, inv.Currency))
		case pay < left && left-pay <= matchFeeTolerance(left):
			score += 0.3
			fee = left - pay
			why = append(why, fmt.Sprintf("%s %s less a bank fee of %s", left, inv.Currency, fee))
		case pay < left:
			score += 0.05
			amount = pay
			why = append(why, fmt.Sprintf("partial payment of %s of %s %s", pay, left, inv.Currency))
		default:
			// More than outstanding: this invoice alone does not explain
			// the payment; keep it for the subset search.
			amount = left
		}
		if sameCP && pay != 0 {
			pool = append(pool, matchOpen{inv, left, pay, textHit})
		}
		if !ident || score < matchMinScore {
			continue
		}
		if score > 1 {
			score = 1
		}
		out = append(out, MatchProposal{TxnID: t.ID, Invoices: []string{inv.ID}, Amounts: []Dec{amount}, Fee: fee,
			Score: roundScore(score), Reason: pairCapitalise(strings.Join(why, ", "))})
	}

	if p, ok := matchSubset(t, pool); ok {
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// matchOpen is an open invoice of the payment's counterparty: what is
// left to pay, the payment in its currency, and whether the payment text
// points at it.
type matchOpen struct {
	inv  Invoice
	left Dec
	pay  Dec
	hint bool
}

// matchSubset finds 2..6 open invoices of one counterparty, oldest due
// first, whose outstanding amounts add up to the payment (or exceed it by
// a withheld fee).
func matchSubset(t Txn, pool []matchOpen) (MatchProposal, bool) {
	if len(pool) < 2 {
		return MatchProposal{}, false
	}
	// One currency: the payment's.
	cur := pool[0].inv.Currency
	var c []int
	for i, o := range pool {
		if o.inv.Currency == cur {
			c = append(c, i)
		}
	}
	sort.SliceStable(c, func(a, b int) bool {
		x, y := pool[c[a]].inv, pool[c[b]].inv
		if x.DueDate != y.DueDate {
			return x.DueDate < y.DueDate
		}
		return x.IssueDate < y.IssueDate
	})
	if len(c) > matchSubsetPool {
		c = c[:matchSubsetPool]
	}
	pay := pool[c[0]].pay
	tol := matchFeeTolerance(pay)
	var pick []int
	var found []int
	var dfs func(start int, sum Dec) bool
	dfs = func(start int, sum Dec) bool {
		if len(pick) >= 2 && sum >= pay && sum-pay <= tol {
			found = append([]int(nil), pick...)
			return true
		}
		if len(pick) == matchMaxSubset || sum > pay+tol {
			return false
		}
		for i := start; i < len(c); i++ {
			pick = append(pick, c[i])
			if dfs(i+1, sum+pool[c[i]].left) {
				return true
			}
			pick = pick[:len(pick)-1]
		}
		return false
	}
	if !dfs(0, 0) {
		return MatchProposal{}, false
	}
	p := MatchProposal{TxnID: t.ID, Score: 0.7}
	var sum Dec
	hint := false
	var nums []string
	for _, i := range found {
		p.Invoices = append(p.Invoices, pool[i].inv.ID)
		p.Amounts = append(p.Amounts, pool[i].left)
		sum += pool[i].left
		hint = hint || pool[i].hint
		nums = append(nums, pool[i].inv.Number)
	}
	if hint {
		p.Score = 0.8
	}
	p.Fee = sum - pay
	p.Reason = fmt.Sprintf("Invoices %s of the same counterparty add up to the payment", strings.Join(nums, ", "))
	if p.Fee > 0 {
		p.Reason += fmt.Sprintf(" less a bank fee of %s", p.Fee)
	}
	return p, true
}

func matchFeeTolerance(amount Dec) Dec {
	t := amount.Abs().Mul(matchFeeShare)
	if f := D(matchFeeFixedUnit); f > t {
		t = f
	}
	return t
}

// matchPaymentIn is the payment's magnitude in currency cur: its own
// amount, or the instructed amount when that is in cur; 0 when unknown.
func matchPaymentIn(t Txn, cur string) Dec {
	switch {
	case strings.EqualFold(t.Currency, cur):
		return t.Amount.Abs()
	case strings.EqualFold(t.OrigCurrency, cur) && t.OrigAmount != 0:
		return t.OrigAmount.Abs()
	}
	return 0
}

func matchDigits(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func matchAlnum(s string) string {
	var b strings.Builder
	for _, c := range quickFold(s) {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func roundScore(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

// Allocate settles amount (in the invoice's currency) of inv with payment
// t. PaymentAmount is the part of the payment it takes, in the payment's
// currency; when the payment is smaller than amount in the same currency
// (a withheld fee) the gap is Fee. FXDiff is the realised exchange
// difference in the entity's currency: the settled amount valued at the
// payment's rate less its value at the rate of the invoice's issue date,
// positive for a gain. A rate that cannot be found leaves FXDiff zero; use
// AllocateChecked to get the error.
func Allocate(t Txn, inv Invoice, amount Dec, entity Entity, book *RateBook) Allocation {
	a, _ := AllocateChecked(t, inv, amount, entity, book)
	return a
}

// AllocateChecked is Allocate that reports a missing rate.
func AllocateChecked(t Txn, inv Invoice, amount Dec, entity Entity, book *RateBook) (Allocation, error) {
	a := Allocation{TxnID: t.ID, InvoiceID: inv.ID, Amount: amount}
	payAbs := t.Amount.Abs()
	var invValueOfPayment Dec // the whole payment in the invoice currency
	if p := matchPaymentIn(t, inv.Currency); p != 0 {
		invValueOfPayment = p
	}
	switch {
	case strings.EqualFold(t.Currency, inv.Currency):
		a.PaymentAmount = amount
		if amount > payAbs {
			a.PaymentAmount = payAbs
			a.Fee = amount - payAbs
		}
	case invValueOfPayment != 0:
		a.PaymentAmount = payAbs.MulRat(int64(amount), int64(invValueOfPayment)).Round(2)
		if a.PaymentAmount > payAbs {
			a.PaymentAmount = payAbs
		}
	default:
		// Convert through the entity currency at the payment date.
		r, _, ok := book.Rate(inv.Currency, entity.Currency, t.Date, closeRateSource(entity))
		if !ok || t.EntityAmount == 0 {
			return a, &MissingRateError{closeRateSource(entity), inv.Currency, entity.Currency, t.Date}
		}
		inEntity := amount.Mul(r)
		a.PaymentAmount = payAbs.MulRat(int64(inEntity), int64(t.EntityAmount.Abs())).Round(2)
		if a.PaymentAmount > payAbs {
			a.PaymentAmount = payAbs
		}
	}
	if strings.EqualFold(inv.Currency, entity.Currency) || payAbs == 0 {
		return a, nil
	}
	issue := inv.IssueDate
	if inv.TaxDate != "" && entity.RateSource == RateCNB {
		issue = inv.TaxDate // Czech books value an invoice at the ČNB rate of its taxable supply date
	}
	r, _, ok := book.Rate(inv.Currency, entity.Currency, issue, closeRateSource(entity))
	if !ok {
		return a, &MissingRateError{closeRateSource(entity), inv.Currency, entity.Currency, issue}
	}
	booked := (amount - a.Fee).Mul(r)
	received := t.EntityAmount.Abs().MulRat(int64(a.PaymentAmount), int64(payAbs))
	diff := (received - booked).Round(2)
	if inv.Direction == InvoiceReceived {
		diff = -diff // paying more than booked is a loss
	}
	a.FXDiff = diff
	return a, nil
}
