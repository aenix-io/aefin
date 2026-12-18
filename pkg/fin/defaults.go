package fin

// Ids of the default categories the rules in this package refer to.
const (
	CatInternalTransfer = "internal-transfer"
	CatFXExchange       = "fx-exchange"
	// Every intercompany category id starts with "intercompany".
	CatIntercompany        = "intercompany-service" // transfer kind: the consolidated view eliminates it
	CatIntercompanyLoan    = "intercompany-loan"
	CatIntercompanyCapital = "intercompany-capital"
	CatPayroll             = "payroll"
	CatCryptoPurchase      = "crypto-purchase"
	CatLoansIn             = "loans-in"
	CatLoansOut            = "loans-out"
	CatEquity              = "equity"
	CatInterest            = "interest"
	CatServices            = "services"
	CatContractors         = "contractors"
	CatBankFees            = "bank-fees"
	CatFXLoss              = "fx-loss"
)

// DefaultCategories is the management category tree a new group starts
// with: a small open-source infrastructure company that sells
// subscriptions, support and services. Top-level nodes carry the kind;
// children inherit it and set their own cash class and payroll flag.
func DefaultCategories() []Category {
	type c = Category
	op, inv, fin, in := CashOperating, CashInvesting, CashFinancing, CashInternal
	cats := []Category{
		c{ID: "income", Name: "Income", Kind: KindIncome, CashClass: op},
		c{ID: "subscriptions", Name: "Subscriptions and support", Parent: "income", Kind: KindIncome, CashClass: op},
		c{ID: CatServices, Name: "Services", Parent: "income", Kind: KindIncome, CashClass: op},
		c{ID: "grants", Name: "Grants", Parent: "income", Kind: KindIncome, CashClass: op},
		c{ID: "other-income", Name: "Other income", Parent: "income", Kind: KindIncome, CashClass: op},

		c{ID: "cogs", Name: "Cost of revenue", Kind: KindCOGS, CashClass: op},
		c{ID: "customer-hosting", Name: "Hosting for customers", Parent: "cogs", Kind: KindCOGS, CashClass: op},
		c{ID: "support-engineering", Name: "Support engineering", Parent: "cogs", Kind: KindCOGS, CashClass: op, Payroll: true},

		c{ID: "expenses", Name: "Operating expenses", Kind: KindExpense, CashClass: op},
		c{ID: CatPayroll, Name: "Payroll", Parent: "expenses", Kind: KindExpense, CashClass: op, Payroll: true},
		c{ID: "payroll-salaries", Name: "Salaries", Parent: CatPayroll, Kind: KindExpense, CashClass: op, Payroll: true},
		c{ID: "payroll-taxes", Name: "Payroll taxes and social security", Parent: CatPayroll, Kind: KindExpense, CashClass: op, Payroll: true},
		c{ID: "payroll-benefits", Name: "Benefits", Parent: CatPayroll, Kind: KindExpense, CashClass: op, Payroll: true},
		c{ID: CatContractors, Name: "Contractors", Parent: "expenses", Kind: KindExpense, CashClass: op, Payroll: true},
		c{ID: "infrastructure", Name: "Infrastructure and hosting", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "saas", Name: "SaaS and tools", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "marketing", Name: "Marketing and events", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "travel", Name: "Travel", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "legal-accounting", Name: "Legal and accounting", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "office", Name: "Office", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "insurance", Name: "Insurance", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: CatBankFees, Name: "Bank fees", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: CatFXLoss, Name: "FX loss", Parent: "expenses", Kind: KindExpense, CashClass: op},
		c{ID: "other-expenses", Name: "Other expenses", Parent: "expenses", Kind: KindExpense, CashClass: op},

		c{ID: "tax", Name: "Taxes", Kind: KindTax, CashClass: op},
		c{ID: "corporate-tax", Name: "Corporate income tax", Parent: "tax", Kind: KindTax, CashClass: op},
		c{ID: "vat", Name: "VAT", Parent: "tax", Kind: KindTax, CashClass: op},

		c{ID: "finance", Name: "Financing", Kind: KindFinance, CashClass: fin},
		c{ID: CatLoansIn, Name: "Loans received", Parent: "finance", Kind: KindFinance, CashClass: fin},
		c{ID: CatLoansOut, Name: "Loans given", Parent: "finance", Kind: KindFinance, CashClass: inv},
		c{ID: CatEquity, Name: "Equity", Parent: "finance", Kind: KindFinance, CashClass: fin},
		c{ID: CatInterest, Name: "Interest", Parent: "finance", Kind: KindFinance, CashClass: op},
		c{ID: CatIntercompanyLoan, Name: "Intercompany loans", Parent: "finance", Kind: KindFinance, CashClass: fin},
		c{ID: CatIntercompanyCapital, Name: "Intercompany capital", Parent: "finance", Kind: KindFinance, CashClass: fin},

		c{ID: "transfers", Name: "Transfers", Kind: KindTransfer, CashClass: in},
		c{ID: CatInternalTransfer, Name: "Internal transfer", Parent: "transfers", Kind: KindTransfer, CashClass: in},
		c{ID: CatFXExchange, Name: "FX exchange", Parent: "transfers", Kind: KindTransfer, CashClass: in},
		c{ID: CatIntercompany, Name: "Intercompany services", Parent: "transfers", Kind: KindTransfer, CashClass: in},

		c{ID: "assets", Name: "Assets", Kind: KindAsset, CashClass: inv},
		c{ID: CatCryptoPurchase, Name: "Crypto purchase", Parent: "assets", Kind: KindAsset, CashClass: inv},
		c{ID: "equipment", Name: "Equipment", Parent: "assets", Kind: KindAsset, CashClass: inv},
	}
	for i := range cats {
		cats[i].Order = i + 1
	}
	return cats
}

