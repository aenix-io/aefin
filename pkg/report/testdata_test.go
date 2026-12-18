package report

import (
	"fmt"

	"github.com/aenix-io/aefin/pkg/fin"
)

// The fixture is an invented group: Northwind Holdings Inc (USD), Example
// s.r.o. (CZK, with EUR and USD accounts) and a sole proprietor in EUR,
// from 2025-11 to 2026-12-18 (Today). Rates are constant so that the
// expected numbers can be worked out by hand: 1 USD = 20 CZK,
// 1 EUR = 1.10 USD = 22 CZK.
//
// Every month (days before Today only):
//
//	Inc:  01 payroll −15000 (alice −8000, bob −7000; in December alice only)
//	      05 hosting (COGS) −2000 (−500 for customer northwind)
//	      10 SaaS −1000 (team eng −600, team sales −400)
//	      15 Northwind pays its monthly invoice +10000 (not in December)
//	      20 intercompany service to the s.r.o. −20000 (fee 10)
//	      25 contractors −6000 to an intermediary; a chain pays erin 3000
//	         and frank 2800, the intermediary keeps 200
//	s.r.o.: 01 payroll −180000 CZK (dave −100000, carol −80000)
//	      03 rent −50000 CZK; 12 hosting (COGS) −1000 EUR
//	      20 intercompany service received +19990 USD
//	      22 exchange −19990 USD → +399000 CZK (FX difference 40 USD)
//	Sole proprietor: 08 consulting income +3000 EUR (customer contoso),
//	      18 travel −200 EUR
//
// One-offs: Fabrikam's annual prepayment of 12000 (invoice 2026-01-05,
// service 2026, paid 2026-01-20); Contoso's services invoice of 20000
// (issued 2026-03-10, paid 2026-04-20); Globex's invoice of 5000 (issued
// 2026-08-01, due 2026-08-31, never paid); a 1099 contractor paid 2500 on
// 2026-05-02; 0.2 BTC bought for 10000 on 2026-06-10 and 0.05 BTC sold
// for 3000 on 2026-09-10; an unpaired intercompany payment of 500 EUR by
// the sole proprietor on 2026-10-28; a received invoice of 2000 due
// 2026-12-31.
//
// In a whole month the group (USD, cash basis) earns 13300 (10000 +
// 3000 EUR), spends 36870 (inc 24000, s.r.o. 9000 + 2500 + 1100, travel
// 220, transfer fee 10 and FX 40) and burns 23570 net.
const fixtureToday = "2026-12-18"

var usdPer = map[string]fin.Dec{"USD": fin.One, "CZK": fin.MustDec("0.05"), "EUR": fin.MustDec("1.1")}

type fixtureBuilder struct {
	d     *fin.Dataset
	ents  map[string]string // entity → currency
	accts map[string]fin.Account
	n     int
}

func (b *fixtureBuilder) split(amount string, cat string, dims ...string) fin.Split {
	s := fin.Split{Amount: fin.MustDec(amount), Category: cat}
	if len(dims) > 0 {
		s.Dims = map[string]string{}
		for i := 0; i+1 < len(dims); i += 2 {
			s.Dims[dims[i]] = dims[i+1]
		}
	}
	return s
}

// txn adds a transaction; usd overrides the USD value (crypto).
func (b *fixtureBuilder) txn(id, account, date, cp string, usd *fin.Dec, splits ...fin.Split) fin.Txn {
	a := b.accts[account]
	var amount fin.Dec
	for _, s := range splits {
		amount += s.Amount
	}
	t := fin.Txn{ID: id, EntityID: a.EntityID, AccountID: account, Date: date, Amount: amount, Currency: a.Currency,
		CounterpartyID: cp, Splits: splits, Status: fin.TxnConfirmed, Description: id}
	if usd != nil {
		t.USDAmount = *usd
	} else {
		t.USDAmount = amount.Mul(usdPer[a.Currency])
	}
	ec := b.ents[a.EntityID]
	if ec == a.Currency {
		t.EntityAmount = amount
	} else {
		t.EntityAmount = t.USDAmount.Div(usdPer[ec])
	}
	t.FX = fin.FX{EntityRate: t.EntityAmount.Div(amount), USDRate: t.USDAmount.Div(amount), Source: fin.RateCNB, Date: date}
	b.d.Txns = append(b.d.Txns, t)
	return t
}

