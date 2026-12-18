package service

import (
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

// ---------- pairs ----------

// PairsView is the transfers and intercompany screen.
type PairsView struct {
	Pairs                []fin.Pair         `json:"pairs"`
	Proposals            []fin.PairProposal `json:"proposals"`
	UnpairedIntercompany []fin.Txn          `json:"unpaired_intercompany"`
	Txns                 map[string]fin.Txn `json:"txns"`
}

// Pairs lists pairs and proposals.
func (s *Service) Pairs(v Visitor, entity, month string) PairsView {
	d := s.store.Data()
	x := newIndex(&d)
	out := PairsView{Txns: map[string]fin.Txn{}}
	keep := func(t fin.Txn) bool {
		return (entity == "" || t.EntityID == entity) && (month == "" || fin.Month(t.Date) == month)
	}
	add := func(id string) bool {
		t, ok := x.Txn(id)
		if ok {
			out.Txns[id] = t
		}
		return ok && keep(t)
	}
	for _, p := range d.Pairs {
		a, b := add(p.Out), add(p.In)
		if a || b {
			out.Pairs = append(out.Pairs, p)
		}
	}
	for _, p := range fin.ProposePairs(d.Txns, d.Accounts, d.Entities, d.Pairs) {
		a, b := add(p.Out), add(p.In)
		if a || b {
			out.Proposals = append(out.Proposals, p)
		}
	}
	for _, t := range d.Txns {
		if t.PairID != "" || !keep(t) {
			continue
		}
		for _, sp := range t.Splits {
			if strings.HasPrefix(sp.Category, "intercompany") {
				out.UnpairedIntercompany = append(out.UnpairedIntercompany, t)
				break
			}
		}
	}
	out.UnpairedIntercompany = s.maskTxns(v, &d, out.UnpairedIntercompany)
	return out
}

// PairRequest binds two legs.
type PairRequest struct {
	Out     string `json:"out"`
	In      string `json:"in"`
	Kind    string `json:"kind"`
	Meaning string `json:"meaning"`
}

// MakePair binds two legs into a pair and sets their splits to the
// internal categories.
func (s *Service) MakePair(v Visitor, r PairRequest) (fin.Pair, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Pair{}, "", err
	}
	var out fin.Pair
	token, err := s.commit(v, "pair two lines", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		o, ok := x.Txn(r.Out)
		if !ok {
			return nil, notFound("transaction", r.Out)
		}
		in, ok := x.Txn(r.In)
		if !ok {
			return nil, notFound("transaction", r.In)
		}
		if o.Amount >= 0 || in.Amount <= 0 {
			return nil, invalid("A pair is a line that left one account and a line that arrived on another.")
		}
		if o.PairID != "" || in.PairID != "" {
			return nil, fail(409, "paired", "One of the lines is already paired. Unpair it first.")
		}
		if o.AccountID == in.AccountID {
			return nil, invalid("Both lines are on the same account.")
		}
		if locked(d, o) {
			return nil, errLocked(o)
		}
		if locked(d, in) {
			return nil, errLocked(in)
		}
		kind := r.Kind
		if kind == "" {
			kind = pairKind(x, o, in)
		}
		p := fin.MakePair(o, in, kind)
		p.ID, p.Meaning, p.By, p.At = NewID("p_"), r.Meaning, v.Login, s.stamp()
		if p.Kind == fin.PairIntercompany && p.Meaning == "" {
			p.Meaning = fin.ICService
		}
		oc, ic := pairCategories(p)
		o.PairID, in.PairID = p.ID, p.ID
		o.Splits = []fin.Split{{Amount: o.Amount, Category: oc, CashClass: pairCash(p)}}
		in.Splits = []fin.Split{{Amount: in.Amount, Category: ic, CashClass: pairCash(p)}}
		for _, t := range []*fin.Txn{&o, &in} {
			if t.Status != fin.TxnConfirmed {
				t.Status = fin.TxnSuggested
				t.Suggestion = &fin.Suggestion{Source: fin.SourcePair, Confidence: 1, By: v.Login, Why: "Paired with the other leg"}
			}
		}
		out = p
		return []store.Write{{Path: store.PairPath(p.ID), Value: p}, {Path: store.TxnPath(o), Value: o}, {Path: store.TxnPath(in), Value: in}}, nil
	})
	return out, token, err
}

func pairKind(x *index, o, in fin.Txn) string {
	ao, _ := x.Account(o.AccountID)
	ai, _ := x.Account(in.AccountID)
	switch {
	case o.EntityID != in.EntityID:
		return fin.PairIntercompany
	case ao.Kind == fin.AccountWallet || ai.Kind == fin.AccountWallet:
		return fin.PairCrypto
	case o.Currency != in.Currency:
		return fin.PairExchange
	}
	return fin.PairTransfer
}

// pairCategories are the categories of the two legs of a pair: internal
// for transfers; for intercompany the meaning decides.
func pairCategories(p fin.Pair) (out, in string) {
	switch p.Kind {
	case fin.PairExchange:
		return "fx-exchange", "fx-exchange"
	case fin.PairCrypto:
		return "crypto-purchase", "crypto-purchase"
	case fin.PairIntercompany:
		switch p.Meaning {
		case fin.ICLoan, fin.ICRepay:
			return "intercompany-loan", "intercompany-loan"
		case fin.ICCapital:
			return "intercompany-capital", "intercompany-capital"
		}
		return "intercompany-service", "intercompany-service"
	}
	return "internal-transfer", "internal-transfer"
}