// DefaultDims is the dimensions a new group starts with. Streams and cost
// types have fixed values; the others are filled as work goes.
func DefaultDims() []DimKind {
	return []DimKind{
		{ID: DimPerson, Name: "Person", Values: []DimValue{}},
		{ID: DimTeam, Name: "Team", Values: []DimValue{}},
		{ID: DimCustomer, Name: "Customer", Values: []DimValue{}},
		{ID: DimProject, Name: "Project", Values: []DimValue{}},
		{ID: DimDeal, Name: "Deal", Values: []DimValue{}},
		{ID: DimStream, Name: "Revenue stream", Values: []DimValue{
			{ID: "subscription", Name: "Subscription and support"},
			{ID: "services", Name: "Services"},
			{ID: "other", Name: "Other"},
		}},
		{ID: DimCostType, Name: "Cost type", Values: []DimValue{
			{ID: "cogs", Name: "Cost of revenue"},
			{ID: "opex", Name: "Operating expense"},
		}},
	}
}

// Accounting charts the default maps know.
const (
	ChartCZ = "cz"
	ChartUS = "us"
)

var czLedger = []LedgerAccount{
	{"221", "Bankovní účty"}, {"261", "Peníze na cestě"},
	{"311", "Pohledávky z obchodních vztahů"}, {"321", "Závazky z obchodních vztahů"},
	{"331", "Zaměstnanci"}, {"336", "Zúčtování s institucemi sociálního a zdravotního pojištění"},
	{"341", "Daň z příjmů"}, {"342", "Ostatní přímé daně"}, {"343", "Daň z přidané hodnoty"},
	{"365", "Ostatní závazky"}, {"366", "Závazky ke společníkům"},
	{"022", "Hmotné movité věci"}, {"068", "Zápůjčky a úvěry - ovládaná nebo ovládající osoba"},
	{"251", "Majetkové cenné papíry k obchodování"}, {"411", "Základní kapitál"},
	{"461", "Závazky k úvěrovým institucím"},
	{"501", "Spotřeba materiálu"}, {"512", "Cestovné"}, {"518", "Ostatní služby"},
	{"521", "Mzdové náklady"}, {"524", "Zákonné sociální a zdravotní pojištění"}, {"527", "Zákonné sociální náklady"},
	{"538", "Ostatní daně a poplatky"}, {"545", "Ostatní pokuty a penále"},
	{"548", "Ostatní provozní náklady"}, {"549", "Manka a škody z provozní činnosti"},
	{"562", "Úroky"}, {"563", "Kurzové ztráty"}, {"568", "Ostatní finanční náklady"},
	{"591", "Daň z příjmů - splatná"},
	{"602", "Tržby z prodeje služeb"}, {"604", "Tržby za zboží"},
	{"644", "Úroky"}, {"648", "Ostatní provozní výnosy"}, {"663", "Kurzové zisky"}, {"668", "Ostatní finanční výnosy"},
}

var usLedger = []LedgerAccount{
	{"1000", "Cash"}, {"1050", "Transfers in transit"}, {"1100", "Accounts receivable"},
	{"1300", "Loans to related parties"}, {"1400", "Digital assets"}, {"1500", "Equipment"},
	{"2000", "Accounts payable"}, {"2100", "Payroll liabilities"}, {"2200", "Sales tax payable"},
	{"2300", "Income tax payable"}, {"2500", "Loans payable"}, {"2600", "Due to related parties"},
	{"3000", "Equity"},
	{"4000", "Revenue"}, {"4100", "Services revenue"}, {"4200", "Grant income"},
	{"5000", "Cost of revenue"},
	{"6000", "Payroll"}, {"6050", "Payroll taxes"}, {"6060", "Employee benefits"}, {"6100", "Contractors"}, {"6200", "Software"},
	{"6300", "Hosting"}, {"6400", "Marketing"}, {"6500", "Travel"}, {"6600", "Professional fees"},
	{"6700", "Bank fees"}, {"6800", "Office"}, {"6850", "Insurance"}, {"6900", "Other expenses"},
	{"7000", "Other income"}, {"7100", "FX gain/loss"}, {"7200", "Interest"}, {"7500", "Income tax expense"},
}

