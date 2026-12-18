package fin

import (
	"fmt"
	"sort"
	"strings"
)

// SourceCounterparty marks a suggestion taken from the counterparty's
// default category.
const SourceCounterparty = "counterparty"

// Confidence of each suggestion source.
const (
	ConfidenceRule         = 0.95
	ConfidenceCounterparty = 0.85
	confidenceHistoryMin   = 0.6
	confidenceHistoryMax   = 0.9
)

// SuggestIndex holds what Suggest looks up, built once per batch: the
// enabled rules in priority order, templates, categories, counterparties
// by account and name, and the confirmed history by counterparty.
type SuggestIndex struct {
	rules     []suggestRule
	templates map[string]Template
	cats      map[string]Category
	cps       map[string]Counterparty
	cpByAcct  map[string]string
	cpByName  map[string]string
	history   map[string]*historyGroup
}

// suggestRule is an enabled rule with its condition texts folded once.
type suggestRule struct {
	Rule
	cp, desc string
}

// historyScan bounds how many recent payments of one counterparty are
// searched for a similar amount, so a counterparty with years of history
// does not make a batch quadratic.
const historyScan = 500

// historyGroup is the confirmed transactions under one counterparty key,
// newest first, with the most frequent categorisation.
type historyGroup struct {
	txns  []*Txn
	sigs  []string
	count map[string]int
	best  string // most frequent signature (ties: the newest)
	bestT *Txn   // newest txn with the best signature
}

// NewSuggestIndex indexes d for Suggest. The dataset must not change while
// the index is in use.
func NewSuggestIndex(d *Dataset) *SuggestIndex {
	ix := &SuggestIndex{
		templates: map[string]Template{},
		cats:      map[string]Category{},
		cps:       map[string]Counterparty{},
		cpByAcct:  map[string]string{},
		cpByName:  map[string]string{},
		history:   map[string]*historyGroup{},
	}
	for _, r := range d.Rules {
		if r.Enabled {
			ix.rules = append(ix.rules, suggestRule{r, quickFold(r.When.Counterparty), quickFold(r.When.Description)})
		}
	}
	sort.SliceStable(ix.rules, func(i, j int) bool { return ix.rules[i].Priority < ix.rules[j].Priority })
	for _, t := range d.Templates {
		ix.templates[t.ID] = t
	}
	for _, c := range d.Categories {
		ix.cats[c.ID] = c
	}
	for _, c := range d.Counterparties {
		ix.cps[c.ID] = c
		for _, a := range c.Accounts {
			for _, k := range AccountNumberKeys(a) {
				ix.cpByAcct[k] = c.ID
			}
		}
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if f := quickFold(n); f != "" {
				ix.cpByName[f] = c.ID
			}
		}
	}
	// Newest first; equal dates by id, so the order does not depend on
	// the order the store returned.
	conf := make([]*Txn, 0, len(d.Txns))
	for i := range d.Txns {
		t := &d.Txns[i]
		if t.Status == TxnConfirmed && len(t.Splits) > 0 && t.PairID == "" {
			conf = append(conf, t)
		}
	}
	sort.Slice(conf, func(i, j int) bool {
		if conf[i].Date != conf[j].Date {
			return conf[i].Date > conf[j].Date
		}
		return conf[i].ID > conf[j].ID
	})
	for _, t := range conf {
		k := ix.historyKey(*t)
		if k == "" {
			continue
		}
		g := ix.history[k]
		if g == nil {
			g = &historyGroup{count: map[string]int{}}
			ix.history[k] = g
		}
		sig := splitSignature(t.Splits)
		g.txns = append(g.txns, t)
		g.sigs = append(g.sigs, sig)
		g.count[sig]++
		if g.count[sig] > g.count[g.best] || g.best == "" {
			g.best = sig
		}
	}
	for _, g := range ix.history {
		for i, s := range g.sigs {
			if s == g.best {
				g.bestT = g.txns[i]
				break
			}
		}
	}
	return ix
}

// Counterparty finds the counterparty record of t: its own id, else the
// counterparty account, else the name or one of the aliases. It returns
// "" when nothing is known.
func (ix *SuggestIndex) Counterparty(t Txn) string {
	if t.CounterpartyID != "" {
		return t.CounterpartyID
	}
	for _, k := range AccountNumberKeys(t.CounterpartyAccount) {
		if id, ok := ix.cpByAcct[k]; ok {
			return id
		}
	}
	return ix.cpByName[quickFold(t.Counterparty)]
}

// historyKey groups history by counterparty id, else folded name, else
// counterparty account.
func (ix *SuggestIndex) historyKey(t Txn) string {
	if id := ix.Counterparty(t); id != "" {
		return "id:" + id
	}
	if f := quickFold(t.Counterparty); f != "" {
		return "name:" + f
	}
	if k := AccountNumberKeys(t.CounterpartyAccount); len(k) > 0 {
		return "acct:" + k[len(k)-1]
	}
	return ""
}

// splitSignature names a categorisation independent of the amount: the
// categories, dimensions and proportions of the parts.
func splitSignature(splits []Split) string {
	var total Dec
	for _, s := range splits {
		total += s.Amount
	}
	var b strings.Builder
	for _, s := range splits {
		b.WriteString(s.Category)
		keys := make([]string, 0, len(s.Dims))
		for k := range s.Dims {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString("|" + k + "=" + s.Dims[k])
		}
		if len(splits) > 1 && total != 0 {
			b.WriteString("@" + s.Amount.Div(total).Round(4).String())
		}
		b.WriteString(";")
	}
	return b.String()
}

