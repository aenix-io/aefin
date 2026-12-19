package fin

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Pairing tolerances.
const (
	PairMaxDays = 5 // the legs of one movement arrive within this many days
	// PairRateTolerance is how far the rate implied by an exchange may be
	// from the reference rate (the USD values both legs got on import).
	PairRateTolerance = 0.03
	pairTopPerOut     = 6 // candidate legs kept per outgoing txn
)

// PairProposal proposes binding two transactions as one movement inside
// the group. Meaning is a guess for intercompany pairs (may be empty).
type PairProposal struct {
	Out     string  `yaml:"out" json:"out"`
	In      string  `yaml:"in" json:"in"`
	Kind    string  `yaml:"kind" json:"kind"`
	Meaning string  `yaml:"meaning" json:"meaning"`
	Score   float64 `yaml:"score" json:"score"`
	Reason  string  `yaml:"reason" json:"reason"`
}

// ProposePairs finds the two legs of transfers, exchanges, crypto
// purchases and intercompany payments: an outgoing transaction on one own
// account and an incoming one on another, at most PairMaxDays apart, with
// equal amounts in one currency, or in different currencies with the rate
// implied by the legs within 3% of the reference rate (their USD values),
// or with the counterparty account of one leg naming the other account.
// That last signal scores highest. Transactions already paired (PairID or
// in existing) are skipped; every transaction is proposed at most once,
// best score first. Proposals come sorted by score.
func ProposePairs(txns []Txn, accounts []Account, entities []Entity, existing []Pair) []PairProposal {
	accs := make(map[string]Account, len(accounts))
	byNumber := map[string]string{}
	for _, a := range accounts {
		accs[a.ID] = a
		for _, n := range []string{a.IBAN, a.Number, a.Address} {
			for _, k := range AccountNumberKeys(n) {
				byNumber[k] = a.ID
			}
		}
	}
	paired := map[string]bool{}
	for _, p := range existing {
		paired[p.Out], paired[p.In] = true, true
	}
	type leg struct {
		t    *Txn
		day  int
		acct Account
		cpTo string // our account the counterparty account names
	}
	var outs, ins []leg
	for i := range txns {
		t := &txns[i]
		if t.PairID != "" || paired[t.ID] || t.Amount == 0 {
			continue
		}
		a, ok := accs[t.AccountID]
		if !ok {
			continue
		}
		day, ok := fxDay(t.Date)
		if !ok {
			continue
		}
		l := leg{t: t, day: day, acct: a}
		for _, k := range AccountNumberKeys(t.CounterpartyAccount) {
			if id, ok := byNumber[k]; ok {
				l.cpTo = id
				break
			}
		}
		if t.Amount < 0 {
			outs = append(outs, l)
		} else {
			ins = append(ins, l)
		}
	}
	sort.Slice(ins, func(i, j int) bool { return ins[i].day < ins[j].day })

	type edge struct {
		out, in *Txn
		score   float64
		kind    string
		reason  string
		gap     int
	}
	var edges []edge
	for _, o := range outs {
		lo := sort.Search(len(ins), func(i int) bool { return ins[i].day >= o.day-PairMaxDays })
		var cand []edge
		for j := lo; j < len(ins) && ins[j].day <= o.day+PairMaxDays; j++ {
			in := ins[j]
			if in.acct.ID == o.acct.ID {
				continue
			}
			named := o.cpTo == in.acct.ID || in.cpTo == o.acct.ID
			sameCur := strings.EqualFold(o.t.Currency, in.t.Currency)
			var score float64
			var why []string
			switch {
			case sameCur && o.t.Amount.Neg() == in.t.Amount:
				score = 0.6
				why = append(why, fmt.Sprintf("equal amounts %s %s", in.t.Amount, in.t.Currency))
			case sameCur:
				// Same currency, different amounts: a fee taken on the
				// way. Only when one leg names the other account.
				if !named || in.t.Amount > o.t.Amount.Neg() || pairDev(o.t.Amount.Neg(), in.t.Amount) > PairRateTolerance {
					continue
				}
				score = 0.35
				why = append(why, fmt.Sprintf("%s %s left, %s %s arrived", o.t.Amount.Neg(), o.t.Currency, in.t.Amount, in.t.Currency))
			default:
				dev := -1.0
				if o.t.USDAmount != 0 && in.t.USDAmount != 0 {
					dev = pairDev(o.t.USDAmount.Neg(), in.t.USDAmount)
				}
				switch {
				case dev >= 0 && dev <= PairRateTolerance:
					score = 0.4 + 0.2*(1-dev/PairRateTolerance)
					why = append(why, fmt.Sprintf("%s %s for %s %s, %.1f%% from the reference rate",
						o.t.Amount.Neg(), o.t.Currency, in.t.Amount, in.t.Currency, dev*100))
				case named:
					score = 0.3
					why = append(why, fmt.Sprintf("%s %s for %s %s", o.t.Amount.Neg(), o.t.Currency, in.t.Amount, in.t.Currency))
				default:
					continue
				}
			}
			if named {
				score += 0.3
				why = append([]string{"the payment names the other account"}, why...)
			}
			gap := in.day - o.day
			if gap < 0 {
				gap = -gap
				score -= 0.05 // money arriving before it left is unusual
			}
			score += 0.1 * (1 - float64(gap)/PairMaxDays)
			switch gap {
			case 0:
				why = append(why, "same day")
			case 1:
				why = append(why, "1 day apart")
			default:
				why = append(why, fmt.Sprintf("%d days apart", gap))
			}
			score = math.Max(0, math.Min(1, score))
			cand = append(cand, edge{o.t, in.t, score, pairKind(o.acct, in.acct), strings.Join(why, ", "), gap})
		}
		sort.Slice(cand, func(i, j int) bool { return cand[i].score > cand[j].score })
		if len(cand) > pairTopPerOut {
			cand = cand[:pairTopPerOut]
		}
		edges = append(edges, cand...)
	}
	sort.SliceStable(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.gap != b.gap {
			return a.gap < b.gap
		}
		if a.out.ID != b.out.ID {
			return a.out.ID < b.out.ID
		}
		return a.in.ID < b.in.ID
	})
	used := map[string]bool{}
	var out []PairProposal
	for _, e := range edges {
		if used[e.out.ID] || used[e.in.ID] {
			continue
		}
		used[e.out.ID], used[e.in.ID] = true, true
		p := PairProposal{Out: e.out.ID, In: e.in.ID, Kind: e.kind, Score: math.Round(e.score*100) / 100, Reason: pairCapitalise(e.reason)}
		if e.kind == PairIntercompany {
			p.Meaning = guessICMeaning(*e.out, *e.in)
		}
		out = append(out, p)
	}
	return out
}

