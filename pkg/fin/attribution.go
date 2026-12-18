package fin

import "sort"

// Payment channels of a people cost.
const (
	ChannelBank   = "bank"   // paid from a bank, card or payment-service account
	ChannelChain  = "chain"  // reached the person through a chain
	ChannelCrypto = "crypto" // paid from the company's own wallet
)

// Kinds of a people cost row.
const (
	CostPerson       = "person"       // a person's cost
	CostTeam         = "team"         // a cost put on a team without a person
	CostIntermediary = "intermediary" // what the intermediary of a chain kept
)

// PersonCost is the cost of one person (or team, or a chain's
// intermediary) in one month, entity, category and channel, in USD, as a
// positive number (a refund makes it smaller). Txns are the source
// transactions.
type PersonCost struct {
	Month    string   `json:"month"`
	EntityID string   `json:"entity"`
	PersonID string   `json:"person"`
	TeamID   string   `json:"team"`
	Kind     string   `json:"kind"`
	Channel  string   `json:"channel"`
	Category string   `json:"category"`
	ChainID  string   `json:"chain,omitempty"`
	USD      Dec      `json:"usd"`
	Txns     []string `json:"txns"`
}

// PeopleCosts attributes the group's costs to people and teams per month
// (from..to, "YYYY-MM", inclusive; an empty bound is open), in USD.
//
// A cost split (category kind expense or cogs) with a person dimension is
// that person's cost; with only a team dimension it is the team's. A
// transaction in a chain is attributed through the chain instead, and not
// to its splits' people: every cost split of the source payment is shared
// among the chain's links in proportion to their USD amounts, and what the
// intermediary kept (the source cost above the links' total) is its own
// row with no person and kind intermediary. When the links add up to more
// than the source cost (the intermediary topped it up, or rates moved),
// the source cost is shared among the links alone. The month of a row is
// the month of the company's payment.
func PeopleCosts(d *Dataset, from, to string) []PersonCost {
	cats := make(map[string]Category, len(d.Categories))
	for _, c := range d.Categories {
		cats[c.ID] = c
	}
	kinds := map[string]string{}
	kindOf := func(id string) string {
		if k, ok := kinds[id]; ok {
			return k
		}
		k := attrKind(cats, id)
		kinds[id] = k
		return k
	}
	accounts := make(map[string]Account, len(d.Accounts))
	for _, a := range d.Accounts {
		accounts[a.ID] = a
	}
	teamOf := map[string]string{}
	for _, dk := range d.Dims {
		if dk.ID != DimPerson {
			continue
		}
		for _, v := range dk.Values {
			teamOf[v.ID] = v.TeamID
		}
	}
	chainOf := map[string]*Chain{}
	for i := range d.Chains {
		for _, id := range d.Chains[i].SourceTxns {
			chainOf[id] = &d.Chains[i]
		}
	}

	chainByID := map[string]*Chain{}
	for i := range d.Chains {
		chainByID[d.Chains[i].ID] = &d.Chains[i]
	}
	chainFor := func(t Txn) *Chain {
		if ch := chainOf[t.ID]; ch != nil {
			return ch
		}
		return chainByID[t.ChainID]
	}
	// The whole source cost of each chain, over all months.
	chainSrc := map[string]Dec{}
	for _, t := range d.Txns {
		ch := chainFor(t)
		if ch == nil {
			continue
		}
		for i, s := range t.Splits {
			if k := kindOf(s.Category); k == KindExpense || k == KindCOGS {
				chainSrc[ch.ID] += -SplitUSD(t, i)
			}
		}
	}

	type key struct {
		month, entity, person, team, kind, channel, category, chain string
	}
	sums := map[key]*PersonCost{}
	add := func(k key, usd Dec, txn string) {
		if usd == 0 {
			return
		}
		pc, ok := sums[k]
		if !ok {
			pc = &PersonCost{Month: k.month, EntityID: k.entity, PersonID: k.person, TeamID: k.team,
				Kind: k.kind, Channel: k.channel, Category: k.category, ChainID: k.chain}
			sums[k] = pc
		}
		pc.USD += usd
		if n := len(pc.Txns); n == 0 || pc.Txns[n-1] != txn {
			pc.Txns = append(pc.Txns, txn)
		}
	}

	for _, t := range d.Txns {
		m := Month(t.Date)
		if from != "" && m < from || to != "" && m > to {
			continue
		}
		ch := chainFor(t)
		channel := ChannelBank
		if accounts[t.AccountID].Kind == AccountWallet {
			channel = ChannelCrypto
		}
		for i, s := range t.Splits {
			k := kindOf(s.Category)
			if k != KindExpense && k != KindCOGS {
				continue
			}
			cost := -SplitUSD(t, i)
			if ch != nil && len(ch.Links) > 0 {
				attrChain(ch, chainSrc[ch.ID], cost, func(l *ChainLink, part Dec) {
					if l == nil {
						add(key{m, t.EntityID, "", "", CostIntermediary, ChannelChain, s.Category, ch.ID}, part, t.ID)
						return
					}
					team := l.TeamID
					if team == "" {
						team = teamOf[l.PersonID]
					}
					cat := l.Category
					if cat == "" {
						cat = s.Category
					}
					add(key{m, t.EntityID, l.PersonID, team, CostPerson, ChannelChain, cat, ch.ID}, part, t.ID)
				})
				continue
			}
			person := s.Dims[DimPerson]
			team := s.Dims[DimTeam]
			if person != "" {
				if team == "" {
					team = teamOf[person]
				}
				add(key{m, t.EntityID, person, team, CostPerson, channel, s.Category, ""}, cost, t.ID)
			} else if team != "" {
				add(key{m, t.EntityID, "", team, CostTeam, channel, s.Category, ""}, cost, t.ID)
			}
		}
	}

	out := make([]PersonCost, 0, len(sums))
	for _, pc := range sums {
		out = append(out, *pc)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, c := range [][2]string{{a.Month, b.Month}, {a.EntityID, b.EntityID}, {a.Kind, b.Kind}, {a.TeamID, b.TeamID},
			{a.PersonID, b.PersonID}, {a.Channel, b.Channel}, {a.Category, b.Category}, {a.ChainID, b.ChainID}} {
			if c[0] != c[1] {
				return c[0] < c[1]
			}
		}
		return false
	})
	return out
}

