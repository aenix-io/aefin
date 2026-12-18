package service

import (
	"sort"
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

// ReviewQueue is the month's unconfirmed lines.
type ReviewQueue struct {
	Items  []fin.Txn           `json:"items"`
	Counts []ReviewCount       `json:"counts"`
	Pairs  []fin.PairProposal  `json:"pairs"`
}

// ReviewCount is how many lines wait per entity and month.
type ReviewCount struct {
	Entity string `json:"entity"`
	Month  string `json:"month"`
	Count  int    `json:"count"`
}

// Review answers the queue, oldest first.
func (s *Service) Review(v Visitor, entity, month string) (ReviewQueue, error) {
	d := s.store.Data()
	counts := map[[2]string]int{}
	var items []fin.Txn
	for _, t := range d.Txns {
		if t.Status == fin.TxnConfirmed {
			continue
		}
		counts[[2]string{t.EntityID, fin.Month(t.Date)}]++
		if entity != "" && t.EntityID != entity || month != "" && fin.Month(t.Date) != month {
			continue
		}
		items = append(items, t)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date < items[j].Date
		}
		return items[i].ID < items[j].ID
	})
	out := ReviewQueue{Items: s.maskTxns(v, &d, items)}
	for k, n := range counts {
		out.Counts = append(out.Counts, ReviewCount{k[0], k[1], n})
	}
	sort.Slice(out.Counts, func(i, j int) bool {
		if out.Counts[i].Entity != out.Counts[j].Entity {
			return out.Counts[i].Entity < out.Counts[j].Entity
		}
		return out.Counts[i].Month < out.Counts[j].Month
	})
	in := map[string]bool{}
	for _, t := range items {
		in[t.ID] = true
	}
	for _, p := range fin.ProposePairs(d.Txns, d.Accounts, d.Entities, d.Pairs) {
		if in[p.Out] || in[p.In] {
			out.Pairs = append(out.Pairs, p)
		}
	}
	return out, nil
}

// ConfirmItem confirms one line, optionally with corrected splits.
type ConfirmItem struct {
	ID      string       `json:"id"`
	Version string       `json:"version"`
	Splits  *[]fin.Split `json:"splits"`
}

// RuleOffer proposes a rule made from the owner's correction.
type RuleOffer struct {
	Txn        string        `json:"txn"`
	Rule       fin.Rule      `json:"rule"`
	Template   *fin.Template `json:"template"`
	WouldApply int           `json:"would_apply"`
}

// ConfirmResult is what Confirm did.
type ConfirmResult struct {
	Txns      []fin.Txn  `json:"txns"`
	Undo      string     `json:"undo"`
	RuleOffer *RuleOffer `json:"rule_offer,omitempty"`
}

// Confirm confirms lines: all of them or none. Only the owner confirms,
// and never over MCP.
func (s *Service) Confirm(v Visitor, items []ConfirmItem) (ConfirmResult, error) {
	if err := v.ownerOnly(); err != nil {
		return ConfirmResult{}, err
	}
	if len(items) == 0 {
		return ConfirmResult{}, invalid("Nothing to confirm.")
	}
	var out ConfirmResult
	var corrected *fin.Txn
	var correctedSplits []fin.Split
	token, err := s.commit(v, confirmSummary(len(items)), func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		var ws []store.Write
		out.Txns = nil
		for _, it := range items {
			t, ok := x.Txn(it.ID)
			if !ok {
				return nil, notFound("transaction", it.ID)
			}
			if it.Version != "" && it.Version != t.Version {
				return nil, conflict(t)
			}
			if locked(d, t) {
				return nil, errLocked(t)
			}
			before := t.Splits
			if it.Splits != nil {
				t.Splits = normaliseSplits(d, *it.Splits)
			}
			for _, sp := range t.Splits {
				if sp.Category == "" {
					return nil, invalid("%s %s %s has a part without a category. Set it before confirming.", t.Date, t.Counterparty, t.Amount)
				}
			}
			if err := fin.ValidateSplits(t, d.Categories); err != nil {
				return nil, invalid("%s %s: %s", t.Date, t.Counterparty, err.Error())
			}
			if it.Splits != nil && t.Suggestion != nil && !sameSplits(before, t.Splits) && corrected == nil {
				c := t
				corrected = &c
				correctedSplits = t.Splits
			}
			t.Status = fin.TxnConfirmed
			t.ConfirmedBy, t.ConfirmedAt = v.Login, s.stamp()
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			lw, err := lotWrites(d, t)
			if err != nil {
				return nil, err
			}
			ws = append(ws, lw...)
			d.Lots = mergeLots(d.Lots, lw)
			t.Version = store.Version(t)
			out.Txns = append(out.Txns, t)
		}
		return ws, nil
	})
	if err != nil {
		return ConfirmResult{}, err
	}
	for i := range out.Txns {
		out.Txns[i].Version = store.Version(withoutVersion(out.Txns[i]))
	}
	out.Undo = token
	if corrected != nil {
		d := s.store.Data()
		r, tpl := fin.RuleFromCorrection(*corrected, correctedSplits, ruleName(*corrected))
		out.RuleOffer = &RuleOffer{Txn: corrected.ID, Rule: r, Template: tpl, WouldApply: wouldApply(&d, r, corrected.ID)}
	}
	return out, nil
}

