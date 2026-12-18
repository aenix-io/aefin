package fin

import (
	"strings"
	"testing"
)

func testRates() []Rate {
	return []Rate{
		// ČNB: CZK per 1 unit (JPY stored per 1 although ČNB quotes per 100).
		{Date: "2026-03-13", Base: "EUR", Quote: "CZK", Rate: MustDec("25.000"), Source: RateCNB},
		{Date: "2026-03-13", Base: "USD", Quote: "CZK", Rate: MustDec("20.000"), Source: RateCNB},
		{Date: "2026-03-16", Base: "EUR", Quote: "CZK", Rate: MustDec("25.100"), Source: RateCNB},
		{Date: "2026-03-13", Base: "JPY", Quote: "CZK", Rate: MustDec("0.15"), Source: RateCNB},
		// ECB: per 1 EUR.
		{Date: "2026-03-13", Base: "EUR", Quote: "USD", Rate: MustDec("1.25"), Source: RateECB},
		{Date: "2026-03-13", Base: "EUR", Quote: "CZK", Rate: MustDec("25.05"), Source: RateECB},
		{Date: "2026-01-02", Base: "EUR", Quote: "USD", Rate: MustDec("1.10"), Source: RateECB},
	}
}

func TestRateBook(t *testing.T) {
	b := NewRateBook(testRates())
	cases := []struct {
		name, base, quote, date, src string
		want, wantDate               string // "" want: not found
	}{
		{"direct", "EUR", "CZK", "2026-03-13", RateCNB, "25", "2026-03-13"},
		{"weekend uses Friday", "EUR", "CZK", "2026-03-15", RateCNB, "25", "2026-03-13"},
		{"Monday has its own", "EUR", "CZK", "2026-03-16", RateCNB, "25.1", "2026-03-16"},
		{"inverse", "CZK", "EUR", "2026-03-13", RateCNB, "0.04", "2026-03-13"},
		{"cross through CZK", "EUR", "USD", "2026-03-13", RateCNB, "1.25", "2026-03-13"},
		{"cross through EUR", "USD", "CZK", "2026-03-13", RateECB, "20.04", "2026-03-13"},
		{"per-100 currency stored per 1", "JPY", "CZK", "2026-03-13", RateCNB, "0.15", "2026-03-13"},
		{"same currency", "CZK", "CZK", "2026-03-13", RateCNB, "1", "2026-03-13"},
		{"more than 10 days back", "EUR", "USD", "2026-01-20", RateECB, "", ""},
		{"exactly 10 days back", "EUR", "USD", "2026-01-12", RateECB, "1.1", "2026-01-02"},
		{"nothing before", "EUR", "USD", "2025-12-30", RateECB, "", ""},
		{"stablecoin as USD", "USDC", "EUR", "2026-03-13", RateECB, "0.8", "2026-03-13"},
		{"stablecoin to USD", "USDT", "USD", "2026-03-13", RateECB, "1", "2026-03-13"},
		{"other source has nothing", "EUR", "USD", "2026-03-13", RateBank, "", ""},
	}
	for _, c := range cases {
		r, d, ok := b.Rate(c.base, c.quote, c.date, c.src)
		if c.want == "" {
			if ok {
				t.Errorf("%s: want none, got %s on %s", c.name, r, d)
			}
			continue
		}
		if !ok || r != MustDec(c.want) || d != c.wantDate {
			t.Errorf("%s: got %s %s %v, want %s %s", c.name, r, d, ok, c.want, c.wantDate)
		}
	}
	// A stablecoin with its own rate uses it.
	b2 := NewRateBook(append(testRates(), Rate{Date: "2026-03-13", Base: "USDT", Quote: "USD", Rate: MustDec("0.998"), Source: RateECB}))
	if r, _, _ := b2.Rate("USDT", "USD", "2026-03-13", RateECB); r != MustDec("0.998") {
		t.Errorf("stablecoin own rate: %s", r)
	}
}