// attrChain shares cost among the chain's links in proportion to their
// USD amounts and calls put for each part; the intermediary's part comes
// with a nil link. sourceTotal is the cost of all the chain's source
// payments: what of it the links did not receive is the intermediary's.
// The parts sum to cost exactly: the last part takes the
// rounding remainder.
func attrChain(ch *Chain, sourceTotal, cost Dec, put func(l *ChainLink, part Dec)) {
	var links Dec
	for _, l := range ch.Links {
		links += l.USDAmount.Abs()
	}
	den := links
	if sourceTotal > den {
		den = sourceTotal
	}
	if den == 0 {
		put(nil, cost)
		return
	}
	var used Dec
	type part struct {
		l *ChainLink
		v Dec
	}
	var parts []part
	for i := range ch.Links {
		v := cost.MulRat(int64(ch.Links[i].USDAmount.Abs()), int64(den))
		parts = append(parts, part{&ch.Links[i], v})
		used += v
	}
	if den > links {
		parts = append(parts, part{nil, cost - used})
	} else {
		parts[len(parts)-1].v += cost - used
	}
	for _, p := range parts {
		put(p.l, p.v)
	}
}

// attrKind is the kind of a category, walking up the parents.
func attrKind(cats map[string]Category, id string) string {
	for range 32 {
		c, ok := cats[id]
		if !ok {
			return ""
		}
		if c.Kind != "" {
			return c.Kind
		}
		id = c.Parent
	}
	return ""
}