// Suggest proposes the splits of t and says where they came from. The
// order: the first matching rule by priority (a template rule applies its
// template), then the counterparty's default category, then history — the
// newest confirmed payment of the same counterparty with an amount within
// 20% (its splits are copied in the same proportions), or, without one,
// the counterparty's most frequent categorisation. It returns nil, nil
// when nothing is known.
func Suggest(t Txn, d *Dataset, ix *SuggestIndex) ([]Split, *Suggestion) {
	if ix == nil {
		ix = NewSuggestIndex(d)
	}
	text, cp := quickFold(t.Description+" "+t.Reference), quickFold(t.Counterparty)
	cpID := ix.Counterparty(t)
	tc := t
	tc.CounterpartyID = cpID
	for _, r := range ix.rules {
		if !r.When.matches(tc, text, cp, r.cp, r.desc) {
			continue
		}
		s := &Suggestion{Source: SourceRule, RuleID: r.ID, Confidence: ConfidenceRule, Why: fmt.Sprintf("Rule “%s”", r.Name)}
		if r.Then.TemplateID != "" {
			tpl, ok := ix.templates[r.Then.TemplateID]
			if !ok {
				continue // a rule pointing at a deleted template cannot apply
			}
			s.TemplateID = tpl.ID
			return ix.withCashClass(ApplyTemplate(t, tpl)), s
		}
		return ix.withCashClass([]Split{{Amount: t.Amount, Category: r.Then.Category, Dims: ruleCopyDims(r.Then.Dims), CashClass: r.Then.CashClass}}), s
	}
	if c, ok := ix.cps[cpID]; ok && c.Category != "" {
		s := &Suggestion{Source: SourceCounterparty, Confidence: ConfidenceCounterparty,
			Why: fmt.Sprintf("Default category of %s", c.Name)}
		return ix.withCashClass([]Split{{Amount: t.Amount, Category: c.Category, Dims: ruleCopyDims(c.Dims)}}), s
	}
	g := ix.history[ix.historyKey(tc)]
	if g == nil {
		return nil, nil
	}
	name := t.Counterparty
	if c, ok := ix.cps[cpID]; ok {
		name = c.Name
	}
	verb := "to"
	if t.Amount > 0 {
		verb = "from"
	}
	for i, h := range g.txns {
		if i == historyScan {
			break
		}
		if h.ID == t.ID || h.Amount.Sign() != t.Amount.Sign() || !historyClose(h.Amount, t.Amount) {
			continue
		}
		n := g.count[g.sigs[i]]
		s := &Suggestion{Source: SourceHistory, FromTxn: h.ID, Confidence: historyConfidence(n),
			Why: fmt.Sprintf("Like %s", historyPhrase(n, verb, name))}
		return ScaleSplits(h.Splits, h.Amount, t.Amount), s
	}
	h := g.bestT
	if h == nil || h.ID == t.ID || h.Amount.Sign() != t.Amount.Sign() {
		// Look for the newest txn in the same direction instead.
		h = nil
		for _, x := range g.txns {
			if x.ID != t.ID && x.Amount.Sign() == t.Amount.Sign() {
				h = x
				break
			}
		}
		if h == nil {
			return nil, nil
		}
	}
	n := g.count[splitSignature(h.Splits)]
	s := &Suggestion{Source: SourceHistory, FromTxn: h.ID, Confidence: historyConfidence(n) - 0.1,
		Why: fmt.Sprintf("Most frequent categorisation of %s (%d of %d)", name, n, len(g.txns))}
	if s.Confidence < confidenceHistoryMin {
		s.Confidence = confidenceHistoryMin
	}
	return ScaleSplits(h.Splits, h.Amount, t.Amount), s
}

func historyPhrase(n int, dir, name string) string {
	if n == 1 {
		return fmt.Sprintf("an earlier payment %s %s", dir, name)
	}
	return fmt.Sprintf("%d earlier payments %s %s", n, dir, name)
}

// historyConfidence grows with the number of confirmed payments that
// agree: 0.6 for one, +0.1 for each more, at most 0.9.
func historyConfidence(n int) float64 {
	c := confidenceHistoryMin + 0.1*float64(n-1)
	if c > confidenceHistoryMax {
		c = confidenceHistoryMax
	}
	if c < confidenceHistoryMin {
		c = confidenceHistoryMin
	}
	return c
}

// historyClose: |past−now| ≤ 20% of |now|, in integers (no big.Int on
// the hot path).
func historyClose(past, now Dec) bool {
	diff := int64((past - now).Abs())
	base := int64(now.Abs())
	if diff > base { // also keeps diff*5 from overflowing below
		return false
	}
	return diff*5 <= base
}

// withCashClass fills an empty cash class from the category's default.
func (ix *SuggestIndex) withCashClass(splits []Split) []Split {
	for i := range splits {
		if splits[i].CashClass == "" {
			splits[i].CashClass = ix.cats[splits[i].Category].CashClass
		}
	}
	return splits
}
