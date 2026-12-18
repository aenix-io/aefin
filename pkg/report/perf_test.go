//go:build !race

// The time limits hold for a normal build; the race detector slows every
// report several times, so this file is left out of -race runs.

package report

import (
	"fmt"
	"testing"
	"time"

	"github.com/aenix-io/aefin/pkg/fin"
)

// bigFixture is the fixture grown to about 10 000 transactions over 12
// months across the three entities, with invoices and allocations for a
// share of the receipts, service periods on some costs, and person and
// customer dimensions.
func bigFixture() *fin.Dataset {
	d := fixture()
	b := &fixtureBuilder{d: d, ents: map[string]string{"inc": "USD", "sro": "CZK", "osvc": "EUR"}, accts: map[string]fin.Account{}}
	for _, a := range d.Accounts {
		b.accts[a.ID] = a
	}
	accounts := []string{"inc-bank", "sro-czk", "sro-eur", "sro-usd", "osvc-bank"}
	cats := []string{"saas", "travel", "hosting", "rent", "payroll", "contractors", "bank-fees"}
	people := []string{"alice", "bob", "carol", "dave", "erin", "frank"}
	customers := []string{"northwind", "contoso", "fabrikam", "globex"}
	months := fin.MonthList("2025-12", "2026-11")
	for i := len(d.Txns); i < 10000; i++ {
		m := months[i%len(months)]
		day := fmt.Sprintf("%02d", 1+i%28)
		acct := accounts[i%len(accounts)]
		id := fmt.Sprintf("big-%d", i)
		if i%5 == 0 {
			cu := customers[i%len(customers)]
			b.txn(id, acct, m+"-"+day, "", nil, b.split(fmt.Sprintf("%d", 100+i%900), "rev-services", "customer", cu, "stream", "services"))
			if acct == "inc-bank" {
				inv := "BIG-" + id
				b.invoice(inv, "cp-contoso", cu, m+"-01", m+"-"+day, fmt.Sprintf("%d", 100+i%900),
					fin.InvoiceLine{Description: "Work", Amount: fin.D(int64(100 + i%900)), Category: "rev-services", Recurring: i%10 == 0,
						ServiceFrom: fin.MonthFirst(m), ServiceTo: fin.MonthLast(m)})
				b.alloc(id, inv, fmt.Sprintf("%d", 100+i%900))
			}
			continue
		}
		s1 := b.split(fmt.Sprintf("-%d", 50+i%700), cats[i%len(cats)], "person", people[i%len(people)])
		s2 := b.split(fmt.Sprintf("-%d", 10+i%90), cats[(i+3)%len(cats)], "team", "eng")
		if i%7 == 0 {
			s1.ServiceFrom, s1.ServiceTo = fin.MonthFirst(m), fin.MonthLast(fin.ShiftMonth(m, 2))
		}
		b.txn(id, acct, m+"-"+day, "cp-cloud", nil, s1, s2)
	}
	return d
}

var allReports = []struct {
	name string
	fn   func(*fin.Dataset, Options) Report
}{
	{"Home", Home}, {"MonthlyPack", MonthlyPack}, {"PlanFact", PlanFact}, {"PnL", PnL}, {"CashFlow", CashFlow},
	{"Forecast13W", Forecast13W}, {"Forecast12M", Forecast12M}, {"Runway", Runway}, {"People", People},
	{"Customers", Customers}, {"Investor", Investor}, {"AccountantExport", AccountantExport}, {"Intercompany", Intercompany},
}

// TestPerformance: every report on 10 000 transactions, the group and the
// accrual basis included, in under 200 ms.
func TestPerformance(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	d := bigFixture()
	if len(d.Txns) < 10000 {
		t.Fatalf("%d transactions", len(d.Txns))
	}
	for _, o := range []Options{
		{Today: fixtureToday, From: "2025-12", To: "2026-11", Admin: true},
		{Today: fixtureToday, From: "2025-12", To: "2026-11", Basis: BasisAccrual, Entity: "sro"},
	} {
		for _, r := range allReports {
			best := time.Hour
			for range 3 {
				start := time.Now()
				r.fn(d, o)
				if el := time.Since(start); el < best {
					best = el
				}
			}
			if best > 200*time.Millisecond {
				t.Errorf("%s (%s, %s): %s, want under 200ms", r.name, o.Entity, o.Basis, best)
			}
		}
		start := time.Now()
		InvestorUpdate(d, o)
		if el := time.Since(start); el > 400*time.Millisecond {
			t.Errorf("InvestorUpdate: %s", el)
		}
	}
}

func BenchmarkReports(b *testing.B) {
	d := bigFixture()
	o := Options{Today: fixtureToday, From: "2025-12", To: "2026-11", Admin: true}
	for _, r := range allReports {
		b.Run(r.name, func(b *testing.B) {
			for range b.N {
				r.fn(d, o)
			}
		})
	}
}
