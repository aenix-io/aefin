package fin

import (
	"fmt"
	"strings"
	"testing"
)

func decp(s string) *Dec { d := MustDec(s); return &d }

func TestRuleMatches(t *testing.T) {
	tx := Txn{EntityID: "sro", AccountID: "fio-czk", Amount: MustDec("-1500"), Currency: "CZK",
		Counterparty: "ČEZ Prodej, a.s.", CounterpartyAccount: "CZ65 0800 0000 1920 0014 5399",
		Description: "Záloha elektřina 03/2026", Reference: "VS 4410"}
	cases := []struct {
		name string
		c    Condition
		want bool
	}{
		{"folded counterparty", Condition{Counterparty: "cez prodej"}, true},
		{"description without accents", Condition{Description: "ELEKTRINA"}, true},
		{"reference is searched too", Condition{Description: "vs 4410"}, true},
		{"regexp, case-insensitive", Condition{DescriptionRegex: `záloha .* \d{2}/2026`}, true},
		{"regexp no match", Condition{DescriptionRegex: `^faktura`}, false},
		{"czech local number equals IBAN", Condition{CounterpartyAccount: "19-2000145399/0800"}, true},
		{"direction out", Condition{Direction: DirectionOut}, true},
		{"direction in", Condition{Direction: DirectionIn}, false},
		{"amount bounds on |amount|", Condition{AmountMin: decp("1000"), AmountMax: decp("2000")}, true},
		{"above max", Condition{AmountMax: decp("1000")}, false},
		{"currency", Condition{Currency: "czk"}, true},
		{"other entity", Condition{EntityID: "inc", Counterparty: "cez"}, false},
		{"all set fields must hold", Condition{Counterparty: "cez", Currency: "EUR"}, false},
	}
	for _, c := range cases {
		r := Rule{Enabled: true, When: c.c}
		if got := r.Matches(tx); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if (Rule{When: Condition{Counterparty: "cez"}}).Matches(tx) {
		t.Error("a disabled rule matched")
	}
}

func TestValidateRule(t *testing.T) {
	ok := Rule{Name: "AWS", When: Condition{Counterparty: "aws"}, Then: Action{Category: "infrastructure"}}
	cases := []struct {
		name string
		mod  func(r *Rule)
		want string
	}{
		{"valid", func(r *Rule) {}, ""},
		{"no name", func(r *Rule) { r.Name = " " }, "no name"},
		{"no condition", func(r *Rule) { r.When = Condition{} }, "every transaction"},
		{"bad regexp", func(r *Rule) { r.When.DescriptionRegex = "(" }, "not a valid regular expression"},
		{"bad direction", func(r *Rule) { r.When.Direction = "up" }, "direction"},
		{"min above max", func(r *Rule) { r.When.AmountMin, r.When.AmountMax = decp("10"), decp("5") }, "above the maximum"},
		{"negative bound", func(r *Rule) { r.When.AmountMin = decp("-1") }, "cannot be negative"},
		{"no action", func(r *Rule) { r.Then = Action{} }, "sets nothing"},
		{"both actions", func(r *Rule) { r.Then.TemplateID = "tpl" }, "both"},
	}
	for _, c := range cases {
		r := ok
		c.mod(&r)
		err := ValidateRule(r)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestReorderRules(t *testing.T) {
	rules := []Rule{{ID: "a", Priority: 1}, {ID: "b", Priority: 2}, {ID: "c", Priority: 3}, {ID: "d", Priority: 7}}
	cases := []struct {
		id   string
		to   int
		want string
	}{
		{"d", 1, "d1 a2 b3 c4"},
		{"a", 3, "b1 c2 a3 d4"},
		{"b", 99, "a1 c2 d3 b4"},
		{"c", 0, "c1 a2 b3 d4"},
		{"zz", 1, "a1 b2 c3 d4"},
	}
	for _, c := range cases {
		var parts []string
		for _, r := range ReorderRules(rules, c.id, c.to) {
			parts = append(parts, fmt.Sprintf("%s%d", r.ID, r.Priority))
		}
		if got := strings.Join(parts, " "); got != c.want {
			t.Errorf("move %s to %d: got %s, want %s", c.id, c.to, got, c.want)
		}
	}
	if rules[3].Priority != 7 {
		t.Error("ReorderRules changed its input")
	}
}

func TestRuleFromCorrection(t *testing.T) {
	tx := Txn{ID: "t9", AccountID: "a", Amount: D(-200), Currency: "EUR", CounterpartyID: "cp-gw", Counterparty: "Google"}
	r, tpl := RuleFromCorrection(tx, []Split{{Amount: D(-200), Category: "saas", Dims: map[string]string{"team": "eng"}}}, "Google Workspace")
	if tpl != nil || r.When.CounterpartyID != "cp-gw" || r.When.Direction != DirectionOut || r.Then.Category != "saas" ||
		r.Then.Dims["team"] != "eng" || r.FromTxn != "t9" || r.ID != "rule-google-workspace" || !r.Enabled {
		t.Fatalf("single split rule: %+v %+v", r, tpl)
	}
	if err := ValidateRule(r); err != nil {
		t.Fatal(err)
	}
	r, tpl = RuleFromCorrection(tx, []Split{{Amount: D(-120), Category: "saas"}, {Amount: D(-80), Category: "marketing"}}, "Google Workspace")
	if tpl == nil || r.Then.TemplateID != tpl.ID || r.Then.Category != "" || len(tpl.Parts) != 2 ||
		tpl.Parts[0].Share != MustDec("0.6") || tpl.Parts[1].Share != MustDec("0.4") {
		t.Fatalf("template rule: %+v %+v", r, tpl)
	}
	next := ApplyTemplate(Txn{Amount: D(-250)}, *tpl)
	if next[0].Amount != D(-150) || next[1].Amount != D(-100) {
		t.Fatalf("template applied: %+v", next)
	}
	r, _ = RuleFromCorrection(Txn{AccountID: "a", Amount: D(5), Currency: "USD", Description: "Interest Q1"}, []Split{{Amount: D(5), Category: "interest"}}, "Interest")
	if r.When.Description != "interest q1" || r.When.AccountID != "a" || r.When.Currency != "USD" || r.When.Direction != DirectionIn {
		t.Fatalf("description rule: %+v", r.When)
	}
}

func suggestDataset() *Dataset {
	return &Dataset{
		Categories: DefaultCategories(),
		Counterparties: []Counterparty{
			{ID: "cp-north", Name: "Northwind s.r.o.", Aliases: []string{"NORTHWIND SRO"}, Accounts: []string{"CZ6508000000192000145399"}},
			{ID: "cp-host", Name: "Example Hosting GmbH", Category: "infrastructure"},
		},
		Templates: []Template{{ID: "tpl-ws", Name: "Workspace", Parts: []TemplatePart{
			{Share: MustDec("0.6"), Category: "saas", Dims: map[string]string{"team": "eng"}},
			{Share: MustDec("0.4"), Category: "saas", Dims: map[string]string{"team": "sales"}},
		}}},
		Rules: []Rule{
			{ID: "r2", Name: "Card fees", Priority: 2, Enabled: true, When: Condition{Description: "card fee"}, Then: Action{Category: "bank-fees"}},
			{ID: "r1", Name: "Workspace", Priority: 1, Enabled: true, When: Condition{Counterparty: "workspace"}, Then: Action{TemplateID: "tpl-ws"}},
			{ID: "r0", Name: "Off", Priority: 0, Enabled: false, When: Condition{Counterparty: "workspace"}, Then: Action{Category: "travel"}},
		},
		Txns: []Txn{
			{ID: "h1", Date: "2026-01-10", Amount: D(-1000), Counterparty: "Northwind s.r.o.", CounterpartyID: "cp-north", Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-1000), Category: "contractors", Dims: map[string]string{"person": "ana"}}}},
			{ID: "h2", Date: "2026-02-10", Amount: D(-1000), Counterparty: "Northwind s.r.o.", CounterpartyID: "cp-north", Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-1000), Category: "contractors", Dims: map[string]string{"person": "ana"}}}},
			{ID: "h3", Date: "2026-03-10", Amount: D(-5000), Counterparty: "Northwind s.r.o.", CounterpartyID: "cp-north", Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-3000), Category: "contractors", Dims: map[string]string{"person": "ana"}}, {Amount: D(-2000), Category: "travel"}}},
			{ID: "h4", Date: "2026-03-12", Amount: D(-90), Counterparty: "Coffee Corner", Status: TxnConfirmed,
				Splits: []Split{{Amount: D(-90), Category: "office"}}},
			{ID: "h5", Date: "2026-03-13", Amount: D(-80), Counterparty: "Unconfirmed Ltd", Status: TxnSuggested,
				Splits: []Split{{Amount: D(-80), Category: "office"}}},
		},
	}
}