func pairCash(p fin.Pair) string {
	switch {
	case p.Kind == fin.PairIntercompany && p.Meaning == fin.ICService:
		return fin.CashOperating
	case p.Kind == fin.PairIntercompany:
		return fin.CashFinancing
	case p.Kind == fin.PairCrypto:
		return fin.CashInvesting
	}
	return fin.CashInternal
}

// Unpair removes a pair; its legs go back to review.
func (s *Service) Unpair(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "unpair", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		p, ok := x.Pair(id)
		if !ok {
			return nil, notFound("pair", id)
		}
		ws := []store.Write{{Path: store.PairPath(id)}}
		for _, tid := range []string{p.Out, p.In} {
			t, ok := x.Txn(tid)
			if !ok {
				continue
			}
			if locked(d, t) {
				return nil, errLocked(t)
			}
			t.PairID = ""
			t.Splits = []fin.Split{{Amount: t.Amount}}
			t.Status, t.Suggestion = fin.TxnNew, nil
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
		}
		return ws, nil
	})
}

// ---------- chains ----------

// ChainView is a chain with its source lines and the summary.
type ChainView struct {
	Chain   fin.Chain          `json:"chain"`
	Txns    []fin.Txn          `json:"txns"`
	Summary ChainSummary       `json:"summary"`
}

// ChainSummary is how much reached the people and how much the
// intermediary kept, in USD.
type ChainSummary struct {
	SourceUSD    fin.Dec `json:"source_usd"`
	DeliveredUSD fin.Dec `json:"delivered_usd"`
	KeptUSD      fin.Dec `json:"kept_usd"`
}

// Chains lists chains with summaries; per-person amounts stay with admins.
func (s *Service) Chains(v Visitor) []ChainView {
	d := s.store.Data()
	out := []ChainView{}
	for _, c := range d.Chains {
		out = append(out, s.chainView(v, &d, c))
	}
	return out
}

// Chain answers one chain.
func (s *Service) Chain(v Visitor, id string) (ChainView, error) {
	d := s.store.Data()
	c, ok := newIndex(&d).Chain(id)
	if !ok {
		return ChainView{}, notFound("chain", id)
	}
	return s.chainView(v, &d, c), nil
}

func (s *Service) chainView(v Visitor, d *fin.Dataset, c fin.Chain) ChainView {
	x := newIndex(d)
	txns := map[string]fin.Txn{}
	cv := ChainView{Chain: c}
	for _, id := range c.SourceTxns {
		if t, ok := x.Txn(id); ok {
			txns[id] = t
			cv.Txns = append(cv.Txns, t)
		}
	}
	src, del, kept := fin.ChainSummary(c, txns)
	cv.Summary = ChainSummary{src, del, kept}
	if !v.Admin {
		for i := range cv.Chain.Links {
			cv.Chain.Links[i].Amount, cv.Chain.Links[i].USDAmount = 0, 0
		}
		cv.Chain.Links = append([]fin.ChainLink{}, cv.Chain.Links...)
	}
	return cv
}

// PutChain creates or replaces a chain and links its source lines.
func (s *Service) PutChain(v Visitor, c fin.Chain, create bool) (fin.Chain, string, error) {
	if err := v.canEdit(); err != nil {
		return c, "", err
	}
	if create {
		c.ID = NewID("ch_")
		c.By, c.At = v.Login, s.stamp()
	}
	token, err := s.commit(v, "save chain "+c.Name, func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		var old fin.Chain
		if !create {
			o, ok := x.Chain(c.ID)
			if !ok {
				return nil, notFound("chain", c.ID)
			}
			if c.Version != "" && c.Version != o.Version {
				return nil, conflict(o)
			}
			old = o
		}
		txns := map[string]fin.Txn{}
		for _, id := range c.SourceTxns {
			t, ok := x.Txn(id)
			if !ok {
				return nil, notFound("transaction", id)
			}
			if t.ChainID != "" && t.ChainID != c.ID {
				return nil, fail(409, "chained", "%s %s is already in another chain.", t.Date, t.Counterparty)
			}
			txns[id] = t
		}
		for i := range c.Links {
			if c.Links[i].Currency == "" {
				c.Links[i].Currency = "USD"
			}
			if c.Links[i].USDAmount.IsZero() && (c.Links[i].Currency == "USD" || c.Links[i].Currency == "USDC" || c.Links[i].Currency == "USDT") {
				c.Links[i].USDAmount = c.Links[i].Amount
			}
		}
		if err := fin.ValidateChain(c, txns); err != nil {
			return nil, invalid("%s", err.Error())
		}
		c.Version = ""
		ws := []store.Write{{Path: store.ChainPath(c.ID), Value: c}}
		in := map[string]bool{}
		for _, id := range c.SourceTxns {
			in[id] = true
			t := txns[id]
			if t.ChainID != c.ID {
				t.ChainID = c.ID
				ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			}
		}
		for _, id := range old.SourceTxns {
			if !in[id] {
				if t, ok := x.Txn(id); ok {
					t.ChainID = ""
					ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
				}
			}
		}
		return ws, nil
	})
	return c, token, err
}

// DeleteChain removes a chain and unlinks its lines.
func (s *Service) DeleteChain(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove chain", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		c, ok := x.Chain(id)
		if !ok {
			return nil, notFound("chain", id)
		}
		ws := []store.Write{{Path: store.ChainPath(id)}}
		for _, tid := range c.SourceTxns {
			if t, ok := x.Txn(tid); ok {
				t.ChainID = ""
				ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
			}
		}
		return ws, nil
	})
}
