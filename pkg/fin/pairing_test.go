package fin

import (
	"fmt"
	"strings"
	"testing"
)

func pairAccounts() ([]Account, []Entity) {
	return []Account{
		{ID: "inc-usd", EntityID: "inc", Kind: AccountBank, Currency: "USD", Number: "000111222"},
		{ID: "inc-wise", EntityID: "inc", Kind: AccountProcessor, Currency: "USD"},
		{ID: "sro-czk", EntityID: "sro", Kind: AccountBank, Currency: "CZK", IBAN: "CZ65 0800 0000 1920 0014 5399"},
		{ID: "sro-eur", EntityID: "sro", Kind: AccountBank, Currency: "EUR", IBAN: "CZ12 0800 0000 0000 0012 3456"},
		{ID: "inc-wallet", EntityID: "inc", Kind: AccountWallet, Currency: "USDC", Address: "0xEXAMPLE"},
	}, []Entity{
		{ID: "inc", Currency: "USD"}, {ID: "sro", Currency: "CZK"},
	}
}

func TestProposePairs(t *testing.T) {
	accs, ents := pairAccounts()
	txns := []Txn{
		// transfer inside inc, same amount, 1 day apart
		{ID: "o1", AccountID: "inc-usd", Date: "2026-03-02", Amount: D(-1000), Currency: "USD", USDAmount: D(-1000)},
		{ID: "i1", AccountID: "inc-wise", Date: "2026-03-03", Amount: D(1000), Currency: "USD", USDAmount: D(1000)},
		// a decoy: same amount, 4 days later, on another account
		{ID: "i1x", AccountID: "sro-eur", Date: "2026-03-06", Amount: D(1000), Currency: "USD", USDAmount: D(1000)},
		// exchange CZK → EUR inside sro, 1% spread
		{ID: "o2", AccountID: "sro-czk", Date: "2026-03-10", Amount: D(-25000), Currency: "CZK", USDAmount: D(-1250)},
		{ID: "i2", AccountID: "sro-eur", Date: "2026-03-10", Amount: D(990), Currency: "EUR", USDAmount: MustDec("1237.50")},
		// intercompany: inc pays sro, the payment names sro's IBAN; exchange on the way
		{ID: "o3", AccountID: "inc-usd", Date: "2026-03-20", Amount: D(-5000), Currency: "USD", USDAmount: D(-5000),
			CounterpartyAccount: "19-2000145399/0800", Description: "Invoice 2026-004 development services"},
		{ID: "i3", AccountID: "sro-czk", Date: "2026-03-23", Amount: D(99000), Currency: "CZK", USDAmount: D(4950)},
		// crypto purchase: bank → own wallet
		{ID: "o4", AccountID: "inc-usd", Date: "2026-04-01", Amount: D(-300), Currency: "USD", USDAmount: D(-300)},
		{ID: "i4", AccountID: "inc-wallet", Date: "2026-04-01", Amount: D(300), Currency: "USDC", USDAmount: D(300)},
		// too far apart
		{ID: "o5", AccountID: "inc-usd", Date: "2026-05-01", Amount: D(-77), Currency: "USD", USDAmount: D(-77)},
		{ID: "i5", AccountID: "inc-wise", Date: "2026-05-09", Amount: D(77), Currency: "USD", USDAmount: D(77)},
		// exchange outside 3% without the account named: not proposed
		{ID: "o6", AccountID: "sro-czk", Date: "2026-06-01", Amount: D(-25000), Currency: "CZK", USDAmount: D(-1250)},
		{ID: "i6", AccountID: "sro-eur", Date: "2026-06-01", Amount: D(900), Currency: "EUR", USDAmount: D(1125)},
		// already paired
		{ID: "o7", AccountID: "inc-usd", Date: "2026-07-01", Amount: D(-10), Currency: "USD", PairID: "p-old"},
		{ID: "i7", AccountID: "inc-wise", Date: "2026-07-01", Amount: D(10), Currency: "USD"},
	}
	got := ProposePairs(txns, accs, ents, []Pair{{ID: "p-old", Out: "o7", In: "i7x"}})
	byOut := map[string]PairProposal{}
	for _, p := range got {
		byOut[p.Out] = p
	}
	cases := []struct {
		out, in, kind, meaning, reason string
	}{
		{"o1", "i1", PairTransfer, "", "Equal amounts 1000.00 USD, 1 day apart"},
		{"o2", "i2", PairExchange, "", "25000.00 CZK for 990.00 EUR, 1.0% from the reference rate, same day"},
		{"o3", "i3", PairIntercompany, ICService, "The payment names the other account"},
		{"o4", "i4", PairCrypto, "", ""},
	}
	for _, c := range cases {
		p, ok := byOut[c.out]
		if !ok || p.In != c.in || p.Kind != c.kind || p.Meaning != c.meaning || !strings.HasPrefix(p.Reason, c.reason) {
			t.Errorf("%s: got %+v, want in=%s kind=%s meaning=%q reason %q", c.out, p, c.in, c.kind, c.meaning, c.reason)
		}
		if p.Score <= 0 || p.Score > 1 {
			t.Errorf("%s: score %v", c.out, p.Score)
		}
	}
	for _, out := range []string{"o5", "o6", "o7"} {
		if p, ok := byOut[out]; ok {
			t.Errorf("%s should not pair: %+v", out, p)
		}
	}
	if byOut["o3"].Score < byOut["o2"].Score {
		t.Errorf("a named account should score highest: o3 %v, o2 %v", byOut["o3"].Score, byOut["o2"].Score)
	}
	seen := map[string]bool{}
	for i, p := range got {
		if seen[p.Out] || seen[p.In] {
			t.Errorf("a txn is proposed twice: %+v", p)
		}
		seen[p.Out], seen[p.In] = true, true
		if i > 0 && got[i-1].Score < p.Score {
			t.Error("proposals are not sorted by score")
		}
	}
}

