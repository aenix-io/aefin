package fin

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// RateLookback is how many days before the asked date a rate may come
// from: banks publish no fixing on weekends and holidays.
const RateLookback = 10

// Stablecoins count as USD 1:1 unless the book holds a rate for them.
var stablecoins = map[string]bool{"USDC": true, "USDT": true}

// RateBook answers rate questions over a set of stored rates. Rates are
// "Quote per 1 Base" (ČNB rates quoted per 100 units are stored per 1 by
// the importer). Build it once with NewRateBook and reuse it: lookups are
// a map access and a binary search.
type RateBook struct {
	// source → "BASE/QUOTE" → rates sorted by date
	pairs map[string]map[string][]Rate
}

// NewRateBook indexes the rates.
func NewRateBook(rates []Rate) *RateBook {
	b := &RateBook{pairs: map[string]map[string][]Rate{}}
	for _, r := range rates {
		if r.Rate <= 0 {
			continue
		}
		src := strings.ToLower(r.Source)
		m := b.pairs[src]
		if m == nil {
			m = map[string][]Rate{}
			b.pairs[src] = m
		}
		k := strings.ToUpper(r.Base) + "/" + strings.ToUpper(r.Quote)
		m[k] = append(m[k], r)
	}
	for _, m := range b.pairs {
		for k, rs := range m {
			sort.SliceStable(rs, func(i, j int) bool { return rs[i].Date < rs[j].Date })
			m[k] = rs
		}
	}
	return b
}

// fxPivot is the currency a source quotes everything against.
func fxPivot(source string) []string {
	switch source {
	case RateCNB:
		return []string{"CZK"}
	case RateECB:
		return []string{"EUR"}
	}
	return []string{"USD", "EUR", "CZK"}
}

// Rate is Quote units per 1 Base from source on date, or from the latest
// day before it within RateLookback days. It uses the direct pair, the
// inverse pair, or a cross rate through the source's own currency (CZK for
// ČNB, EUR for the ECB). It returns the rate, the date of the rate used
// (the older one for a cross rate) and whether one was found.
func (b *RateBook) Rate(base, quote, date, source string) (Dec, string, bool) {
	base, quote, source = strings.ToUpper(base), strings.ToUpper(quote), strings.ToLower(source)
	if base == quote {
		return One, date, true
	}
	if r, d, ok := b.rateNoStable(base, quote, date, source); ok {
		return r, d, true
	}
	// USDC and USDT stand for USD when no rate of their own exists.
	sb, sq := base, quote
	if stablecoins[sb] {
		sb = "USD"
	}
	if stablecoins[sq] {
		sq = "USD"
	}
	if sb != base || sq != quote {
		if sb == sq {
			return One, date, true
		}
		return b.rateNoStable(sb, sq, date, source)
	}
	return 0, "", false
}

func (b *RateBook) rateNoStable(base, quote, date, source string) (Dec, string, bool) {
	if n, dn, d, ok := b.direct(base, quote, date, source); ok {
		return n.Div(dn), d, true
	}
	for _, p := range fxPivot(source) {
		if p == base || p == quote {
			continue
		}
		n1, d1, date1, ok1 := b.direct(base, p, date, source)
		n2, d2, date2, ok2 := b.direct(quote, p, date, source)
		if ok1 && ok2 && n2 != 0 {
			d := date1
			if date2 < d {
				d = date2
			}
			// (n1/d1) / (n2/d2) in one rounding step.
			num := new(big.Int).Mul(big.NewInt(int64(n1)), big.NewInt(int64(d2)))
			num.Mul(num, big.NewInt(int64(One)))
			den := new(big.Int).Mul(big.NewInt(int64(d1)), big.NewInt(int64(n2)))
			return Dec(divRound(num, den)), d, true
		}
	}
	return 0, "", false
}

// direct finds base/quote or the inverse quote/base, as the fraction
// num/den so that cross rates round once.
func (b *RateBook) direct(base, quote, date, source string) (num, den Dec, day string, ok bool) {
	if b == nil {
		return 0, 0, "", false
	}
	m := b.pairs[source]
	if m == nil {
		return 0, 0, "", false
	}
	if r, ok := fxLatest(m[base+"/"+quote], date); ok {
		return r.Rate, One, r.Date, true
	}
	if r, ok := fxLatest(m[quote+"/"+base], date); ok && r.Rate != 0 {
		return One, r.Rate, r.Date, true
	}
	return 0, 0, "", false
}

func fxLatest(rs []Rate, date string) (Rate, bool) {
	if len(rs) == 0 {
		return Rate{}, false
	}
	i := sort.Search(len(rs), func(i int) bool { return rs[i].Date > date })
	if i == 0 {
		return Rate{}, false
	}
	r := rs[i-1]
	if fxDaysBetween(r.Date, date) > RateLookback {
		return Rate{}, false
	}
	return r, true
}

// fxDay parses a "YYYY-MM-DD" date into days since the epoch.
func fxDay(date string) (int, bool) {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0, false
	}
	return int(t.Unix() / 86400), true
}

// fxDaysBetween is to − from in days; a large number when either is not
// a date.
func fxDaysBetween(from, to string) int {
	a, ok1 := fxDay(from)
	b, ok2 := fxDay(to)
	if !ok1 || !ok2 {
		return 1 << 30
	}
	return b - a
}