func (b *fixtureBuilder) pair(kind, out, in string, fee, fx string) {
	b.n++
	id := fmt.Sprintf("pair-%d", b.n)
	p := fin.Pair{ID: id, Kind: kind, Out: out, In: in}
	if kind == fin.PairIntercompany {
		p.Meaning = fin.ICService
	}
	if fee != "" {
		p.Fee = fin.MustDec(fee)
	}
	if fx != "" {
		p.FXDiff = fin.MustDec(fx)
	}
	b.d.Pairs = append(b.d.Pairs, p)
	for i := range b.d.Txns {
		if b.d.Txns[i].ID == out || b.d.Txns[i].ID == in {
			b.d.Txns[i].PairID = id
		}
	}
}

func (b *fixtureBuilder) invoice(id, cp, customer, issue, due, total string, lines ...fin.InvoiceLine) {
	b.d.Invoices = append(b.d.Invoices, fin.Invoice{ID: id, EntityID: "inc", Direction: fin.InvoiceIssued, Number: id,
		CounterpartyID: cp, CustomerID: customer, IssueDate: issue, DueDate: due, Currency: "USD", Total: fin.MustDec(total),
		Lines: lines, Status: fin.StatusOpen})
}

func (b *fixtureBuilder) alloc(txn, inv, amount string) {
	b.d.Allocations = append(b.d.Allocations, fin.Allocation{ID: "al-" + txn, TxnID: txn, InvoiceID: inv,
		Amount: fin.MustDec(amount), PaymentAmount: fin.MustDec(amount)})
}

