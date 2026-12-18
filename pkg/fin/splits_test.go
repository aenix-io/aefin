package fin

import (
	"fmt"
	"strings"
	"testing"
)

func decs(ss ...string) []Dec {
	out := make([]Dec, len(ss))
	for i, s := range ss {
		out[i] = MustDec(s)
	}
	return out
}

func TestSplitByShares(t *testing.T) {
	cases := []struct {
		total  string
		shares []string
		want   []string
	}{
		{"100", []string{"0.33333333", "0.33333333", "0.33333334"}, []string{"33.33", "33.33", "33.34"}},
		{"-100", []string{"1", "1", "1"}, []string{"-33.34", "-33.33", "-33.33"}},
		{"10.01", []string{"0.5", "0.5"}, []string{"5.01", "5.00"}},
		{"1", []string{"0.6", "0.4"}, []string{"0.60", "0.40"}},
		{"0.00000003", []string{"1", "1"}, []string{"0.00000002", "0.00000001"}},
		{"50", []string{"0", "0"}, []string{"0", "50"}},
		{"7", []string{"0", "1"}, []string{"0", "7"}},
	}
	for _, c := range cases {
		got := SplitByShares(MustDec(c.total), decs(c.shares...))
		var sum Dec
		for _, g := range got {
			sum += g
		}
		if sum != MustDec(c.total) {
			t.Errorf("%s %v: parts %v sum to %s", c.total, c.shares, got, sum)
		}
		if fmt.Sprint(got) != fmt.Sprint(decs(c.want...)) {
			t.Errorf("%s %v: got %v, want %v", c.total, c.shares, got, c.want)
		}
	}
}

func TestApplyTemplate(t *testing.T) {
	fixed := D(10)
	tpl := Template{ID: "gw", Parts: []TemplatePart{
		{Amount: &fixed, Category: "saas", Memo: "admin seat"},
		{Share: MustDec("0.6"), Category: "saas", Dims: map[string]string{"team": "eng"}},
		{Share: MustDec("0.4"), Category: "saas", Dims: map[string]string{"team": "sales"}},
	}}
	cases := []struct {
		amount string
		want   []string
	}{
		{"-110", []string{"-10", "-60", "-40"}},
		{"-100.01", []string{"-10", "-54.01", "-36.00"}},
		{"-10", []string{"-10", "0", "0"}},
	}
	for _, c := range cases {
		got := ApplyTemplate(Txn{Amount: MustDec(c.amount)}, tpl)
		var amts []Dec
		var sum Dec
		for _, s := range got {
			amts = append(amts, s.Amount)
			sum += s.Amount
		}
		if sum != MustDec(c.amount) || fmt.Sprint(amts) != fmt.Sprint(decs(c.want...)) {
			t.Errorf("%s: got %v (sum %s), want %v", c.amount, amts, sum, c.want)
		}
		if got[1].Dims["team"] != "eng" || got[1].Share != MustDec("0.6") {
			t.Errorf("part 2 lost its dims or share: %+v", got[1])
		}
	}
	// No share parts: the last part takes what the fixed parts leave.
	only := Template{Parts: []TemplatePart{{Amount: &fixed, Category: "a"}, {Amount: &fixed, Category: "b"}}}
	got := ApplyTemplate(Txn{Amount: D(25)}, only)
	if got[0].Amount != D(10) || got[1].Amount != D(15) {
		t.Errorf("fixed-only template: %+v", got)
	}
}

func TestRebalance(t *testing.T) {
	sp := []Split{{Amount: D(-30)}, {Amount: D(-30)}, {Amount: D(-40)}}
	cases := []struct {
		name   string
		in     []Split
		edited int
		want   []string
	}{
		{"first edited, last absorbs", func() []Split { s := append([]Split(nil), sp...); s[0].Amount = D(-50); return s }(), 0, []string{"-50", "-30", "-20"}},
		{"last edited, previous absorbs", func() []Split { s := append([]Split(nil), sp...); s[2].Amount = D(-10); return s }(), 2, []string{"-30", "-60", "-10"}},
		{"single part", []Split{{Amount: D(-1)}}, 0, []string{"-100"}},
	}
	for _, c := range cases {
		got := Rebalance(c.in, D(-100), c.edited)
		var amts []Dec
		for _, s := range got {
			amts = append(amts, s.Amount)
		}
		if fmt.Sprint(amts) != fmt.Sprint(decs(c.want...)) {
			t.Errorf("%s: got %v, want %v", c.name, amts, c.want)
		}
	}
}

func TestValidateSplits(t *testing.T) {
	cats := []Category{{ID: "saas", Name: "SaaS"}, {ID: "old", Name: "Old", Archived: true}}
	cases := []struct {
		name string
		t    Txn
		want string // substring of the error, "" for none
	}{
		{"ok", Txn{Amount: D(-100), Splits: []Split{{Amount: D(-60), Category: "saas"}, {Amount: D(-40), Category: "saas"}}}, ""},
		{"zero part allowed", Txn{Amount: D(-100), Splits: []Split{{Amount: D(-100), Category: "saas"}, {Amount: 0, Category: "saas"}}}, ""},
		{"sum off", Txn{Amount: D(-100), Splits: []Split{{Amount: D(-60), Category: "saas"}}}, "difference is -40"},
		{"wrong sign", Txn{Amount: D(-100), Splits: []Split{{Amount: D(-110), Category: "saas"}, {Amount: D(10), Category: "saas"}}}, "same sign"},
		{"unknown category", Txn{Amount: D(5), Splits: []Split{{Amount: D(5), Category: "nope"}}}, "does not exist"},
		{"archived allowed while suggested", Txn{Amount: D(5), Status: TxnSuggested, Splits: []Split{{Amount: D(5), Category: "old"}}}, ""},
		{"archived refused when confirmed", Txn{Amount: D(5), Status: TxnConfirmed, Splits: []Split{{Amount: D(5), Category: "old"}}}, "archived"},
		{"no category when confirmed", Txn{Amount: D(5), Status: TxnConfirmed, Splits: []Split{{Amount: D(5)}}}, "no category"},
		{"bad share", Txn{Amount: D(5), Splits: []Split{{Amount: D(5), Share: D(2), Category: "saas"}}}, "share"},
		{"no splits", Txn{Amount: D(5)}, "no splits"},
	}
	for _, c := range cases {
		err := ValidateSplits(c.t, cats)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: got %v, want an error with %q", c.name, err, c.want)
		}
	}
}

func TestScaleSplits(t *testing.T) {
	src := []Split{{Amount: D(-60), Category: "a"}, {Amount: D(-40), Category: "b"}}
	got := ScaleSplits(src, D(-100), MustDec("-123.45"))
	if got[0].Amount != MustDec("-74.07") || got[1].Amount != MustDec("-49.38") {
		t.Fatalf("got %v %v", got[0].Amount, got[1].Amount)
	}
}