func fxSourceName(source string) string {
	switch source {
	case RateCNB:
		return "ČNB"
	case RateECB:
		return "ECB"
	case RateBank:
		return "bank"
	case RateManual:
		return "manual"
	}
	return source
}

// MissingRateError says which rate was not found.
type MissingRateError struct {
	Source, Base, Quote, Date string
}

func (e *MissingRateError) Error() string {
	return fmt.Sprintf("No %s rate for %s→%s on %s or the %d days before it. Load the %s rates for that period or enter the rate by hand.",
		fxSourceName(e.Source), e.Base, e.Quote, e.Date, RateLookback, fxSourceName(e.Source))
}

// Convert fills t.EntityAmount, t.USDAmount and t.FX.
//
// Into the entity's currency: the same currency is rate 1 (source
// "same"); an entity on ČNB takes the ČNB rate of the transaction date; an
// entity on bank rates takes bankRate when it is given, else the rate
// implied by the instructed amount (OrigAmount in the entity's currency),
// else the ECB rate; any other entity takes the ECB rate. A manual rate
// already on the transaction (FX.Source manual) is kept.
//
// Into USD: USD (and USDC/USDT without a rate of their own) is rate 1; an
// entity in USD reuses the entity rate; otherwise the entity's own source
// when it quotes USD (ČNB does), else the ECB.
//
// Amounts are rounded to cents. The FX date is the date of the rate used.
func Convert(t *Txn, entity Entity, book *RateBook, bankRate Dec) error {
	cur, ecur := strings.ToUpper(t.Currency), strings.ToUpper(entity.Currency)
	if cur == "" || ecur == "" {
		return errors.New("the transaction or its entity has no currency; set the account's and the entity's currency first")
	}
	src := strings.ToLower(entity.RateSource)
	var fx FX
	switch {
	case cur == ecur:
		fx.EntityRate, fx.Source, fx.Date = One, RateSame, t.Date
	case t.FX.Source == RateManual && t.FX.EntityRate > 0:
		fx.EntityRate, fx.Source, fx.Date = t.FX.EntityRate, RateManual, t.FX.Date
	case src == RateCNB:
		r, d, ok := book.Rate(cur, ecur, t.Date, RateCNB)
		if !ok {
			return &MissingRateError{RateCNB, cur, ecur, t.Date}
		}
		fx.EntityRate, fx.Source, fx.Date = r, RateCNB, d
	case src == RateBank && bankRate > 0:
		fx.EntityRate, fx.Source, fx.Date = bankRate, RateBank, t.Date
	case src == RateBank && strings.EqualFold(t.OrigCurrency, ecur) && t.OrigAmount != 0 && t.Amount != 0:
		fx.EntityRate, fx.Source, fx.Date = t.OrigAmount.Abs().Div(t.Amount.Abs()), RateBank, t.Date
	default:
		r, d, ok := book.Rate(cur, ecur, t.Date, RateECB)
		if !ok {
			return &MissingRateError{RateECB, cur, ecur, t.Date}
		}
		fx.EntityRate, fx.Source, fx.Date = r, RateECB, d
	}

	switch {
	case cur == "USD":
		fx.USDRate = One
	case ecur == "USD":
		fx.USDRate = fx.EntityRate
	default:
		found := false
		if src == RateCNB {
			if r, _, ok := book.Rate(cur, "USD", t.Date, RateCNB); ok {
				fx.USDRate, found = r, true
			}
		}
		if !found {
			if r, _, ok := book.Rate(cur, "USD", t.Date, RateECB); ok {
				fx.USDRate, found = r, true
			}
		}
		if !found && stablecoins[cur] {
			fx.USDRate, found = One, true
		}
		if !found {
			s := RateECB
			if src == RateCNB {
				s = RateCNB
			}
			return &MissingRateError{s, cur, "USD", t.Date}
		}
	}
	if fx.Source == RateSame && cur != "USD" && ecur != "USD" {
		// Only the USD conversion used a rate: name its source.
		fx.Source = RateECB
		if src == RateCNB {
			fx.Source = RateCNB
		}
	}
	t.FX = fx
	t.EntityAmount = t.Amount.Mul(fx.EntityRate).Round(2)
	t.USDAmount = t.Amount.Mul(fx.USDRate).Round(2)
	return nil
}

// Reconvert recomputes the converted amounts of every transaction after a
// rate changed. A bank rate already recorded is reused, a manual rate is
// kept. It returns the ids of the transactions whose amounts changed and
// every conversion that failed, joined.
func Reconvert(txns []Txn, entities []Entity, book *RateBook) ([]string, error) {
	ents := make(map[string]Entity, len(entities))
	for _, e := range entities {
		ents[e.ID] = e
	}
	var changed []string
	var errs []error
	for i := range txns {
		t := &txns[i]
		e, ok := ents[t.EntityID]
		if !ok {
			errs = append(errs, fmt.Errorf("transaction %s: entity %q does not exist", t.ID, t.EntityID))
			continue
		}
		var bankRate Dec
		if t.FX.Source == RateBank {
			bankRate = t.FX.EntityRate
		}
		before := *t
		if err := Convert(t, e, book, bankRate); err != nil {
			errs = append(errs, fmt.Errorf("transaction %s: %w", t.ID, err))
			continue
		}
		if before.EntityAmount != t.EntityAmount || before.USDAmount != t.USDAmount || before.FX != t.FX {
			changed = append(changed, t.ID)
		}
	}
	return changed, errors.Join(errs...)
}
