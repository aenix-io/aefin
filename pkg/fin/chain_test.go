package fin

import (
	"strings"
	"testing"
)

func TestValidateChain(t *testing.T) {
	txns := map[string]Txn{
		"pay": {ID: "pay", Amount: D(-3000), Currency: "USD", USDAmount: D(-3000)},
		"in":  {ID: "in", Amount: D(100), Currency: "USD"},
	}
	good := Chain{Name: "Example Payroll Agent", SourceTxns: []string{"pay"}, Links: []ChainLink{
		{PersonID: "ana", Amount: D(1500), Currency: "USDT", USDAmount: D(1500), Date: "2026-03-05"},
		{PersonID: "ben", Amount: D(1400), Currency: "USDT", USDAmount: D(1400), Date: "2026-03-05"},
	}}
	cases := []struct {
		name string
		mod  func(c *Chain)
		want string
	}{
		{"valid", func(c *Chain) {}, ""},
		{"no name", func(c *Chain) { c.Name = "" }, "no name"},
		{"no source", func(c *Chain) { c.SourceTxns = nil }, "no source"},
		{"unknown source", func(c *Chain) { c.SourceTxns = []string{"zzz"} }, "does not exist"},
		{"incoming source", func(c *Chain) { c.SourceTxns = []string{"in"} }, "incoming"},
		{"twice", func(c *Chain) { c.SourceTxns = []string{"pay", "pay"} }, "twice"},
		{"no links", func(c *Chain) { c.Links = nil }, "no recipients"},
		{"no person", func(c *Chain) {
			c.Links = []ChainLink{{Amount: D(1), Currency: "USD", USDAmount: D(1), Date: "2026-03-01"}}
		}, "no person"},
		{"zero amount", func(c *Chain) {
			c.Links = []ChainLink{{PersonID: "a", Currency: "USD", USDAmount: D(1), Date: "2026-03-01"}}
		}, "must be positive"},
		{"no USD", func(c *Chain) {
			c.Links = []ChainLink{{PersonID: "a", Amount: D(1), Currency: "BTC", Date: "2026-03-01"}}
		}, "USD value"},
		{"no currency", func(c *Chain) {
			c.Links = []ChainLink{{PersonID: "a", Amount: D(1), USDAmount: D(1), Date: "2026-03-01"}}
		}, "no currency"},
		{"bad date", func(c *Chain) {
			c.Links = []ChainLink{{PersonID: "a", Amount: D(1), Currency: "USD", USDAmount: D(1), Date: "5 March"}}
		}, "not a date"},
	}
	for _, c := range cases {
		ch := good
		c.mod(&ch)
		err := ValidateChain(ch, txns)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestChainSummary(t *testing.T) {
	txns := map[string]Txn{
		"p1": {USDAmount: D(-2000)},
		"p2": {USDAmount: D(-1000)},
	}
	cases := []struct {
		name                    string
		links                   []Dec
		source, delivered, kept string
		topped                  bool
	}{
		{"fee and spread kept", []Dec{D(1500), D(1400)}, "3000", "2900", "100", false},
		{"intermediary added money", []Dec{D(1600), D(1500)}, "3000", "3100", "-100", true},
		{"everything delivered", []Dec{D(3000)}, "3000", "3000", "0", false},
	}
	for _, c := range cases {
		ch := Chain{SourceTxns: []string{"p1", "p2", "gone"}}
		for _, l := range c.links {
			ch.Links = append(ch.Links, ChainLink{USDAmount: l})
		}
		s, d, k := ChainSummary(ch, txns)
		bd := ChainBreakdown(ch, txns)
		if s != MustDec(c.source) || d != MustDec(c.delivered) || k != MustDec(c.kept) || bd.ToppedUp != c.topped {
			t.Errorf("%s: got %s %s %s %v", c.name, s, d, k, bd.ToppedUp)
		}
	}
}