var czMap = map[string]string{
	"income": "602", "subscriptions": "602", CatServices: "602", "grants": "648", "other-income": "648",
	"cogs": "518", "customer-hosting": "518", "support-engineering": "521",
	"expenses": "548", CatPayroll: "521", "payroll-salaries": "521", "payroll-benefits": "527", CatContractors: "518", "infrastructure": "518", "saas": "518",
	"marketing": "518", "travel": "512", "legal-accounting": "518", "office": "501", "insurance": "548",
	CatBankFees: "568", CatFXLoss: "563", "other-expenses": "548",
	"tax": "538", "corporate-tax": "591", "vat": "343", "payroll-taxes": "524",
	"finance": "461", CatLoansIn: "461", CatLoansOut: "068", CatEquity: "411", CatInterest: "562",
	"transfers": "261", CatInternalTransfer: "261", CatFXExchange: "261", CatIntercompany: "365", CatIntercompanyLoan: "068", CatIntercompanyCapital: "411",
	"assets": "022", CatCryptoPurchase: "251", "equipment": "022",
}

var usMap = map[string]string{
	"income": "4000", "subscriptions": "4000", CatServices: "4100", "grants": "4200", "other-income": "7000",
	"cogs": "5000", "customer-hosting": "5000", "support-engineering": "5000",
	"expenses": "6900", CatPayroll: "6000", "payroll-salaries": "6000", "payroll-benefits": "6060", CatContractors: "6100", "infrastructure": "6300", "saas": "6200",
	"marketing": "6400", "travel": "6500", "legal-accounting": "6600", "office": "6800", "insurance": "6850",
	CatBankFees: "6700", CatFXLoss: "7100", "other-expenses": "6900",
	"tax": "7500", "corporate-tax": "7500", "vat": "2200", "payroll-taxes": "6050",
	"finance": "2500", CatLoansIn: "2500", CatLoansOut: "1300", CatEquity: "3000", CatInterest: "7200",
	"transfers": "1050", CatInternalTransfer: "1050", CatFXExchange: "1050", CatIntercompany: "2600", CatIntercompanyLoan: "1300", CatIntercompanyCapital: "3000",
	"assets": "1500", CatCryptoPurchase: "1400", "equipment": "1500",
}

// DefaultAccountMap maps every category of cats to the entity's chart:
// the Czech chart of accounts for "cz", a US small-company chart for "us".
// A category the defaults do not know (one added later) takes the account
// of its nearest known parent, else the catch-all of its kind. An entity
// with no chart gets an empty map.
func DefaultAccountMap(entity Entity, cats []Category) AccountMap {
	m := AccountMap{EntityID: entity.ID, Chart: entity.Chart, Map: map[string]string{}}
	var known map[string]string
	var byKind map[string]string
	switch entity.Chart {
	case ChartCZ:
		m.Accounts = append([]LedgerAccount(nil), czLedger...)
		known = czMap
		byKind = map[string]string{KindIncome: "602", KindCOGS: "518", KindExpense: "548", KindTax: "538",
			KindTransfer: "261", KindFinance: "461", KindAsset: "022", KindOther: "548"}
		m.Bank = map[string]string{"": "221"}
	case ChartUS:
		m.Accounts = append([]LedgerAccount(nil), usLedger...)
		known = usMap
		byKind = map[string]string{KindIncome: "4000", KindCOGS: "5000", KindExpense: "6900", KindTax: "7500",
			KindTransfer: "1050", KindFinance: "2500", KindAsset: "1500", KindOther: "6900"}
		m.Bank = map[string]string{"": "1000"}
	default:
		return m
	}
	idx := Index(cats, func(c Category) string { return c.ID })
	for _, c := range cats {
		id := c.ID
		code := ""
		for range 32 {
			if k, ok := known[id]; ok {
				code = k
				break
			}
			i, ok := idx[id]
			if !ok || cats[i].Parent == "" {
				break
			}
			id = cats[i].Parent
		}
		if code == "" {
			code = byKind[CategoryKind(cats, c.ID)]
		}
		if code == "" {
			code = byKind[KindOther]
		}
		m.Map[c.ID] = code
	}
	return m
}