func withoutVersion(t fin.Txn) fin.Txn { t.Version = ""; return t }

func confirmSummary(n int) string {
	if n == 1 {
		return "confirm a line"
	}
	return "confirm lines"
}

func sameSplits(a, b []fin.Split) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Amount != b[i].Amount || a[i].Category != b[i].Category || len(a[i].Dims) != len(b[i].Dims) {
			return false
		}
		for k, v := range a[i].Dims {
			if b[i].Dims[k] != v {
				return false
			}
		}
	}
	return true
}

func ruleName(t fin.Txn) string {
	name := strings.TrimSpace(t.Counterparty)
	if name == "" {
		name = strings.TrimSpace(t.Description)
	}
	if len(name) > 40 {
		name = name[:40]
	}
	if name == "" {
		name = "New rule"
	}
	return name
}

func wouldApply(d *fin.Dataset, r fin.Rule, except string) int {
	n := 0
	for _, t := range d.Txns {
		if t.Status != fin.TxnConfirmed && t.ID != except && r.Matches(t) {
			n++
		}
	}
	return n
}

// Unconfirm returns lines to the queue.
func (s *Service) Unconfirm(v Visitor, ids []string) ([]fin.Txn, string, error) {
	if err := v.ownerOnly(); err != nil {
		return nil, "", err
	}
	var out []fin.Txn
	token, err := s.commit(v, "return lines to review", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		var ws []store.Write
		out = nil
		for _, id := range ids {
			t, ok := x.Txn(id)
			if !ok {
				return nil, notFound("transaction", id)
			}
			if locked(d, t) {
				return nil, errLocked(t)
			}
			t.Status, t.ConfirmedBy, t.ConfirmedAt = fin.TxnSuggested, "", ""
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			out = append(out, t)
		}
		return ws, nil
	})
	return out, token, err
}

// Resuggest runs the suggestions again on unconfirmed lines (all, or the
// ids), after rules or templates changed. Lines an editor or Claude set
// by hand keep their suggestion.
func (s *Service) Resuggest(v Visitor, ids []string) (int, string, error) {
	if err := v.canEdit(); err != nil {
		return 0, "", err
	}
	changed := 0
	token, err := s.commit(v, "suggest categories again", func(d *fin.Dataset) ([]store.Write, error) {
		want := map[string]bool{}
		for _, id := range ids {
			want[id] = true
		}
		ix := fin.NewSuggestIndex(d)
		var ws []store.Write
		changed = 0
		for _, t := range d.Txns {
			if t.Status == fin.TxnConfirmed || len(want) > 0 && !want[t.ID] || locked(d, t) || t.PairID != "" {
				continue
			}
			if t.Suggestion != nil && (t.Suggestion.Source == "manual" || t.Suggestion.Source == fin.SourceClaude) {
				continue
			}
			sp, sg := fin.Suggest(t, d, ix)
			if sg == nil {
				continue
			}
			if sameSplits(sp, t.Splits) && t.Suggestion != nil && t.Suggestion.Source == sg.Source && t.Suggestion.RuleID == sg.RuleID {
				continue
			}
			t.Splits, t.Suggestion, t.Status = sp, sg, fin.TxnSuggested
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			changed++
		}
		return ws, nil
	})
	return changed, token, err
}

// Proposal is Claude's categorisation of one line, over MCP.
type Proposal struct {
	ID         string      `json:"id"`
	Splits     []fin.Split `json:"splits"`
	Why        string      `json:"why"`
	Confidence float64     `json:"confidence"`
}

// Propose stores Claude's proposals as suggestions; it never confirms.
func (s *Service) Propose(v Visitor, ps []Proposal) ([]fin.Txn, string, error) {
	if err := v.canEdit(); err != nil {
		return nil, "", err
	}
	var out []fin.Txn
	token, err := s.commit(v, "Claude proposes categories", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		var ws []store.Write
		out = nil
		for _, p := range ps {
			t, ok := x.Txn(p.ID)
			if !ok {
				return nil, notFound("transaction", p.ID)
			}
			if t.Status == fin.TxnConfirmed {
				return nil, invalid("%s %s is already confirmed; Claude proposes only for lines in review.", t.Date, t.Counterparty)
			}
			if locked(d, t) {
				return nil, errLocked(t)
			}
			t.Splits = normaliseSplits(d, p.Splits)
			if err := fin.ValidateSplits(t, d.Categories); err != nil {
				return nil, invalid("%s: %s", p.ID, err.Error())
			}
			conf := p.Confidence
			if conf <= 0 || conf > 1 {
				conf = 0.7
			}
			t.Status = fin.TxnSuggested
			t.Suggestion = &fin.Suggestion{Source: fin.SourceClaude, Confidence: conf, By: v.Login, Why: p.Why}
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			out = append(out, t)
		}
		return ws, nil
	})
	return out, token, err
}