func TestConvert(t *testing.T) {
	b := NewRateBook(testRates())
	sro := Entity{ID: "sro", Currency: "CZK", RateSource: RateCNB}
	inc := Entity{ID: "inc", Currency: "USD", RateSource: RateBank}
	fl := Entity{ID: "fl", Currency: "EUR", RateSource: RateECB}
	cases := []struct {
		name            string
		t               Txn
		e               Entity
		bankRate        string
		entity, usd     string
		source, errPart string
	}{
		{"czk in czk entity: USD via ČNB", Txn{Amount: D(-1000), Currency: "CZK", Date: "2026-03-13"}, sro, "", "-1000", "-50", RateCNB, ""},
		{"eur in czk entity: ČNB", Txn{Amount: D(-100), Currency: "EUR", Date: "2026-03-14"}, sro, "", "-2500", "-125", RateCNB, ""},
		{"usd in usd entity", Txn{Amount: D(100), Currency: "USD", Date: "2026-03-13"}, inc, "", "100", "100", RateSame, ""},
		{"eur in usd entity, bank rate given", Txn{Amount: D(-100), Currency: "EUR", Date: "2026-03-13"}, inc, "1.2", "-120", "-120", RateBank, ""},
		{"eur in usd entity, rate from the instructed amount", Txn{Amount: D(-100), Currency: "EUR", OrigAmount: D(-123), OrigCurrency: "USD", Date: "2026-03-13"}, inc, "", "-123", "-123", RateBank, ""},
		{"eur in usd entity, no bank rate: ECB", Txn{Amount: D(-100), Currency: "EUR", Date: "2026-03-13"}, inc, "", "-125", "-125", RateECB, ""},
		{"czk in eur entity: ECB", Txn{Amount: MustDec("-2505"), Currency: "CZK", Date: "2026-03-13"}, fl, "", "-100", "-125", RateECB, ""},
		{"usdc in usd entity", Txn{Amount: D(-500), Currency: "USDC", Date: "2026-03-13"}, inc, "", "-500", "-500", RateECB, ""},
		{"missing rate names it", Txn{Amount: D(-100), Currency: "EUR", Date: "2026-06-01"}, fl, "", "", "", "", "No ECB rate for EUR→USD on 2026-06-01"},
		{"missing ECB rate", Txn{Amount: D(-100), Currency: "GBP", Date: "2026-03-14"}, inc, "", "", "", "", "No ECB rate for GBP→USD on 2026-03-14 or the 10 days before it"},
		{"missing ČNB rate", Txn{Amount: D(-100), Currency: "EUR", Date: "2026-05-01"}, sro, "", "", "", "", "No ČNB rate for EUR→CZK on 2026-05-01"},
	}
	for _, c := range cases {
		tx := c.t
		var br Dec
		if c.bankRate != "" {
			br = MustDec(c.bankRate)
		}
		err := Convert(&tx, c.e, b, br)
		if c.entity == "" {
			if err == nil || !strings.Contains(err.Error(), c.errPart) {
				t.Errorf("%s: got %v, want %q", c.name, err, c.errPart)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if tx.EntityAmount != MustDec(c.entity) || tx.USDAmount != MustDec(c.usd) || tx.FX.Source != c.source {
			t.Errorf("%s: got %s %s %s, want %s %s %s", c.name, tx.EntityAmount, tx.USDAmount, tx.FX.Source, c.entity, c.usd, c.source)
		}
	}
}

func TestReconvert(t *testing.T) {
	ents := []Entity{{ID: "sro", Currency: "CZK", RateSource: RateCNB}, {ID: "inc", Currency: "USD", RateSource: RateBank}}
	b := NewRateBook(testRates())
	txns := []Txn{
		{ID: "a", EntityID: "sro", Amount: D(-100), Currency: "EUR", Date: "2026-03-13"},
		{ID: "b", EntityID: "inc", Amount: D(-100), Currency: "EUR", Date: "2026-03-13"},
		{ID: "c", EntityID: "nope", Amount: D(1), Currency: "USD", Date: "2026-03-13"},
	}
	_ = Convert(&txns[0], ents[0], b, 0)
	_ = Convert(&txns[1], ents[1], b, MustDec("1.2"))
	// ČNB corrects its EUR fixing.
	rates := testRates()
	rates[0].Rate = MustDec("26")
	changed, err := Reconvert(txns, ents, NewRateBook(rates))
	if len(changed) != 1 || changed[0] != "a" || txns[0].EntityAmount != D(-2600) {
		t.Fatalf("changed %v, a = %s", changed, txns[0].EntityAmount)
	}
	if txns[1].EntityAmount != D(-120) || txns[1].FX.Source != RateBank {
		t.Fatalf("the bank rate was not kept: %+v", txns[1])
	}
	if err == nil || !strings.Contains(err.Error(), `entity "nope"`) {
		t.Fatalf("err %v", err)
	}
}
