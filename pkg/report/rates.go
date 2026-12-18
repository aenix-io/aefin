package report

import (
	"sort"

	"github.com/aenix-io/aefin/pkg/fin"
)

// rateBook holds the dataset's rates by pair, sorted by date, plus the
// crypto prices of the valuations (token → USD).
type rateBook map[[2]string][]fin.Rate

func newRateBook(d *fin.Dataset) rateBook {
	rb := rateBook{}
	for _, r := range d.Rates {
		if r.Rate == 0 {
			continue
		}
		k := [2]string{r.Base, r.Quote}
		rb[k] = append(rb[k], r)
	}
	for _, v := range d.Valuations {
		if v.PriceUSD == 0 {
			continue
		}
		k := [2]string{v.Token, "USD"}
		rb[k] = append(rb[k], fin.Rate{Date: v.Date, Base: v.Token, Quote: "USD", Rate: v.PriceUSD, Source: v.PriceSource})
	}
	for k := range rb {
		rs := rb[k]
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].Date < rs[j].Date })
	}
	return rb
}

// direct is the latest rate of base→quote on or before date, else the
// earliest after it.
func (rb rateBook) direct(base, quote, date string) (Dec, bool) {
	rs := rb[[2]string{base, quote}]
	if len(rs) == 0 {
		return 0, false
	}
	i := sort.Search(len(rs), func(i int) bool { return rs[i].Date > date })
	if i == 0 {
		return rs[0].Rate, true
	}
	return rs[i-1].Rate, true
}

// either is base→quote directly or by inverting quote→base.
func (rb rateBook) either(base, quote, date string) (Dec, bool) {
	if base == quote {
		return fin.One, true
	}
	if r, ok := rb.direct(base, quote, date); ok {
		return r, true
	}
	if r, ok := rb.direct(quote, base, date); ok && r != 0 {
		return fin.One.Div(r), true
	}
	return 0, false
}

// lookup converts base→quote on date: directly, inverted, or across USD,
// EUR or CZK.
func (rb rateBook) lookup(base, quote, date string) (Dec, bool) {
	if r, ok := rb.either(base, quote, date); ok {
		return r, true
	}
	for _, pivot := range []string{"USD", "EUR", "CZK"} {
		if pivot == base || pivot == quote {
			continue
		}
		a, ok1 := rb.either(base, pivot, date)
		b, ok2 := rb.either(pivot, quote, date)
		if ok1 && ok2 {
			return a.Mul(b), true
		}
	}
	return 0, false
}

// rate converts base→quote on date (quote units per 1 base). With no rate
// in the dataset it falls back to the rate the transactions in that
// currency last implied, and notes it.
func (c *ctx) rate(base, quote, date string) Dec {
	if r, ok := c.rates.lookup(base, quote, date); ok {
		return r
	}
	bu, ok1 := c.impliedUSD(base)
	qu, ok2 := c.impliedUSD(quote)
	if ok1 && ok2 && qu != 0 {
		c.note("No " + base + "/" + quote + " rate on " + date + ": used the rate of the latest transactions; add the rate to make the conversion exact.")
		return bu.Div(qu)
	}
	c.note("No " + base + "/" + quote + " rate on " + date + " and no transactions to infer one: the amounts in " + base + " count as zero; add the rate.")
	return 0
}

func (c *ctx) impliedUSD(cur string) (Dec, bool) {
	if cur == "USD" {
		return fin.One, true
	}
	r, ok := c.implied[cur]
	return r, ok
}

// monthEndRate is the rate of base→quote on the last day of month.
func (c *ctx) monthEndRate(base, quote, month string) Dec {
	return c.rate(base, quote, fin.MonthLast(month))
}
