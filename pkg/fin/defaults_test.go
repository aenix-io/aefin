package fin

import (
	"strings"
	"testing"
)

func TestDefaultCategories(t *testing.T) {
	cats := DefaultCategories()
	idx := Index(cats, func(c Category) string { return c.ID })
	if len(idx) != len(cats) {
		t.Fatal("duplicate category ids")
	}
	for _, c := range cats {
		if c.Parent != "" {
			if _, ok := idx[c.Parent]; !ok {
				t.Errorf("%s: parent %q does not exist", c.ID, c.Parent)
			}
		}
		if CategoryKind(cats, c.ID) == "" || c.CashClass == "" || c.Name == "" {
			t.Errorf("%s: kind, cash class or name missing", c.ID)
		}
		if strings.Contains(c.ID, "intercompany") && !strings.HasPrefix(c.ID, "intercompany") {
			t.Errorf("%s: intercompany ids must start with intercompany", c.ID)
		}
	}
	want := map[string]string{
		"internal-transfer": KindTransfer, "fx-exchange": KindTransfer, "intercompany-service": KindTransfer,
		"intercompany-loan": KindFinance, "intercompany-capital": KindFinance, "crypto-purchase": KindAsset,
		"bank-fees": KindExpense, "fx-loss": KindExpense, "payroll": KindExpense, "payroll-salaries": KindExpense,
		"payroll-taxes": KindExpense, "contractors": KindExpense,
	}
	for id, kind := range want {
		if got := CategoryKind(cats, id); got != kind {
			t.Errorf("%s: kind %q, want %q", id, got, kind)
		}
	}
	for _, id := range []string{"payroll", "payroll-salaries", "payroll-taxes", "contractors"} {
		if !cats[idx[id]].Payroll {
			t.Errorf("%s must be a payroll category", id)
		}
	}
	if cats[idx["payroll-salaries"]].Parent != "payroll" {
		t.Error("payroll-salaries must sit under payroll")
	}
}

func TestDefaultDims(t *testing.T) {
	got := map[string]DimKind{}
	for _, d := range DefaultDims() {
		got[d.ID] = d
	}
	for _, id := range []string{DimPerson, DimTeam, DimCustomer, DimProject, DimDeal, DimStream, DimCostType} {
		if _, ok := got[id]; !ok {
			t.Errorf("dimension %s missing", id)
		}
	}
	if len(got[DimStream].Values) != 3 || len(got[DimCostType].Values) != 2 {
		t.Error("stream and cost type values")
	}
}

func TestDefaultAccountMap(t *testing.T) {
	cats := append(DefaultCategories(), Category{ID: "conference-x", Parent: "marketing"}, Category{ID: "orphan", Kind: KindIncome})
	cases := []struct {
		chart string
		want  map[string]string
	}{
		{ChartCZ, map[string]string{"payroll-salaries": "521", "contractors": "518", "fx-loss": "563", "services": "602",
			"intercompany-service": "365", "vat": "343", "corporate-tax": "591", "internal-transfer": "261", "conference-x": "518", "orphan": "602"}},
		{ChartUS, map[string]string{"payroll": "6000", "contractors": "6100", "saas": "6200", "infrastructure": "6300",
			"bank-fees": "6700", "fx-loss": "7100", "services": "4100", "conference-x": "6400", "orphan": "4000"}},
	}
	for _, c := range cases {
		m := DefaultAccountMap(Entity{ID: "e", Chart: c.chart}, cats)
		codes := map[string]bool{}
		for _, a := range m.Accounts {
			codes[a.Code] = true
		}
		for _, cat := range cats {
			code, ok := m.Map[cat.ID]
			if !ok || !codes[code] {
				t.Errorf("%s: %s maps to %q, not an account of the chart", c.chart, cat.ID, code)
			}
		}
		for id, code := range c.want {
			if m.Map[id] != code {
				t.Errorf("%s: %s → %s, want %s", c.chart, id, m.Map[id], code)
			}
		}
		if m.Bank[""] == "" || m.EntityID != "e" {
			t.Errorf("%s: bank default or entity missing", c.chart)
		}
	}
	if m := DefaultAccountMap(Entity{ID: "x"}, cats); len(m.Map) != 0 {
		t.Error("no chart must give an empty map")
	}
}