// pairDev is |in−out|/out for two positive amounts.
func pairDev(out, in Dec) float64 {
	if out == 0 {
		return math.Inf(1)
	}
	return math.Abs(in.Float()-out.Float()) / math.Abs(out.Float())
}

func pairKind(out, in Account) string {
	switch {
	case out.EntityID != in.EntityID:
		return PairIntercompany
	case out.Kind == AccountWallet || in.Kind == AccountWallet:
		return PairCrypto
	case !strings.EqualFold(out.Currency, in.Currency):
		return PairExchange
	}
	return PairTransfer
}

// guessICMeaning reads the payment texts for a hint: a loan, its
// repayment, a capital contribution or, by default, a service.
func guessICMeaning(out, in Txn) string {
	text := quickFold(out.Description + " " + out.Reference + " " + in.Description + " " + in.Reference)
	switch {
	case pairContainsAny(text, "repay", "splatk", "splacen", "return of loan"):
		return ICRepay
	case pairContainsAny(text, "loan", "zapujck", "pujck", "uver"):
		return ICLoan
	case pairContainsAny(text, "capital", "equity", "vklad", "kapital"):
		return ICCapital
	case pairContainsAny(text, "invoice", "faktur", "service", "sluzb", "development", "consulting"):
		return ICService
	}
	return ""
}

func pairContainsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

func pairCapitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// MakePair binds out and in. Rate is the executed rate, in per out. Fee
// and FXDiff are in USD and negative for a loss; they always sum to the
// USD value lost, out.USDAmount + in.USDAmount. For legs in one currency
// Fee is the amount missing (valued at the outgoing leg's USD rate) and
// FXDiff the rest, the drift of the USD rate between the two days. For an
// exchange the bank's spread is the price of the exchange, so all of it
// is Fee and FXDiff is zero.
func MakePair(out, in Txn, kind string) Pair {
	p := Pair{Kind: kind, Out: out.ID, In: in.ID}
	if out.Amount != 0 {
		p.Rate = in.Amount.Div(out.Amount.Abs())
	}
	total := out.USDAmount + in.USDAmount
	if strings.EqualFold(out.Currency, in.Currency) {
		usdRate := out.FX.USDRate
		if usdRate == 0 && out.Amount != 0 {
			usdRate = out.USDAmount.Div(out.Amount)
		}
		p.Fee = (out.Amount + in.Amount).Mul(usdRate).Round(2)
		p.FXDiff = total - p.Fee
	} else {
		p.Fee = total
	}
	return p
}

// PairCategory is the category both legs of a pair of this kind get:
// internal transfer, FX exchange, crypto purchase or intercompany. For an
// intercompany pair whose meaning is known use IntercompanyCategory.
func PairCategory(kind string) string {
	switch kind {
	case PairExchange:
		return CatFXExchange
	case PairCrypto:
		return CatCryptoPurchase
	case PairIntercompany:
		return CatIntercompany
	}
	return CatInternalTransfer
}

// IntercompanyCategory is the category of one leg of an intercompany
// pair by its meaning. A service stays intercompany-service unless the
// caller passes the entity's own income (for the receiving leg) or
// expense (for the paying leg) category to put it into that entity's P&L;
// a loan and its repayment are intercompany-loan, capital is
// intercompany-capital. Unknown meanings stay intercompany-service.
func IntercompanyCategory(meaning string, incoming bool, serviceIncome, serviceExpense string) string {
	switch meaning {
	case ICService:
		if incoming && serviceIncome != "" {
			return serviceIncome
		}
		if !incoming && serviceExpense != "" {
			return serviceExpense
		}
	case ICLoan, ICRepay:
		return CatIntercompanyLoan
	case ICCapital:
		return CatIntercompanyCapital
	}
	return CatIntercompany
}

// PairSplits is the single split of a paired leg: the whole amount, the
// category, cash class internal. Dimensions of an existing single split
// are kept.
func PairSplits(t Txn, category string) []Split {
	s := Split{Amount: t.Amount, Category: category, CashClass: CashInternal}
	if len(t.Splits) == 1 {
		s.Dims = ruleCopyDims(t.Splits[0].Dims)
	}
	return []Split{s}
}
