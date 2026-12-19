package report

import (
	"net/url"
	"sort"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Bases of the P&L and the reports built on it.
const (
	BasisCash    = "cash"
	BasisAccrual = "accrual"
)

// Options select what a report covers.
type Options struct {
	// Entity is one entity's id; "" is the group, consolidated in USD.
	Entity string `json:"entity"`
	// From and To are months, "YYYY-MM", inclusive.
	From string `json:"from"`
	To   string `json:"to"`
	// Basis is cash (by payment date) or accrual (by service period).
	Basis string `json:"basis"`
	// Today is "YYYY-MM-DD": what is overdue, where forecasts start.
	Today string `json:"today"`
	// Admin sees the amounts of each person's payroll costs.
	Admin bool `json:"admin"`
	// Currency is computed by Resolve: the entity's, or USD for the group.
	Currency string `json:"currency"`
	// Version is the budget version (its name or id) that PlanFact,
	// MonthlyPack, Runway and the forecasts plan with; "" is the active one.
	Version string `json:"version,omitempty"`
	// Params are report-specific extras; Params["version"] is read when
	// Version is empty.
	Params map[string]string `json:"params,omitempty"`
}

// Resolve fills the defaults: the basis is cash, Today is the last
// transaction's date when unset, To is Today's month, From is eleven
// months before To, and Currency is the entity's (USD for the group).
func (o Options) Resolve(d *fin.Dataset) Options {
	if o.Basis != BasisAccrual {
		o.Basis = BasisCash
	}
	if o.Today == "" {
		for _, t := range d.Txns {
			if t.Date > o.Today {
				o.Today = t.Date
			}
		}
	}
	if o.To == "" {
		o.To = fin.Month(o.Today)
	}
	if o.From == "" || o.From > o.To {
		o.From = fin.ShiftMonth(o.To, -11)
	}
	if o.Version == "" {
		o.Version = o.Params["version"]
	}
	o.Currency = "USD"
	for _, e := range d.Entities {
		if e.ID == o.Entity && o.Entity != "" {
			o.Currency = e.Currency
		}
	}
	return o
}

func (o Options) params(extra ...string) map[string]string {
	p := map[string]string{"entity": o.Entity, "from": o.From, "to": o.To, "basis": o.Basis, "today": o.Today, "version": o.Version}
	for k, v := range o.Params {
		p[k] = v
	}
	for i := 0; i+1 < len(extra); i += 2 {
		p[extra[i]] = extra[i+1]
	}
	return p
}

// Synthetic categories: lines the reports add that no split carries.
const (
	catPairFees     = "_transfer_fees"
	catPairFX       = "_transfer_fx"
	catCryptoReal   = "_crypto_realised"
	catCryptoUnreal = "_crypto_unrealised"
	catUncatIncome  = "_uncategorised_income"
	catUncatExpense = "_uncategorised_expense"
)

var syntheticNames = map[string]string{
	catPairFees:     "Bank fees on transfers",
	catPairFX:       "FX difference on transfers",
	catCryptoReal:   "Realised crypto gains",
	catCryptoUnreal: "Crypto remeasurement (fair value)",
	catUncatIncome:  "Uncategorised income",
	catUncatExpense: "Uncategorised expenses",
}

var syntheticKinds = map[string]string{
	catPairFees:     fin.KindExpense,
	catPairFX:       fin.KindOther,
	catCryptoReal:   fin.KindOther,
	catCryptoUnreal: fin.KindOther,
	catUncatIncome:  fin.KindIncome,
	catUncatExpense: fin.KindExpense,
}

// Posting sources.
const (
	srcTxn     = "txn"
	srcInvoice = "invoice"
	srcPair    = "pair"
	srcCrypto  = "crypto"
)

// posting is one amount the reports sum: a split (or its part in a month
// on the accrual basis), an invoice line's part, a pair's fee or FX
// difference, a crypto gain.
type posting struct {
	Date     string
	Month    string
	Entity   string
	TxnID    string
	Category string
	Kind     string
	Class    string
	Amount   Dec // in the report currency
	USD      Dec
	Dims     map[string]string
	CP       string // counterparty id
	Customer string
	Source   string
	// Internal: a transfer or exchange (never income or expense).
	Internal bool
	// Elim: a leg of an intercompany pair in the group view.
	Elim bool
}

// Dec is fin.Dec, for brevity.
type Dec = fin.Dec

// ctx holds the dataset's indexes for one report call.
type ctx struct {
	d     *fin.Dataset
	o     Options
	cur   string
	group bool

	cats     map[string]fin.Category
	kind     map[string]string
	root     map[string]string
	defClass map[string]string
	children map[string][]string
	ents     map[string]fin.Entity
	accts    map[string]fin.Account
	cps      map[string]fin.Counterparty
	dimVals  map[string]map[string]fin.DimValue
	txnIdx   map[string]int
	pairOf   map[string]*fin.Pair
	allocTx  map[string][]fin.Allocation
	allocInv map[string][]fin.Allocation
	invIdx   map[string]int
	icInv    map[string]bool
	rates    rateBook
	implied  map[string]Dec
	ledgers  map[string]*ledger
	closes   map[string]*fin.Close
	notes    []string
	noted    map[string]bool
	// renewals are the customers whose recurring revenue counts in
	// Today's month before their renewal is invoiced (mrrIn).
	renewals map[string]bool
}

func newCtx(d *fin.Dataset, o Options) *ctx {
	o = o.Resolve(d)
	c := &ctx{d: d, o: o, cur: o.Currency, group: o.Entity == "", noted: map[string]bool{}}
	c.cats = make(map[string]fin.Category, len(d.Categories))
	c.children = map[string][]string{}
	for _, cat := range d.Categories {
		c.cats[cat.ID] = cat
	}
	for _, cat := range d.Categories {
		c.children[cat.Parent] = append(c.children[cat.Parent], cat.ID)
	}
	for p := range c.children {
		ids := c.children[p]
		sort.SliceStable(ids, func(i, j int) bool {
			a, b := c.cats[ids[i]], c.cats[ids[j]]
			if a.Order != b.Order {
				return a.Order < b.Order
			}
			return a.Name < b.Name
		})
	}
	c.kind, c.root, c.defClass = map[string]string{}, map[string]string{}, map[string]string{}
	for _, cat := range d.Categories {
		id := cat.ID
		k, cl, r := "", "", id
		for range 32 {
			x, ok := c.cats[id]
			if !ok {
				break
			}
			if k == "" {
				k = x.Kind
			}
			if cl == "" {
				cl = x.CashClass
			}
			r = id
			if x.Parent == "" {
				break
			}
			id = x.Parent
		}
		c.kind[cat.ID], c.defClass[cat.ID], c.root[cat.ID] = k, cl, r
	}
	for id, k := range syntheticKinds {
		c.kind[id], c.root[id] = k, id
	}
	c.ents = map[string]fin.Entity{}
	for _, e := range d.Entities {
		c.ents[e.ID] = e
	}
	c.accts = map[string]fin.Account{}
	for _, a := range d.Accounts {
		c.accts[a.ID] = a
	}
	c.cps = map[string]fin.Counterparty{}
	for _, cp := range d.Counterparties {
		c.cps[cp.ID] = cp
	}
	c.dimVals = map[string]map[string]fin.DimValue{}
	for _, dk := range d.Dims {
		m := map[string]fin.DimValue{}
		for _, v := range dk.Values {
			m[v.ID] = v
		}
		c.dimVals[dk.ID] = m
	}
	c.txnIdx = make(map[string]int, len(d.Txns))
	for i, t := range d.Txns {
		c.txnIdx[t.ID] = i
	}
	c.pairOf = map[string]*fin.Pair{}
	for i := range d.Pairs {
		p := &d.Pairs[i]
		c.pairOf[p.Out], c.pairOf[p.In] = p, p
	}
	for i, t := range d.Txns {
		if t.PairID != "" && c.pairOf[t.ID] == nil {
			for j := range d.Pairs {
				if d.Pairs[j].ID == t.PairID {
					c.pairOf[d.Txns[i].ID] = &d.Pairs[j]
				}
			}
		}
	}
	c.invIdx = map[string]int{}
	for i, inv := range d.Invoices {
		c.invIdx[inv.ID] = i
	}
	c.allocTx, c.allocInv = map[string][]fin.Allocation{}, map[string][]fin.Allocation{}
	c.icInv = map[string]bool{}
	for _, a := range d.Allocations {
		if a.Date == "" {
			if i, ok := c.txnIdx[a.TxnID]; ok {
				a.Date = d.Txns[i].Date
			}
		}
		c.allocTx[a.TxnID] = append(c.allocTx[a.TxnID], a)
		c.allocInv[a.InvoiceID] = append(c.allocInv[a.InvoiceID], a)
		if p := c.pairOf[a.TxnID]; p != nil && p.Kind == fin.PairIntercompany {
			c.icInv[a.InvoiceID] = true
		}
	}
	c.rates = newRateBook(d)
	c.implied = map[string]Dec{}
	impliedAt := map[string]string{}
	for _, t := range d.Txns {
		if t.Amount != 0 && t.USDAmount != 0 && t.Date >= impliedAt[t.Currency] {
			impliedAt[t.Currency] = t.Date
			c.implied[t.Currency] = t.USDAmount.Div(t.Amount)
		}
	}
	c.closes = map[string]*fin.Close{}
	for i := range d.Closes {
		cl := &d.Closes[i]
		c.closes[cl.EntityID+"/"+cl.Month] = cl
	}
	return c
}

// note adds a note to the report once.
func (c *ctx) note(s string) {
	if !c.noted[s] {
		c.noted[s] = true
		c.notes = append(c.notes, s)
	}
}

// inScope reports whether entity e belongs to the report.
func (c *ctx) inScope(e string) bool { return c.group || e == c.o.Entity }

// entityIDs lists the entities in scope, in the dataset's order.
func (c *ctx) entityIDs() []string {
	var out []string
	for _, e := range c.d.Entities {
		if c.inScope(e.ID) {
			out = append(out, e.ID)
		}
	}
	return out
}

func (c *ctx) catName(id string) string {
	if n, ok := syntheticNames[id]; ok {
		return n
	}
	if cat, ok := c.cats[id]; ok {
		return cat.Name
	}
	if id == "" {
		return "Uncategorised"
	}
	return id
}

func (c *ctx) dimName(kind, id string) string {
	if v, ok := c.dimVals[kind][id]; ok && v.Name != "" {
		return v.Name
	}
	return id
}

// splitCategory is the category and kind of a split; an uncategorised split is
// income or expense by its sign.
func (c *ctx) splitCategory(s fin.Split) (cat, kind string) {
	if s.Category == "" {
		if s.Amount > 0 {
			return catUncatIncome, fin.KindIncome
		}
		return catUncatExpense, fin.KindExpense
	}
	k := c.kind[s.Category]
	if k == "" {
		if s.Amount > 0 {
			k = fin.KindIncome
		} else {
			k = fin.KindExpense
		}
	}
	return s.Category, k
}

// splitClass is the cash-flow class of a split.
func (c *ctx) splitClass(s fin.Split, kind string) string {
	if s.CashClass != "" {
		return s.CashClass
	}
	if cl := c.defClass[s.Category]; cl != "" {
		return cl
	}
	switch kind {
	case fin.KindTransfer:
		return fin.CashInternal
	case fin.KindFinance:
		return fin.CashFinancing
	case fin.KindAsset:
		return fin.CashInvesting
	}
	return fin.CashOperating
}

// inPL reports whether a posting belongs to the P&L.
func inPL(p posting) bool {
	if p.Internal || p.Elim {
		return false
	}
	switch p.Kind {
	case fin.KindIncome, fin.KindCOGS, fin.KindExpense, fin.KindTax, fin.KindOther:
		return true
	}
	return false
}

// splitAmount is split i in the report currency.
func (c *ctx) splitAmount(t fin.Txn, i int) Dec {
	if c.group {
		return fin.SplitUSD(t, i)
	}
	return fin.SplitEntity(t, i)
}

// txnPostings turns the splits of a transaction into postings (whole, by
// the transaction's date).
func (c *ctx) txnPostings(t fin.Txn, out []posting) []posting {
	p := c.pairOf[t.ID]
	pairInternal := p != nil && (p.Kind == fin.PairTransfer || p.Kind == fin.PairExchange || p.Kind == fin.PairCrypto)
	elim := c.group && p != nil && p.Kind == fin.PairIntercompany
	m := fin.Month(t.Date)
	for i, s := range t.Splits {
		cat, kind := c.splitCategory(s)
		class := c.splitClass(s, kind)
		internal := pairInternal || kind == fin.KindTransfer || class == fin.CashInternal
		if ic, icKind, icClass := c.intercompany(t, s, p); ic {
			kind, class, internal = icKind, icClass, false
		}
		if internal {
			class = fin.CashInternal
		}
		out = append(out, posting{
			Date: t.Date, Month: m, Entity: t.EntityID, TxnID: t.ID, Category: cat, Kind: kind, Class: class,
			Amount: c.splitAmount(t, i), USD: fin.SplitUSD(t, i), Dims: s.Dims, CP: t.CounterpartyID,
			Customer: c.splitCustomer(t, s), Source: srcTxn, Internal: internal, Elim: elim,
		})
	}
	return out
}

// isICCategory reports an intercompany category: every one's id starts
// with "intercompany" (intercompany-service, intercompany-loan, ...).
func isICCategory(id string) bool { return strings.HasPrefix(id, "intercompany") }

// intercompany gives the accounting sense of a split of a payment between
// two entities of the group: with a service meaning (of the pair, or of
// an intercompany-service category) it is revenue on the incoming leg and
// an expense on the outgoing one; a loan, capital or repayment is
// financing. ok is false for anything else. In the group view the legs of
// a pair are eliminated afterwards; an unpaired intercompany payment
// counts by this sense and shows on the intercompany screen as a mismatch.
func (c *ctx) intercompany(t fin.Txn, s fin.Split, p *fin.Pair) (ok bool, kind, class string) {
	isPair := p != nil && p.Kind == fin.PairIntercompany
	if !isPair && !isICCategory(s.Category) {
		return false, "", ""
	}
	meaning := ""
	if isPair {
		meaning = p.Meaning
	}
	if meaning == "" {
		switch {
		case strings.HasPrefix(s.Category, "intercompany-loan"):
			meaning = fin.ICLoan
		case strings.HasPrefix(s.Category, "intercompany-capital"):
			meaning = fin.ICCapital
		case strings.HasPrefix(s.Category, "intercompany-repay"):
			meaning = fin.ICRepay
		default:
			meaning = fin.ICService
		}
	}
	if meaning != fin.ICService {
		return true, fin.KindFinance, fin.CashFinancing
	}
	in := s.Amount > 0
	if isPair {
		in = t.ID == p.In
	}
	if in {
		return true, fin.KindIncome, fin.CashOperating
	}
	return true, fin.KindExpense, fin.CashOperating
}

// splitCustomer is the customer of a split: its dimension, else the
// invoice the payment settled, else the counterparty's customer link.
func (c *ctx) splitCustomer(t fin.Txn, s fin.Split) string {
	if v := s.Dims[fin.DimCustomer]; v != "" {
		return v
	}
	for _, a := range c.allocTx[t.ID] {
		if i, ok := c.invIdx[a.InvoiceID]; ok {
			if cu := fin.InvoiceCustomer(c.d.Invoices[i], c.cps); cu != "" {
				return cu
			}
		}
	}
	if cp, ok := c.cps[t.CounterpartyID]; ok {
		return cp.Dims[fin.DimCustomer]
	}
	return ""
}

// pairPostings adds the fee and the FX difference of every pair whose
// outgoing leg is in scope, in the month of the outgoing leg.
func (c *ctx) pairPostings(from, to string, out []posting) []posting {
	for _, p := range c.d.Pairs {
		if p.Fee == 0 && p.FXDiff == 0 {
			continue
		}
		i, ok := c.txnIdx[p.Out]
		if !ok {
			continue
		}
		t := c.d.Txns[i]
		m := fin.Month(t.Date)
		if !c.inScope(t.EntityID) || m < from || m > to {
			continue
		}
		for _, x := range []struct {
			cat string
			usd Dec
		}{{c.feeCategory(), -p.Fee}, {c.fxCategory(), -p.FXDiff}} {
			if x.usd == 0 {
				continue
			}
			out = append(out, posting{
				Date: t.Date, Month: m, Entity: t.EntityID, TxnID: t.ID, Category: x.cat, Kind: c.kind[x.cat],
				Class: fin.CashInternal, Amount: c.fromUSD(x.usd, t), USD: x.usd, Source: srcPair,
			})
		}
	}
	return out
}

// feeCategory is where the fees of transfers go: the bank-fees category
// of the default tree, or a line of its own.
func (c *ctx) feeCategory() string {
	if _, ok := c.cats["bank-fees"]; ok && c.kind["bank-fees"] != "" {
		return "bank-fees"
	}
	return catPairFees
}

// fxCategory is where the FX differences of transfers go: fx-loss of the
// default tree, or a line of its own.
func (c *ctx) fxCategory() string {
	if _, ok := c.cats["fx-loss"]; ok && c.kind["fx-loss"] != "" {
		return "fx-loss"
	}
	return catPairFX
}

// fromUSD converts a USD amount of transaction t into the report
// currency, at the transaction's own rate.
func (c *ctx) fromUSD(usd Dec, t fin.Txn) Dec {
	if c.cur == "USD" {
		return usd
	}
	if t.USDAmount != 0 {
		return usd.Mul(t.EntityAmount).Div(t.USDAmount)
	}
	return usd.Mul(c.rate("USD", c.cur, t.Date))
}

// postings are the amounts of the period from..to on a basis, for the
// entities in scope.
func (c *ctx) postings(basis, from, to string) []posting {
	if basis == BasisAccrual {
		return c.accrualPostings(from, to)
	}
	var out []posting
	for _, t := range c.d.Txns {
		m := fin.Month(t.Date)
		if m < from || m > to || !c.inScope(t.EntityID) {
			continue
		}
		out = c.txnPostings(t, out)
	}
	return c.pairPostings(from, to, out)
}

// accrualPostings recognise splits over their service periods, issued
// invoices over their lines' service periods (instead of the payments
// that settled them), and crypto gains and remeasurements.
func (c *ctx) accrualPostings(from, to string) []posting {
	var out, buf []posting
	for _, t := range c.d.Txns {
		if !c.inScope(t.EntityID) || fin.Month(t.Date) > to && !c.hasPeriod(t) {
			continue
		}
		invoiced := false
		for _, a := range c.allocTx[t.ID] {
			if i, ok := c.invIdx[a.InvoiceID]; ok {
				inv := c.d.Invoices[i]
				if inv.Direction == fin.InvoiceIssued && inv.Status != fin.StatusDraft {
					invoiced = true
				}
			}
		}
		buf = c.txnPostings(t, buf[:0])
		for i, p := range buf {
			if invoiced && p.Kind == fin.KindIncome {
				continue // recognised through the invoice
			}
			s := t.Splits[i]
			for _, part := range fin.Recognize(p.Amount, t.Date, s.ServiceFrom, s.ServiceTo) {
				if part.Month < from || part.Month > to {
					continue
				}
				q := p
				q.Month, q.Amount = part.Month, part.Amount
				if part.Amount != p.Amount && p.Amount != 0 {
					q.USD = p.USD.Mul(part.Amount).Div(p.Amount)
				}
				out = append(out, q)
			}
		}
	}
	for _, inv := range c.d.Invoices {
		if inv.Direction != fin.InvoiceIssued || inv.Status == fin.StatusDraft || !c.inScope(inv.EntityID) {
			continue
		}
		out = c.invoicePostings(inv, from, to, out)
	}
	out = c.pairPostings(from, to, out)
	return c.cryptoPostings(from, to, out)
}

func (c *ctx) hasPeriod(t fin.Txn) bool {
	for _, s := range t.Splits {
		if s.ServiceFrom != "" {
			return true
		}
	}
	return false
}

// invoicePostings recognise an issued invoice's lines (without VAT) over
// their service periods, converted at the issue date's rate. A written-off
// invoice is recognised only in the share that was paid.
func (c *ctx) invoicePostings(inv fin.Invoice, from, to string, out []posting) []posting {
	rate := c.rate(inv.Currency, c.cur, inv.IssueDate)
	usdRate := c.rate(inv.Currency, "USD", inv.IssueDate)
	scale := fin.One
	if inv.Status == fin.StatusWrittenOff && inv.Total != 0 {
		_, paid, _, _, _ := fin.InvoiceState(inv, c.allocInv[inv.ID], "")
		scale = paid.Div(inv.Total.Abs())
	}
	customer := fin.InvoiceCustomer(inv, c.cps)
	date := inv.TaxDate
	if date == "" {
		date = inv.IssueDate
	}
	for _, l := range inv.Lines {
		amt := l.Amount.Mul(scale)
		cat := l.Category
		kind := c.kind[cat]
		if cat == "" || kind == "" {
			cat, kind = catUncatIncome, fin.KindIncome
		}
		dims := l.Dims
		if dims[fin.DimCustomer] == "" && customer != "" {
			dims = cloneDims(dims)
			dims[fin.DimCustomer] = customer
		}
		total := amt.Mul(rate)
		usd := amt.Mul(usdRate)
		for _, part := range fin.Recognize(total, date, l.ServiceFrom, l.ServiceTo) {
			if part.Month < from || part.Month > to {
				continue
			}
			pu := usd
			if total != 0 {
				pu = usd.Mul(part.Amount).Div(total)
			}
			out = append(out, posting{
				Date: date, Month: part.Month, Entity: inv.EntityID, TxnID: inv.ID, Category: cat, Kind: kind,
				Class: fin.CashOperating, Amount: part.Amount, USD: pu, Dims: dims, CP: inv.CounterpartyID,
				Customer: customer, Source: srcInvoice, Elim: c.group && c.icInv[inv.ID],
			})
		}
	}
	return out
}

func cloneDims(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// cryptoPostings add realised gains of lot disposals and the fair-value
// remeasurements of wallets in scope (accrual basis only: neither is cash).
func (c *ctx) cryptoPostings(from, to string, out []posting) []posting {
	add := func(account, date, cat string, usd Dec) {
		a, ok := c.accts[account]
		m := fin.Month(date)
		if !ok || !c.inScope(a.EntityID) || m < from || m > to || usd == 0 {
			return
		}
		amt := usd
		if c.cur != "USD" {
			amt = usd.Mul(c.rate("USD", c.cur, date))
		}
		out = append(out, posting{Date: date, Month: m, Entity: a.EntityID, Category: cat, Kind: fin.KindOther,
			Class: fin.CashOperating, Amount: amt, USD: usd, Source: srcCrypto})
	}
	for _, l := range c.d.Lots {
		for _, ds := range l.Disposals {
			add(l.AccountID, ds.Date, catCryptoReal, ds.GainUSD)
		}
	}
	for _, v := range c.d.Valuations {
		add(v.AccountID, v.Date, catCryptoUnreal, v.GainUSD)
	}
	return out
}

// drill builds the transactions query of a cell.
func (c *ctx) drill(kv ...string) string {
	q := url.Values{}
	if c.o.Entity != "" {
		q.Set("entity", c.o.Entity)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q.Encode()
}

// months lists the report's months.
func (c *ctx) months() []string { return fin.MonthList(c.o.From, c.o.To) }

// report starts a report.
func (c *ctx) report(id, title string, extra ...string) Report {
	return Report{ID: id, Title: title, Params: c.o.params(extra...), Currency: c.cur}
}

// finish attaches the collected notes.
func (c *ctx) finish(r Report) Report {
	r.Notes = append(r.Notes, c.notes...)
	return r
}

func pct(num, den Dec) *Dec {
	if den == 0 {
		return nil
	}
	v := num.Div(den.Abs())
	return &v
}

func numPtr(p *Dec) Cell {
	if p == nil {
		return Cell{}
	}
	return Num(*p)
}

func money(key, label string) Column { return Column{Key: key, Label: label, Kind: ColMoney} }
func text(key, label string) Column  { return Column{Key: key, Label: label, Kind: ColText} }

func joinIDs(ids []string) string { return strings.Join(ids, " ") }
