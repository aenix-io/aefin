package service

import (
	"sort"
	"strconv"
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

// Meta is the small reference data every screen needs.
type Meta struct {
	Settings       fin.Settings       `json:"settings"`
	Entities       []fin.Entity       `json:"entities"`
	Accounts       []fin.Account      `json:"accounts"`
	Categories     []fin.Category     `json:"categories"`
	Dims           []fin.DimKind      `json:"dims"`
	Templates      []fin.Template     `json:"templates"`
	Rules          []fin.Rule         `json:"rules"`
	Counterparties []fin.Counterparty `json:"counterparties"`
	Budgets        []BudgetRef        `json:"budgets"`
	Closes         []fin.Close        `json:"closes"`
	AccountMaps    []fin.AccountMap   `json:"account_maps"`
	Version        string             `json:"version"`
}

// BudgetRef names a budget version.
type BudgetRef struct {
	ID     string `json:"id"`
	Entity string `json:"entity"`
	Year   int    `json:"year"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// Meta answers the reference data.
func (s *Service) Meta(v Visitor) (Meta, error) {
	d, ver := s.store.DataVersion()
	m := Meta{Settings: d.Settings, Entities: d.Entities, Accounts: d.Accounts, Categories: d.Categories, Dims: d.Dims,
		Templates: d.Templates, Rules: d.Rules, Counterparties: d.Counterparties, Closes: d.Closes, AccountMaps: d.AccountMaps,
		Version: strconv.FormatUint(ver, 10)}
	for _, b := range d.Budgets {
		m.Budgets = append(m.Budgets, BudgetRef{b.ID, b.EntityID, b.Year, b.Name, b.Active})
	}
	m.Dims = s.hideDims(v, m.Dims)
	return m, nil
}

// hideDims is a no-op today: names of people are not secret, amounts are.
func (s *Service) hideDims(_ Visitor, dims []fin.DimKind) []fin.DimKind { return dims }

// TxnFilter selects transactions.
type TxnFilter struct {
	Entity, Account, Month, From, To string
	Status                           []string // new, suggested, confirmed; "unconfirmed" = new+suggested
	Category                         string   // includes the category's children
	Dims                             map[string]string
	Counterparty                     string
	Q                                string
	Pair, Chain                      string // "yes", "no" or an id
	Min, Max                         *fin.Dec
	Source                           string
	IDs                              []string
	Sort                             string
	Limit, Offset                    int
}

// TxnList is a page of transactions.
type TxnList struct {
	Items  []fin.Txn `json:"items"`
	Total  int       `json:"total"`
	SumUSD fin.Dec   `json:"sum_usd"`
	// SumEntity is the sum in the entity's currency when one entity is
	// selected.
	SumEntity fin.Dec `json:"sum_entity"`
}

// Txns lists transactions.
func (s *Service) Txns(v Visitor, f TxnFilter) (TxnList, error) {
	d := s.store.Data()
	items := filterTxns(&d, f)
	out := TxnList{Total: len(items)}
	for _, t := range items {
		out.SumUSD += t.USDAmount
		out.SumEntity += t.EntityAmount
	}
	if f.Entity == "" {
		out.SumEntity = 0
	}
	switch f.Sort {
	case "amount":
		sort.SliceStable(items, func(i, j int) bool { return items[i].USDAmount < items[j].USDAmount })
	case "-amount":
		sort.SliceStable(items, func(i, j int) bool { return items[i].USDAmount > items[j].USDAmount })
	case "date_asc":
		sort.SliceStable(items, func(i, j int) bool { return items[i].Date < items[j].Date })
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 500
	}
	if limit > 20000 {
		limit = 20000
	}
	if f.Offset > len(items) {
		f.Offset = len(items)
	}
	end := min(f.Offset+limit, len(items))
	out.Items = s.maskTxns(v, &d, items[f.Offset:end])
	return out, nil
}

func filterTxns(d *fin.Dataset, f TxnFilter) []fin.Txn {
	cats := categoryClosure(d.Categories, f.Category)
	status := map[string]bool{}
	for _, st := range f.Status {
		if st == "unconfirmed" {
			status[fin.TxnNew], status[fin.TxnSuggested] = true, true
			continue
		}
		status[st] = true
	}
	ids := map[string]bool{}
	for _, id := range f.IDs {
		ids[id] = true
	}
	q := fin.Fold(f.Q)
	var out []fin.Txn
	for _, t := range d.Txns {
		if f.Entity != "" && t.EntityID != f.Entity || f.Account != "" && t.AccountID != f.Account {
			continue
		}
		if f.Month != "" && fin.Month(t.Date) != f.Month || f.From != "" && t.Date < from(f.From) || f.To != "" && t.Date > to(f.To) {
			continue
		}
		if len(status) > 0 && !status[t.Status] || len(ids) > 0 && !ids[t.ID] {
			continue
		}
		if f.Counterparty != "" && t.CounterpartyID != f.Counterparty {
			continue
		}
		if f.Source != "" && (t.Suggestion == nil || t.Suggestion.Source != f.Source) {
			continue
		}
		if !matchRef(f.Pair, t.PairID) || !matchRef(f.Chain, t.ChainID) {
			continue
		}
		if f.Min != nil && t.Amount.Abs() < *f.Min || f.Max != nil && t.Amount.Abs() > *f.Max {
			continue
		}
		if cats != nil || len(f.Dims) > 0 {
			hit := false
			for _, sp := range t.Splits {
				if cats != nil && !cats[sp.Category] {
					continue
				}
				ok := true
				for k, want := range f.Dims {
					if sp.Dims[k] != want {
						ok = false
						break
					}
				}
				if ok {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if q != "" && !strings.Contains(fin.Fold(t.Counterparty+" "+t.Description+" "+t.Reference+" "+t.VS+" "+t.Note+" "+t.Amount.String()), q) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// from and to accept a month or a date.
func from(s string) string {
	if len(s) == 7 {
		return s + "-01"
	}
	return s
}

func to(s string) string {
	if len(s) == 7 {
		return s + "-31"
	}
	return s
}

func matchRef(want, have string) bool {
	switch want {
	case "":
		return true
	case "yes":
		return have != ""
	case "no":
		return have == ""
	}
	return want == have
}

// categoryClosure is the category and all its descendants; nil for "".
func categoryClosure(cats []fin.Category, id string) map[string]bool {
	if id == "" {
		return nil
	}
	out := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for _, c := range cats {
			if out[c.Parent] && !out[c.ID] {
				out[c.ID] = true
				changed = true
			}
		}
	}
	return out
}

// maskTxns hides per-person payroll amounts from non-admins: the splits
// of payroll categories that name a person lose the person.
func (s *Service) maskTxns(v Visitor, d *fin.Dataset, ts []fin.Txn) []fin.Txn {
	if v.Admin {
		return ts
	}
	payroll := map[string]bool{}
	for _, c := range d.Categories {
		if c.Payroll {
			payroll[c.ID] = true
		}
	}
	for _, c := range d.Categories {
		if payroll[c.Parent] {
			payroll[c.ID] = true
		}
	}
	out := make([]fin.Txn, len(ts))
	for i, t := range ts {
		masked := false
		for _, sp := range t.Splits {
			if payroll[sp.Category] && sp.Dims[fin.DimPerson] != "" {
				masked = true
			}
		}
		if !masked {
			out[i] = t
			continue
		}
		c := t
		c.Splits = make([]fin.Split, len(t.Splits))
		for j, sp := range t.Splits {
			c.Splits[j] = sp
			if payroll[sp.Category] && sp.Dims[fin.DimPerson] != "" {
				dims := map[string]string{}
				for k, val := range sp.Dims {
					if k != fin.DimPerson {
						dims[k] = val
					}
				}
				c.Splits[j].Dims = dims
			}
		}
		c.Counterparty, c.CounterpartyAccount, c.Description = "Payroll", "", "Payroll"
		c.Raw = nil
		out[i] = c
	}
	return out
}

// TxnDetail is a transaction with everything around it.
type TxnDetail struct {
	Txn          fin.Txn            `json:"txn"`
	Account      fin.Account        `json:"account"`
	Counterparty *fin.Counterparty  `json:"counterparty"`
	Pair         *fin.Pair          `json:"pair"`
	PairTxn      *fin.Txn           `json:"pair_txn"`
	Chain        *fin.Chain         `json:"chain"`
	Allocations  []fin.Allocation   `json:"allocations"`
	Invoices     []fin.Invoice      `json:"invoices"`
	Documents    []fin.Document     `json:"documents"`
	History      []HistoryEntry     `json:"history"`
	Proposals    Proposals          `json:"proposals"`
	Locked       bool               `json:"locked"`
}

// Proposals are the pairs and invoice matches proposed for a line.
type Proposals struct {
	Pairs   []fin.PairProposal  `json:"pairs"`
	Matches []fin.MatchProposal `json:"matches"`
}

// HistoryEntry is one commit that touched a record.
type HistoryEntry struct {
	Actor   string `json:"actor"`
	At      string `json:"at"`
	Summary string `json:"summary"`
}

// Txn answers one transaction with its surroundings.
func (s *Service) Txn(v Visitor, id string) (TxnDetail, error) {
	d := s.store.Data()
	x := newIndex(&d)
	t, ok := x.Txn(id)
	if !ok {
		return TxnDetail{}, notFound("transaction", id)
	}
	out := TxnDetail{Txn: s.maskTxns(v, &d, []fin.Txn{t})[0], Locked: locked(&d, t)}
	out.Account, _ = x.Account(t.AccountID)
	if c, ok := x.Counterparty(t.CounterpartyID); ok {
		out.Counterparty = &c
	}
	if p, ok := x.Pair(t.PairID); ok {
		out.Pair = &p
		other := p.In
		if other == t.ID {
			other = p.Out
		}
		if o, ok := x.Txn(other); ok {
			out.PairTxn = &o
		}
	}
	if c, ok := x.Chain(t.ChainID); ok {
		out.Chain = &c
	}
	for _, a := range d.Allocations {
		if a.TxnID == t.ID {
			out.Allocations = append(out.Allocations, a)
			if inv, ok := x.Invoice(a.InvoiceID); ok {
				out.Invoices = append(out.Invoices, inv)
			}
		}
	}
	docs := map[string]bool{}
	for _, id := range t.DocIDs {
		docs[id] = true
	}
	for _, doc := range d.Documents {
		if docs[doc.ID] {
			out.Documents = append(out.Documents, doc)
		}
	}
	out.History = s.history(store.TxnPath(t))
	if t.PairID == "" {
		for _, p := range fin.ProposePairs(d.Txns, d.Accounts, d.Entities, d.Pairs) {
			if p.Out == t.ID || p.In == t.ID {
				out.Proposals.Pairs = append(out.Proposals.Pairs, p)
			}
		}
	}
	out.Proposals.Matches = fin.ProposeMatches(t, d.Invoices, d.Allocations)
	return out, nil
}

// TxnEdit changes a line: its splits, counterparty, note, documents.
type TxnEdit struct {
	Version        string       `json:"version"`
	Splits         *[]fin.Split `json:"splits"`
	CounterpartyID *string      `json:"counterparty_id"`
	Note           *string      `json:"note"`
	Docs           *[]string    `json:"docs"`
	Template       string       `json:"template"`
}

// EditTxn edits a line. Splits edited by an editor become a suggestion
// (by that editor); the owner's edit of a confirmed line keeps it
// confirmed.
func (s *Service) EditTxn(v Visitor, id string, e TxnEdit) (fin.Txn, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Txn{}, "", err
	}
	var out fin.Txn
	token, err := s.commit(v, "edit transaction "+id, func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		t, ok := x.Txn(id)
		if !ok {
			return nil, notFound("transaction", id)
		}
		if e.Version != "" && e.Version != t.Version {
			return nil, conflict(t)
		}
		if locked(d, t) {
			return nil, errLocked(t)
		}
		if e.Template != "" {
			tpl, ok := findTemplate(d, e.Template)
			if !ok {
				return nil, notFound("split template", e.Template)
			}
			sp := fin.ApplyTemplate(t, tpl)
			e.Splits = &sp
		}
		if e.Splits != nil {
			t.Splits = normaliseSplits(d, *e.Splits)
			if err := fin.ValidateSplits(t, d.Categories); err != nil {
				return nil, invalid("%s", err.Error())
			}
			if t.Status == fin.TxnConfirmed && !v.Admin || v.MCP {
				t.Status = fin.TxnSuggested
			}
			if t.Status != fin.TxnConfirmed {
				t.Status = fin.TxnSuggested
				t.Suggestion = &fin.Suggestion{Source: sourceOf(v, e.Template), TemplateID: e.Template, Confidence: 1, By: v.Login, Why: "Set by " + v.Login}
			}
		}
		if e.CounterpartyID != nil {
			if *e.CounterpartyID != "" {
				if _, ok := x.Counterparty(*e.CounterpartyID); !ok {
					return nil, notFound("counterparty", *e.CounterpartyID)
				}
			}
			t.CounterpartyID = *e.CounterpartyID
		}
		if e.Note != nil {
			t.Note = *e.Note
		}
		if e.Docs != nil {
			t.DocIDs = *e.Docs
		}
		out = t
		return []store.Write{{Path: store.TxnPath(t), Value: t}}, nil
	})
	if err != nil {
		return fin.Txn{}, "", err
	}
	out.Version = store.Version(out)
	return out, token, nil
}

func sourceOf(v Visitor, template string) string {
	switch {
	case v.MCP:
		return fin.SourceClaude
	case template != "":
		return fin.SourceTemplate
	}
	return "manual"
}

func findTemplate(d *fin.Dataset, id string) (fin.Template, bool) {
	for _, t := range d.Templates {
		if t.ID == id {
			return t, true
		}
	}
	return fin.Template{}, false
}

// normaliseSplits fills each split's cash class from its category when
// it is empty and drops empty dimension values.
func normaliseSplits(d *fin.Dataset, in []fin.Split) []fin.Split {
	cats := fin.Index(d.Categories, func(c fin.Category) string { return c.ID })
	out := make([]fin.Split, len(in))
	for i, sp := range in {
		if sp.CashClass == "" {
			if j, ok := cats[sp.Category]; ok {
				sp.CashClass = d.Categories[j].CashClass
			}
			if sp.CashClass == "" {
				sp.CashClass = fin.CashOperating
			}
		}
		if len(sp.Dims) > 0 {
			dims := map[string]string{}
			for k, val := range sp.Dims {
				if val != "" {
					dims[k] = val
				}
			}
			sp.Dims = dims
		}
		out[i] = sp
	}
	return out
}

// ManualTxn is a line typed in: a cash payment, a correction, or an
// adjustment to a closed month (Reason required then).
type ManualTxn struct {
	Entity         string      `json:"entity"`
	Account        string      `json:"account"`
	Date           string      `json:"date"`
	Amount         fin.Dec     `json:"amount"`
	Currency       string      `json:"currency"`
	Description    string      `json:"description"`
	CounterpartyID string      `json:"counterparty_id"`
	Splits         []fin.Split `json:"splits"`
	Reason         string      `json:"reason"`
	Rate           fin.Dec     `json:"rate"`
}

// AddTxn adds a manual line or an adjustment.
func (s *Service) AddTxn(v Visitor, m ManualTxn) (fin.Txn, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Txn{}, "", err
	}
	var out fin.Txn
	token, err := s.commit(v, "add a manual line", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		acc, ok := x.Account(m.Account)
		if !ok {
			return nil, notFound("account", m.Account)
		}
		ent, _ := x.Entity(acc.EntityID)
		if !validDate(m.Date) {
			return nil, invalid("The date %q is not a date (YYYY-MM-DD).", m.Date)
		}
		if m.Amount.IsZero() {
			return nil, invalid("The amount is zero.")
		}
		cur := m.Currency
		if cur == "" {
			cur = acc.Currency
		}
		t := fin.Txn{ID: NewID("t_"), EntityID: acc.EntityID, AccountID: acc.ID, Date: m.Date, Amount: m.Amount, Currency: cur,
			Description: m.Description, CounterpartyID: m.CounterpartyID, Status: fin.TxnSuggested}
		if c, ok := x.Counterparty(m.CounterpartyID); ok {
			t.Counterparty = c.Name
		}
		if fin.LockedFor(d.Closes, t.EntityID, t.Date) {
			if strings.TrimSpace(m.Reason) == "" {
				return nil, fail(423, "monthClosed", "%s is closed. Say why this adjustment is needed.", fin.Month(t.Date))
			}
			t.Adjustment, t.Reason = true, strings.TrimSpace(m.Reason)
		}
		t.Fingerprint = "manual:" + t.ID
		t.Splits = m.Splits
		if len(t.Splits) == 0 {
			t.Splits = []fin.Split{{Amount: t.Amount}}
		}
		t.Splits = normaliseSplits(d, t.Splits)
		if err := fin.ValidateSplits(t, d.Categories); err != nil {
			return nil, invalid("%s", err.Error())
		}
		book := fin.NewRateBook(d.Rates)
		if err := fin.Convert(&t, ent, book, m.Rate); err != nil {
			return nil, invalid("%s", err.Error())
		}
		t.Suggestion = &fin.Suggestion{Source: "manual", Confidence: 1, By: v.Login, Why: "Typed in by " + v.Login}
		out = t
		return []store.Write{{Path: store.TxnPath(t), Value: t}}, nil
	})
	if err != nil {
		return fin.Txn{}, "", err
	}
	out.Version = store.Version(out)
	return out, token, nil
}

func validDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range s {
		if i == 4 || i == 7 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Search finds lines, counterparties and invoices for the palette.
type SearchResult struct {
	Txns           []fin.Txn          `json:"txns"`
	Counterparties []fin.Counterparty `json:"counterparties"`
	Invoices       []fin.Invoice      `json:"invoices"`
}

// Search answers the command palette.
func (s *Service) Search(v Visitor, q string) SearchResult {
	d := s.store.Data()
	q = fin.Fold(q)
	var out SearchResult
	if q == "" {
		return out
	}
	for _, t := range filterTxns(&d, TxnFilter{Q: q}) {
		out.Txns = append(out.Txns, t)
		if len(out.Txns) == 20 {
			break
		}
	}
	out.Txns = s.maskTxns(v, &d, out.Txns)
	for _, c := range d.Counterparties {
		if strings.Contains(fin.Fold(c.Name+" "+strings.Join(c.Aliases, " ")+" "+c.RegID), q) {
			out.Counterparties = append(out.Counterparties, c)
			if len(out.Counterparties) == 10 {
				break
			}
		}
	}
	for _, i := range d.Invoices {
		if strings.Contains(fin.Fold(i.Number+" "+i.VS), q) {
			out.Invoices = append(out.Invoices, i)
			if len(out.Invoices) == 10 {
				break
			}
		}
	}
	return out
}
