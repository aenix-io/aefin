package fin

import (
	"fmt"
	"sort"
)

// ApplyLots books a movement of a holdings wallet into its lots, first in,
// first out, and returns the new lots; the input is not changed.
//
// t is a transaction of the wallet: Amount is the token quantity (positive
// for an acquisition, negative for a disposal) and Currency the token.
// An acquisition becomes a lot whose cost is the transaction's USD value,
// or quantity × priceUSD when the transaction carries none. A disposal
// consumes the oldest lots of the same wallet and token; its proceeds are
// quantity × priceUSD (or the transaction's USD value when priceUSD is 0),
// shared among the consumed lots by quantity, and each part's realised
// gain is its proceeds minus the cost of the quantity taken. A transaction
// already booked, or a disposal larger than the holdings, is an error and
// changes nothing.
func ApplyLots(lots []Lot, t Txn, priceUSD Dec) ([]Lot, error) {
	if t.Amount == 0 {
		return lots, fmt.Errorf("transaction %s moves no tokens: nothing to book", t.ID)
	}
	for _, l := range lots {
		if l.SourceTxn == t.ID && t.ID != "" {
			return lots, fmt.Errorf("transaction %s is already booked as lot %s", t.ID, l.ID)
		}
		for _, d := range l.Disposals {
			if d.TxnID == t.ID && t.ID != "" {
				return lots, fmt.Errorf("transaction %s is already booked as a disposal of lot %s", t.ID, l.ID)
			}
		}
	}
	out := make([]Lot, len(lots))
	for i, l := range lots {
		l.Disposals = append([]Disposal(nil), l.Disposals...)
		out[i] = l
	}

	if t.Amount > 0 {
		cost := t.USDAmount.Abs()
		if cost == 0 {
			cost = t.Amount.Mul(priceUSD)
		}
		out = append(out, Lot{
			ID:        "lot-" + t.ID,
			AccountID: t.AccountID,
			Token:     t.Currency,
			Acquired:  t.Date,
			Qty:       t.Amount,
			CostUSD:   cost,
			Remaining: t.Amount,
			SourceTxn: t.ID,
		})
		return out, nil
	}

	qty := -t.Amount
	proceeds := qty.Mul(priceUSD)
	if priceUSD == 0 {
		proceeds = t.USDAmount.Abs()
	}
	var idx []int
	var held Dec
	for i, l := range out {
		if l.AccountID == t.AccountID && l.Token == t.Currency && l.Remaining > 0 && l.Acquired <= t.Date {
			idx = append(idx, i)
			held += l.Remaining
		}
	}
	if held < qty {
		return lots, fmt.Errorf("wallet %s holds %s %s on %s but transaction %s disposes of %s: import the missing acquisitions first",
			t.AccountID, held, t.Currency, t.Date, t.ID, qty)
	}
	sort.SliceStable(idx, func(a, b int) bool {
		la, lb := out[idx[a]], out[idx[b]]
		if la.Acquired != lb.Acquired {
			return la.Acquired < lb.Acquired
		}
		return la.ID < lb.ID
	})
	left := qty
	var usedProceeds Dec
	for n, i := range idx {
		if left == 0 {
			break
		}
		l := &out[i]
		take := l.Remaining
		if take > left {
			take = left
		}
		var cost Dec
		if take == l.Remaining {
			cost = lotCostLeft(*l) // the rest of the cost, so a lot's disposals sum to its cost
		} else {
			cost = l.CostUSD.MulRat(int64(take), int64(l.Qty))
		}
		var part Dec
		if take == left || n == len(idx)-1 {
			part = proceeds - usedProceeds
		} else {
			part = proceeds.MulRat(int64(take), int64(qty))
		}
		usedProceeds += part
		l.Remaining -= take
		l.Disposals = append(l.Disposals, Disposal{
			Date: t.Date, Qty: take, CostUSD: cost, ProceedsUSD: part, GainUSD: part - cost, TxnID: t.ID,
		})
		left -= take
	}
	return out, nil
}

// lotCostLeft is the cost of what remains of a lot.
func lotCostLeft(l Lot) Dec {
	c := l.CostUSD
	for _, d := range l.Disposals {
		c -= d.CostUSD
	}
	return c
}

// lotAt is a lot's quantity and cost held at the end of date.
func lotAt(l Lot, date string) (qty, cost Dec) {
	if l.Acquired > date {
		return 0, 0
	}
	qty, cost = l.Qty, l.CostUSD
	for _, d := range l.Disposals {
		if d.Date <= date {
			qty -= d.Qty
			cost -= d.CostUSD
		}
	}
	return qty, cost
}

// Remeasure values a wallet's holdings of one token at fair value at a
// period end (ASU 2023-08): fair value is the quantity held at the end of
// date × priceUSD; the carrying value is the cost of what is held when the
// holdings were never remeasured, and otherwise the last earlier
// valuation's fair value, plus the cost of acquisitions since, minus what
// left since: units that were held at the last valuation leave at its
// price, newer units at their cost. The gain (or loss) is fair − carrying.
// prev may hold valuations of other wallets and tokens.
func Remeasure(lots []Lot, accountID, token, date string, priceUSD Dec, prev []Valuation) Valuation {
	var last *Valuation
	for i := range prev {
		v := &prev[i]
		if v.AccountID != accountID || v.Token != token || v.Date >= date {
			continue
		}
		if last == nil || v.Date > last.Date {
			last = v
		}
	}
	var qty, cost, carrying Dec
	if last != nil {
		carrying = last.FairUSD
	}
	for _, l := range lots {
		if l.AccountID != accountID || l.Token != token {
			continue
		}
		q, c := lotAt(l, date)
		qty += q
		cost += c
		if last == nil {
			continue
		}
		if l.Acquired > last.Date {
			carrying += c // acquired since: at the cost of what is still held
			continue
		}
		for _, d := range l.Disposals {
			if d.Date > last.Date && d.Date <= date {
				carrying -= d.Qty.Mul(last.PriceUSD)
			}
		}
	}
	if last == nil {
		carrying = cost
	}
	fair := qty.Mul(priceUSD)
	return Valuation{
		ID:          accountID + "-" + token + "-" + date,
		AccountID:   accountID,
		Token:       token,
		Date:        date,
		Qty:         qty,
		PriceUSD:    priceUSD,
		FairUSD:     fair,
		CarryingUSD: carrying,
		GainUSD:     fair - carrying,
	}
}