func fixture() *fin.Dataset {
	d := &fin.Dataset{Settings: fin.Settings{ReportingCurrency: "USD", HistoryFrom: "2025-11", RunwayMonths: 3}}
	b := &fixtureBuilder{d: d, ents: map[string]string{"inc": "USD", "sro": "CZK", "osvc": "EUR"}, accts: map[string]fin.Account{}}
	d.Entities = []fin.Entity{
		{ID: "inc", Name: "Northwind Holdings Inc", Kind: fin.EntityCorporation, Country: "US", Currency: "USD", RateSource: fin.RateBank, Chart: "us", RegID: "12-3456789"},
		{ID: "sro", Name: "Example s.r.o.", Kind: fin.EntitySRO, Country: "CZ", Currency: "CZK", RateSource: fin.RateCNB, Chart: "cz", VATPayer: true, RegID: "12345678", VATID: "CZ12345678", DocThreshold: fin.D(1000)},
		{ID: "osvc", Name: "Jan Example", Kind: fin.EntitySoleProprietor, Country: "CZ", Currency: "EUR", RateSource: fin.RateECB},
	}
	d.Accounts = []fin.Account{
		{ID: "inc-bank", EntityID: "inc", Name: "Inc checking", Kind: fin.AccountBank, Currency: "USD", OpeningDate: "2025-11-01", Opening: fin.D(500000)},
		{ID: "inc-wallet", EntityID: "inc", Name: "Inc treasury wallet", Kind: fin.AccountWallet, Currency: "BTC", Network: "bitcoin", Holdings: true, OpeningDate: "2025-11-01"},
		{ID: "sro-czk", EntityID: "sro", Name: "s.r.o. CZK", Kind: fin.AccountBank, Currency: "CZK", IBAN: "CZ0000000000000000000001", OpeningDate: "2025-11-01", Opening: fin.D(1000000)},
		{ID: "sro-eur", EntityID: "sro", Name: "s.r.o. EUR", Kind: fin.AccountBank, Currency: "EUR", OpeningDate: "2025-11-01", Opening: fin.D(10000)},
		{ID: "sro-usd", EntityID: "sro", Name: "s.r.o. USD", Kind: fin.AccountProcessor, Currency: "USD", OpeningDate: "2025-11-01"},
		{ID: "osvc-bank", EntityID: "osvc", Name: "Sole proprietor EUR", Kind: fin.AccountBank, Currency: "EUR", OpeningDate: "2025-11-01", Opening: fin.D(5000)},
	}
	for _, a := range d.Accounts {
		b.accts[a.ID] = a
	}
	d.Rates = []fin.Rate{
		{Date: "2025-10-31", Base: "USD", Quote: "CZK", Rate: fin.D(20), Source: fin.RateCNB},
		{Date: "2025-10-31", Base: "EUR", Quote: "USD", Rate: fin.MustDec("1.1"), Source: fin.RateECB},
		{Date: "2025-10-31", Base: "EUR", Quote: "CZK", Rate: fin.D(22), Source: fin.RateCNB},
		{Date: "2026-06-10", Base: "BTC", Quote: "USD", Rate: fin.D(50000), Source: "manual"},
		{Date: "2026-09-10", Base: "BTC", Quote: "USD", Rate: fin.D(60000), Source: "manual"},
	}
	d.Categories = []fin.Category{
		{ID: "revenue", Name: "Revenue", Kind: fin.KindIncome, Order: 1},
		{ID: "rev-subscription", Name: "Subscriptions", Parent: "revenue", Order: 1},
		{ID: "rev-services", Name: "Services", Parent: "revenue", Order: 2},
		{ID: "cogs", Name: "Cost of revenue", Kind: fin.KindCOGS, Order: 2},
		{ID: "hosting", Name: "Hosting", Parent: "cogs"},
		{ID: "opex", Name: "Operating expenses", Kind: fin.KindExpense, Order: 3},
		{ID: "payroll", Name: "Payroll", Parent: "opex", Payroll: true, Order: 1},
		{ID: "contractors", Name: "Contractors", Parent: "opex", Payroll: true, Order: 2},
		{ID: "saas", Name: "SaaS tools", Parent: "opex", Order: 3},
		{ID: "rent", Name: "Rent", Parent: "opex", Order: 4},
		{ID: "travel", Name: "Travel", Parent: "opex", Order: 5},
		{ID: "bank-fees", Name: "Bank fees", Parent: "opex", Order: 6},
		{ID: "fx-loss", Name: "FX loss", Parent: "opex", Order: 7},
		{ID: "taxes", Name: "Taxes", Kind: fin.KindTax, Order: 4},
		{ID: "transfers", Name: "Transfers", Kind: fin.KindTransfer, CashClass: fin.CashInternal, Order: 5},
		{ID: "internal-transfer", Name: "Internal transfer", Parent: "transfers"},
		{ID: "fx-exchange", Name: "Currency exchange", Parent: "transfers"},
		{ID: "intercompany-service", Name: "Intercompany services", Parent: "transfers"},
		{ID: "financing", Name: "Financing", Kind: fin.KindFinance, CashClass: fin.CashFinancing, Order: 6},
		{ID: "intercompany-loan", Name: "Intercompany loan", Parent: "financing"},
		{ID: "assets", Name: "Assets", Kind: fin.KindAsset, CashClass: fin.CashInvesting, Order: 7},
		{ID: "crypto-purchase", Name: "Crypto", Parent: "assets"},
	}
	d.Dims = []fin.DimKind{
		{ID: fin.DimPerson, Name: "Person", Values: []fin.DimValue{
			{ID: "alice", Name: "Alice", TeamID: "eng"}, {ID: "bob", Name: "Bob", TeamID: "eng"}, {ID: "carol", Name: "Carol", TeamID: "sales"},
			{ID: "dave", Name: "Dave", TeamID: "eng"}, {ID: "erin", Name: "Erin", TeamID: "eng"}, {ID: "frank", Name: "Frank", TeamID: "eng"}}},
		{ID: fin.DimTeam, Name: "Team", Values: []fin.DimValue{{ID: "eng", Name: "Engineering"}, {ID: "sales", Name: "Sales"}}},
		{ID: fin.DimCustomer, Name: "Customer", Values: []fin.DimValue{
			{ID: "northwind", Name: "Northwind Traders", CRMCompanyID: "crm-101"}, {ID: "contoso", Name: "Contoso", CRMCompanyID: "crm-102"},
			{ID: "fabrikam", Name: "Fabrikam"}, {ID: "globex", Name: "Globex"}}},
		{ID: fin.DimStream, Name: "Stream", Values: []fin.DimValue{{ID: "subscription", Name: "Subscription"}, {ID: "services", Name: "Services"}}},
	}
	d.Counterparties = []fin.Counterparty{
		{ID: "cp-northwind", Name: "Northwind Traders Ltd", Dims: map[string]string{fin.DimCustomer: "northwind"}},
		{ID: "cp-fabrikam", Name: "Fabrikam Inc", Dims: map[string]string{fin.DimCustomer: "fabrikam"}, CRMCompanyID: "crm-103"},
		{ID: "cp-contoso", Name: "Contoso GmbH", Dims: map[string]string{fin.DimCustomer: "contoso"}, RegID: "87654321", VATID: "DE123456789"},
		{ID: "cp-globex", Name: "Globex Corp", Dims: map[string]string{fin.DimCustomer: "globex"}},
		{ID: "cp-intermediary", Name: "Example GmbH"},
		{ID: "cp-acme", Name: "Acme Design LLC", Is1099: true, RegID: "98-7654321"},
		{ID: "cp-landlord", Name: "Example Reality a.s.", RegID: "11223344", VATID: "CZ11223344"},
		{ID: "cp-cloud", Name: "Example Cloud"},
	}
	d.AccountMaps = []fin.AccountMap{{EntityID: "sro", Chart: "cz", Map: map[string]string{"opex": "548", "payroll": "521", "rent": "518", "cogs": "518", "transfers": "261"},
		Bank: map[string]string{"sro-czk": "221001", "sro-eur": "221002", "sro-usd": "221003"}}}

	months := fin.MonthList("2025-11", "2026-12")
	for _, m := range months {
		on := func(day string) (string, bool) { return m + "-" + day, m+"-"+day <= fixtureToday }
		// Inc.
		if dt, ok := on("01"); ok {
			if m == "2026-12" {
				b.txn("inc-pay-"+m, "inc-bank", dt, "", nil, b.split("-8000", "payroll", "person", "alice"))
			} else {
				b.txn("inc-pay-"+m, "inc-bank", dt, "", nil, b.split("-8000", "payroll", "person", "alice"), b.split("-7000", "payroll", "person", "bob"))
			}
			b.invoice("NW-"+m, "cp-northwind", "", dt, m+"-15", "10000",
				fin.InvoiceLine{Description: "Platform subscription", Amount: fin.D(10000), Category: "rev-subscription", Recurring: true,
					ServiceFrom: fin.MonthFirst(m), ServiceTo: fin.MonthLast(m), Dims: map[string]string{fin.DimStream: "subscription"}})
		}
		if dt, ok := on("05"); ok {
			b.txn("inc-host-"+m, "inc-bank", dt, "cp-cloud", nil, b.split("-500", "hosting", "customer", "northwind", "stream", "subscription"), b.split("-1500", "hosting", "stream", "subscription"))
		}
		if dt, ok := on("10"); ok {
			b.txn("inc-saas-"+m, "inc-bank", dt, "", nil, b.split("-600", "saas", "team", "eng"), b.split("-400", "saas", "team", "sales"))
		}
		if dt, ok := on("15"); ok && m != "2026-12" {
			b.txn("inc-nw-"+m, "inc-bank", dt, "cp-northwind", nil, b.split("10000", "rev-subscription", "customer", "northwind", "stream", "subscription"))
			b.alloc("inc-nw-"+m, "NW-"+m, "10000")
		}
		if dt, ok := on("20"); ok {
			b.txn("inc-ic-"+m, "inc-bank", dt, "", nil, b.split("-20000", "intercompany-service"))
			b.txn("sro-ic-"+m, "sro-usd", dt, "", nil, b.split("19990", "intercompany-service"))
			b.pair(fin.PairIntercompany, "inc-ic-"+m, "sro-ic-"+m, "10", "")
		}
		if dt, ok := on("22"); ok {
			b.txn("sro-xo-"+m, "sro-usd", dt, "", nil, b.split("-19990", "fx-exchange"))
			b.txn("sro-xi-"+m, "sro-czk", dt, "", nil, b.split("399000", "fx-exchange"))
			b.pair(fin.PairExchange, "sro-xo-"+m, "sro-xi-"+m, "", "40")
		}
		if dt, ok := on("25"); ok {
			b.txn("inc-chain-"+m, "inc-bank", dt, "cp-intermediary", nil, b.split("-6000", "contractors", "person", "erin", "team", "eng"))
			d.Chains = append(d.Chains, fin.Chain{ID: "chain-" + m, Name: "Contractors via Example GmbH", SourceTxns: []string{"inc-chain-" + m}, Intermediary: "cp-intermediary",
				Links: []fin.ChainLink{
					{PersonID: "erin", Amount: fin.D(3000), Currency: "USDT", USDAmount: fin.D(3000), Date: m + "-26", Evidence: []fin.Evidence{{Kind: fin.EvidenceTxHash, Value: "0xabc" + m}}},
					{PersonID: "frank", Amount: fin.D(2800), Currency: "USDT", USDAmount: fin.D(2800), Date: m + "-26"},
				}})
		}
		// s.r.o.
		if dt, ok := on("01"); ok {
			b.txn("sro-pay-"+m, "sro-czk", dt, "", nil, b.split("-100000", "payroll", "person", "dave"), b.split("-80000", "payroll", "person", "carol"))
		}
		if dt, ok := on("03"); ok {
			b.txn("sro-rent-"+m, "sro-czk", dt, "cp-landlord", nil, b.split("-50000", "rent"))
		}
		if dt, ok := on("12"); ok {
			t := b.txn("sro-host-"+m, "sro-eur", dt, "cp-cloud", nil, b.split("-1000", "hosting", "stream", "services"))
			if m == "2026-12" {
				d.Txns[len(d.Txns)-1].Status = fin.TxnSuggested
			}
			_ = t
		}
		// Sole proprietor.
		if dt, ok := on("08"); ok {
			b.txn("osvc-inc-"+m, "osvc-bank", dt, "cp-contoso", nil, b.split("3000", "rev-services", "customer", "contoso", "stream", "services"))
		}
		if dt, ok := on("18"); ok {
			b.txn("osvc-travel-"+m, "osvc-bank", dt, "", nil, b.split("-200", "travel"))
			if m == "2026-12" {
				d.Txns[len(d.Txns)-1].Status = fin.TxnSuggested
			}
		}
		// Statements: every account every month, except the s.r.o.'s EUR
		// account for 2026-11; December is not over.
		if m < "2026-12" {
			for _, a := range d.Accounts {
				if a.ID == "sro-eur" && m == "2026-11" {
					continue
				}
				d.Imports = append(d.Imports, fin.Import{ID: "imp-" + a.ID + "-" + m, AccountID: a.ID, EntityID: a.EntityID, Format: fin.FormatCAMT053,
					From: fin.MonthFirst(m), To: fin.MonthLast(m), Currency: a.Currency, Status: fin.ImportAccepted, At: fin.ShiftMonth(m, 1) + "-02T09:00:00Z"})
			}
		}
	}

	// One-offs.
	b.invoice("FAB-2026", "cp-fabrikam", "", "2026-01-05", "2026-01-20", "12000",
		fin.InvoiceLine{Description: "Annual support 2026", Amount: fin.D(12000), Category: "rev-subscription", Recurring: true,
			ServiceFrom: "2026-01-01", ServiceTo: "2026-12-31", Dims: map[string]string{fin.DimStream: "subscription"}})
	b.txn("inc-fab", "inc-bank", "2026-01-20", "cp-fabrikam", nil, b.split("12000", "rev-subscription", "stream", "subscription"))
	b.alloc("inc-fab", "FAB-2026", "12000")
	b.invoice("CON-1", "cp-contoso", "contoso", "2026-03-10", "2026-04-09", "20000",
		fin.InvoiceLine{Description: "Migration services", Amount: fin.D(20000), Category: "rev-services", Dims: map[string]string{fin.DimStream: "services"}})
	b.txn("inc-con", "inc-bank", "2026-04-20", "cp-contoso", nil, b.split("20000", "rev-services", "stream", "services"))
	b.alloc("inc-con", "CON-1", "20000")
	b.invoice("GLX-1", "cp-globex", "", "2026-08-01", "2026-08-31", "5000",
		fin.InvoiceLine{Description: "Workshop", Amount: fin.D(5000), Category: "rev-services", Dims: map[string]string{fin.DimStream: "services"}})
	d.Invoices = append(d.Invoices, fin.Invoice{ID: "CLOUD-12", EntityID: "inc", Direction: fin.InvoiceReceived, Number: "EC-2026-12",
		CounterpartyID: "cp-cloud", IssueDate: "2026-12-01", DueDate: "2026-12-31", Currency: "USD", Total: fin.D(2000), Status: fin.StatusOpen,
		Lines: []fin.InvoiceLine{{Description: "Cloud", Amount: fin.D(2000), Category: "hosting"}}})
	b.txn("inc-acme", "inc-bank", "2026-05-02", "cp-acme", nil, b.split("-2500", "contractors"))

	// Crypto: buy 0.2 BTC for 10000, sell 0.05 for 3000.
	usd := func(s string) *fin.Dec { v := fin.MustDec(s); return &v }
	b.txn("inc-btc-buy-out", "inc-bank", "2026-06-10", "", nil, b.split("-10000", "crypto-purchase"))
	buy := b.txn("inc-btc-buy-in", "inc-wallet", "2026-06-10", "", usd("10000"), b.split("0.2", "crypto-purchase"))
	b.pair(fin.PairCrypto, "inc-btc-buy-out", "inc-btc-buy-in", "", "")
	sell := b.txn("inc-btc-sell-out", "inc-wallet", "2026-09-10", "", usd("-3000"), b.split("-0.05", "crypto-purchase"))
	b.txn("inc-btc-sell-in", "inc-bank", "2026-09-10", "", nil, b.split("3000", "crypto-purchase"))
	b.pair(fin.PairCrypto, "inc-btc-sell-out", "inc-btc-sell-in", "", "")
	lots, err := fin.ApplyLots(nil, buy, 0)
	if err != nil {
		panic(err)
	}
	v1 := fin.Remeasure(lots, "inc-wallet", "BTC", "2026-06-30", fin.D(55000), nil)
	if lots, err = fin.ApplyLots(lots, sell, fin.D(60000)); err != nil {
		panic(err)
	}
	v2 := fin.Remeasure(lots, "inc-wallet", "BTC", "2026-09-30", fin.D(62000), []fin.Valuation{v1})
	d.Lots, d.Valuations = lots, []fin.Valuation{v1, v2}

	// An intercompany payment with no pair.
	b.txn("osvc-ic-2026-10", "osvc-bank", "2026-10-28", "", nil, b.split("-500", "intercompany-service"))

	// Budgets.
	inc := func(year string) []fin.BudgetLine {
		var ls []fin.BudgetLine
		for _, m := range fin.MonthList(year+"-01", year+"-12") {
			for cat, v := range map[string]int64{"payroll": -15000, "hosting": -2000, "saas": -1200, "contractors": -6000, "rev-subscription": 11000} {
				ls = append(ls, fin.BudgetLine{Category: cat, Month: m, Amount: fin.D(v)})
			}
		}
		return ls
	}
	var sroLines, revised []fin.BudgetLine
	for _, m := range fin.MonthList("2026-01", "2026-12") {
		sroLines = append(sroLines, fin.BudgetLine{Category: "rent", Month: m, Amount: fin.D(-50000)}, fin.BudgetLine{Category: "payroll", Month: m, Amount: fin.D(-180000)})
		revised = append(revised, fin.BudgetLine{Category: "payroll", Month: m, Amount: fin.D(-16000)})
	}
	d.Budgets = []fin.Budget{
		{ID: "inc-2026-approved", EntityID: "inc", Year: 2026, Name: "approved", Active: true, Lines: inc("2026")},
		{ID: "inc-2027-approved", EntityID: "inc", Year: 2027, Name: "approved", Active: true, Lines: inc("2027")},
		{ID: "inc-2026-revised", EntityID: "inc", Year: 2026, Name: "revised", Lines: revised},
		{ID: "sro-2026-approved", EntityID: "sro", Year: 2026, Name: "approved", Active: true, Lines: sroLines},
	}
	d.Contracts = []fin.Contract{
		{ID: "k-nw", EntityID: "inc", CustomerID: "northwind", Name: "Northwind subscription", Currency: "USD", MonthlyValue: fin.D(10000),
			Start: "2025-11-01", Billing: "monthly", PaymentDays: 14, Probability: fin.One, CRMCompanyID: "crm-101"},
		{ID: "k-globex", EntityID: "inc", CustomerID: "globex", Name: "Globex subscription (deal)", Currency: "USD", MonthlyValue: fin.D(4000),
			Start: "2027-01-01", Billing: "monthly", PaymentDays: 15, Probability: fin.MustDec("0.5"), CRMDealID: "deal-7"},
	}
	rec := func(id, entity, cat, person, amount, cur string, day int) fin.Recurring {
		r := fin.Recurring{ID: id, EntityID: entity, Name: id, Category: cat, Amount: fin.MustDec(amount), Currency: cur, Every: "month", Day: day, Start: "2025-11-01"}
		if person != "" {
			r.Dims = map[string]string{fin.DimPerson: person}
		}
		return r
	}
	d.Recurring = []fin.Recurring{
		rec("r-alice", "inc", "payroll", "alice", "-8000", "USD", 1),
		rec("r-bob", "inc", "payroll", "bob", "-7000", "USD", 1),
		rec("r-erin", "inc", "contractors", "erin", "-3000", "USD", 25),
		rec("r-dave", "sro", "payroll", "dave", "-100000", "CZK", 1),
		rec("r-carol", "sro", "payroll", "carol", "-80000", "CZK", 1),
		rec("r-rent", "sro", "rent", "", "-50000", "CZK", 3),
	}
	for _, m := range fin.MonthList("2025-11", "2026-10") {
		d.Closes = append(d.Closes, fin.Close{EntityID: "inc", Month: m, By: "owner", At: fin.ShiftMonth(m, 1) + "-05T10:00:00Z"})
	}
	for _, m := range fin.MonthList("2025-11", "2026-09") {
		d.Closes = append(d.Closes, fin.Close{EntityID: "sro", Month: m, By: "owner", At: fin.ShiftMonth(m, 1) + "-05T10:00:00Z"})
	}
	return d
}