func TestMakePair(t *testing.T) {
	cases := []struct {
		name              string
		out, in           Txn
		fee, fxdiff, rate string
	}{
		{"same currency, fee taken",
			Txn{ID: "o", Amount: D(-1000), Currency: "EUR", USDAmount: D(-1250), FX: FX{USDRate: MustDec("1.25")}},
			Txn{ID: "i", Amount: D(990), Currency: "EUR", USDAmount: MustDec("1237.50")},
			"-12.50", "0", "0.99"},
		{"same currency, USD rate moved between the days",
			Txn{ID: "o", Amount: D(-1000), Currency: "EUR", USDAmount: D(-1250), FX: FX{USDRate: MustDec("1.25")}},
			Txn{ID: "i", Amount: D(1000), Currency: "EUR", USDAmount: D(1260)},
			"0", "10", "1"},
		{"exchange: spread is the fee",
			Txn{ID: "o", Amount: D(-25000), Currency: "CZK", USDAmount: D(-1250)},
			Txn{ID: "i", Amount: D(990), Currency: "EUR", USDAmount: MustDec("1237.50")},
			"-12.50", "0", "0.0396"},
	}
	for _, c := range cases {
		p := MakePair(c.out, c.in, PairTransfer)
		if p.Fee != MustDec(c.fee) || p.FXDiff != MustDec(c.fxdiff) || p.Rate != MustDec(c.rate) || p.Out != "o" || p.In != "i" {
			t.Errorf("%s: got fee %s fx %s rate %s", c.name, p.Fee, p.FXDiff, p.Rate)
		}
		if p.Fee+p.FXDiff != c.out.USDAmount+c.in.USDAmount {
			t.Errorf("%s: fee and fx diff do not add up to the loss", c.name)
		}
	}
}

func TestPairCategories(t *testing.T) {
	cats := Index(DefaultCategories(), func(c Category) string { return c.ID })
	for _, k := range []string{PairTransfer, PairExchange, PairIntercompany, PairCrypto} {
		if _, ok := cats[PairCategory(k)]; !ok {
			t.Errorf("PairCategory(%s) = %q is not a default category", k, PairCategory(k))
		}
	}
	cases := []struct {
		meaning  string
		incoming bool
		inc, exp string
		want     string
	}{
		{ICService, true, "services", "contractors", "services"},
		{ICService, false, "services", "contractors", "contractors"},
		{ICService, true, "", "", CatIntercompany},
		{ICLoan, true, "", "", CatIntercompanyLoan},
		{ICRepay, false, "", "", CatIntercompanyLoan},
		{ICCapital, true, "", "", CatIntercompanyCapital},
		{"", false, "x", "y", CatIntercompany},
	}
	for _, c := range cases {
		if got := IntercompanyCategory(c.meaning, c.incoming, c.inc, c.exp); got != c.want {
			t.Errorf("%s in=%v: got %s, want %s", c.meaning, c.incoming, got, c.want)
		}
	}
	sp := PairSplits(Txn{Amount: D(-5), Splits: []Split{{Amount: D(-5), Dims: map[string]string{"project": "p"}}}}, CatInternalTransfer)
	if len(sp) != 1 || sp[0].Amount != D(-5) || sp[0].CashClass != CashInternal || sp[0].Dims["project"] != "p" {
		t.Errorf("PairSplits: %+v", sp)
	}
}

func BenchmarkProposePairs(b *testing.B) {
	accs, ents := pairAccounts()
	txns := benchTxns(10000)
	ids := []string{"inc-usd", "inc-wise", "sro-czk", "sro-eur"}
	for i := range txns {
		txns[i].AccountID = ids[i%4]
		txns[i].Currency = accs[i%4].Currency
		if i%50 == 0 && i+1 < len(txns) {
			txns[i+1].Amount = txns[i].Amount.Neg()
		}
		txns[i].BankID = fmt.Sprint(i)
	}
	b.ResetTimer()
	for b.Loop() {
		ProposePairs(txns, accs, ents, nil)
	}
}