func TestSuggest(t *testing.T) {
	d := suggestDataset()
	ix := NewSuggestIndex(d)
	cases := []struct {
		name   string
		t      Txn
		source string
		conf   float64
		why    string
		splits string
	}{
		{"template rule wins by priority", Txn{Amount: D(-100), Counterparty: "Google Workspace", Description: "card fee"},
			SourceRule, ConfidenceRule, "Rule “Workspace”", "-60.00 saas, -40.00 saas"},
		{"category rule", Txn{Amount: D(-3), Description: "Card fee March"},
			SourceRule, ConfidenceRule, "Rule “Card fees”", "-3.00 bank-fees"},
		{"counterparty default", Txn{Amount: D(-700), Counterparty: "Example Hosting GmbH"},
			SourceCounterparty, ConfidenceCounterparty, "Default category of Example Hosting GmbH", "-700.00 infrastructure"},
		{"history: similar amount, found by account", Txn{Amount: D(-1100), CounterpartyAccount: "19-2000145399/0800"},
			SourceHistory, 0.7, "Like 2 earlier payments to Northwind s.r.o.", "-1100.00 contractors"},
		{"history: similar to the split one, scaled", Txn{Amount: D(-4500), Counterparty: "NORTHWIND SRO"},
			SourceHistory, 0.6, "Like an earlier payment to Northwind s.r.o.", "-2700.00 contractors, -1800.00 travel"},
		{"history: no similar amount, most frequent", Txn{Amount: D(-20000), Counterparty: "Northwind s.r.o."},
			SourceHistory, 0.6, "Most frequent categorisation of Northwind s.r.o. (2 of 3)", "-20000.00 contractors"},
		{"history by folded name without a record", Txn{Amount: D(-95), Counterparty: "COFFEE  CORNER"},
			SourceHistory, 0.6, "Like an earlier payment to COFFEE  CORNER", "-95.00 office"},
		{"unconfirmed history does not count", Txn{Amount: D(-80), Counterparty: "Unconfirmed Ltd"}, "", 0, "", ""},
	}
	for _, c := range cases {
		splits, s := Suggest(c.t, d, ix)
		if c.source == "" {
			if s != nil || splits != nil {
				t.Errorf("%s: want nothing, got %+v", c.name, s)
			}
			continue
		}
		if s == nil {
			t.Errorf("%s: no suggestion", c.name)
			continue
		}
		var parts []string
		var sum Dec
		for _, sp := range splits {
			parts = append(parts, sp.Amount.String()+" "+sp.Category)
			sum += sp.Amount
		}
		if s.Source != c.source || fmt.Sprintf("%.2f", s.Confidence) != fmt.Sprintf("%.2f", c.conf) || s.Why != c.why ||
			strings.Join(parts, ", ") != c.splits || sum != c.t.Amount {
			t.Errorf("%s:\n got %s %.2f %q [%s]\nwant %s %.2f %q [%s]", c.name, s.Source, s.Confidence, s.Why, strings.Join(parts, ", "),
				c.source, c.conf, c.why, c.splits)
		}
	}
	splits, _ := Suggest(Txn{Amount: D(-1000), Counterparty: "Northwind s.r.o."}, d, ix)
	if splits[0].Dims["person"] != "ana" {
		t.Errorf("dims lost: %+v", splits[0])
	}
	splits, _ = Suggest(Txn{Amount: D(-3), Description: "card fee"}, d, ix)
	if splits[0].CashClass != CashOperating {
		t.Errorf("cash class not filled: %+v", splits[0])
	}
	if got := ix.Counterparty(Txn{Counterparty: "northwind sro"}); got != "cp-north" {
		t.Errorf("alias lookup: %q", got)
	}
}

func BenchmarkSuggestBatch(b *testing.B) {
	d := &Dataset{Categories: DefaultCategories(), Txns: benchTxns(10000)}
	for i := range 40 {
		d.Rules = append(d.Rules, Rule{ID: fmt.Sprint(i), Name: fmt.Sprint(i), Priority: i, Enabled: true,
			When: Condition{Counterparty: fmt.Sprintf("vendor %d", i)}, Then: Action{Category: "saas"}})
	}
	batch := benchTxns(10000)
	b.ResetTimer()
	for b.Loop() {
		ix := NewSuggestIndex(d)
		for i := range batch {
			Suggest(batch[i], d, ix)
		}
	}
}
