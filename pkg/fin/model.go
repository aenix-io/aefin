package fin

// The records of the finance repository. Every record is one YAML file
// (layout in internal/store); dates are "YYYY-MM-DD" strings in the
// entity's calendar, months "YYYY-MM". Amounts are signed: money in is
// positive, money out is negative, on every level (transaction, split,
// chain link, budget line of an expense is negative too).

// Entity kinds.
const (
	EntityCorporation    = "corporation"
	EntitySRO            = "sro"
	EntitySoleProprietor = "sole_proprietor"
	EntityOther          = "other"
)

// Rate sources.
const (
	RateCNB    = "cnb"    // Czech National Bank daily fixing
	RateECB    = "ecb"    // European Central Bank reference rates
	RateBank   = "bank"   // the rate the bank applied, from the statement
	RateManual = "manual" // typed in by a person
	RateSame   = "same"   // no conversion: the currencies are equal
)

// Entity is a legal entity of the group.
type Entity struct {
	ID       string `yaml:"id" json:"id"`
	Name     string `yaml:"name" json:"name"`
	Kind     string `yaml:"kind" json:"kind"`
	Country  string `yaml:"country" json:"country"`   // ISO 3166-1 alpha-2
	Currency string `yaml:"currency" json:"currency"` // functional currency
	// RateSource is where conversions into the entity's currency come
	// from: cnb for a Czech company, bank or ecb for the others.
	RateSource string `yaml:"rate_source" json:"rate_source"`
	// Chart is the accounting chart the accountant export maps to:
	// "cz" (Czech směrná účtová osnova), "us" (US GAAP), "" none.
	Chart    string `yaml:"chart,omitempty" json:"chart"`
	VATPayer bool   `yaml:"vat_payer,omitempty" json:"vat_payer"`
	RegID    string `yaml:"reg_id,omitempty" json:"reg_id"` // IČO, EIN
	VATID    string `yaml:"vat_id,omitempty" json:"vat_id"` // DIČ
	// TaxRegime is the sole proprietor's regime per year: "actual",
	// "flat_rate_expenses" or "lump_sum".
	TaxRegime map[string]string `yaml:"tax_regime,omitempty" json:"tax_regime,omitempty"`
	// DocThreshold flags expenses at or above it (in the entity's
	// currency) that have no document.
	DocThreshold Dec `yaml:"doc_threshold,omitempty" json:"doc_threshold"`
	// HistoryFrom is the first month aefin holds ("2026-01").
	HistoryFrom string `yaml:"history_from,omitempty" json:"history_from"`
	Archived    bool   `yaml:"archived,omitempty" json:"archived"`
}

// Account kinds.
const (
	AccountBank      = "bank"
	AccountCard      = "card"
	AccountProcessor = "processor" // Wise, Stripe, PayPal, Revolut Business...
	AccountWallet    = "wallet"    // a crypto wallet the company owns
	AccountCash      = "cash"
)

// Account is a place money sits: a bank account, a card, a payment
// service, a crypto wallet or a till. A wallet is an account like any
// other; its currency is the token.
type Account struct {
	ID       string `yaml:"id" json:"id"`
	EntityID string `yaml:"entity" json:"entity"`
	Name     string `yaml:"name" json:"name"`
	Kind     string `yaml:"kind" json:"kind"`
	Currency string `yaml:"currency" json:"currency"`
	Bank     string `yaml:"bank,omitempty" json:"bank"`
	IBAN     string `yaml:"iban,omitempty" json:"iban"`
	Number   string `yaml:"number,omitempty" json:"number"` // local account number ("2801234567/2010")
	BIC      string `yaml:"bic,omitempty" json:"bic"`
	// Wallet fields.
	Network string `yaml:"network,omitempty" json:"network"`
	Address string `yaml:"address,omitempty" json:"address"`
	// Holdings: the wallet keeps crypto on the balance sheet, so its
	// purchases become lots and are remeasured at fair value each period
	// end. A pass-through wallet (stablecoins paid straight out) is false.
	Holdings bool `yaml:"holdings,omitempty" json:"holdings"`
	// Opening is the balance at the start of OpeningDate, before the first
	// imported movement.
	OpeningDate string `yaml:"opening_date,omitempty" json:"opening_date"`
	Opening     Dec    `yaml:"opening,omitempty" json:"opening"`
	Archived    bool   `yaml:"archived,omitempty" json:"archived"`
}

// Import formats.
const (
	FormatCAMT053 = "camt053"
	FormatFio     = "fio"
	FormatWise    = "wise"
	FormatGPC     = "gpc" // ABO/GPC, Czech banks
	FormatMT940   = "mt940"
	FormatOFX     = "ofx"
	FormatCSV     = "csv" // generic CSV with a column mapping
	FormatPDF     = "pdf" // rows extracted by Claude over MCP
	FormatManual  = "manual"
	FormatISDOC   = "isdoc" // an ISDOC invoice (XML, .isdocx, or embedded in a PDF)
)

// Import statuses.
const (
	ImportAccepted = "accepted"
	ImportRejected = "rejected"
)

// Import is one uploaded statement and what became of it. A rejected
// import keeps its reason and adds no transactions.
type Import struct {
	ID        string `yaml:"id" json:"id"`
	AccountID string `yaml:"account" json:"account"`
	EntityID  string `yaml:"entity" json:"entity"`
	Format    string `yaml:"format" json:"format"`
	Parser    string `yaml:"parser" json:"parser"` // parser name and version, "camt053/1"
	FileName  string `yaml:"file_name,omitempty" json:"file_name"`
	FileSHA   string `yaml:"file_sha,omitempty" json:"file_sha"` // the file in the blob store
	DocID     string `yaml:"doc,omitempty" json:"doc"`
	From      string `yaml:"from" json:"from"`
	To        string `yaml:"to" json:"to"`
	Currency  string `yaml:"currency" json:"currency"`
	// Balances: Opening + Movements must equal Closing, or the import is
	// rejected. HasBalances is false only for formats that carry none
	// (a plain CSV): then the account's running balance is checked
	// instead at the month close.
	HasBalances bool   `yaml:"has_balances" json:"has_balances"`
	Opening     Dec    `yaml:"opening" json:"opening"`
	Closing     Dec    `yaml:"closing" json:"closing"`
	Movements   Dec    `yaml:"movements" json:"movements"`
	Status      string `yaml:"status" json:"status"`
	Problem     string `yaml:"problem,omitempty" json:"problem"`
	Rows        int    `yaml:"rows" json:"rows"`
	Added       int    `yaml:"added" json:"added"`
	Duplicates  int    `yaml:"duplicates" json:"duplicates"`
	By          string `yaml:"by" json:"by"`
	At          string `yaml:"at" json:"at"` // RFC 3339
}

// Transaction statuses.
const (
	TxnNew       = "new"       // no suggestion yet
	TxnSuggested = "suggested" // a suggestion waits for the owner
	TxnConfirmed = "confirmed" // the owner confirmed the splits
)

// Suggestion sources.
const (
	SourceRule     = "rule"
	SourceHistory  = "history"  // a similar past transaction
	SourceTemplate = "template" // a split template
	SourceClaude   = "claude"   // proposed over MCP
	SourcePair     = "pair"     // a transfer pair
	SourceInvoice  = "invoice"  // matched to an invoice
)

// FX records how a transaction was converted: the rates from the payment
// currency into the entity's currency and into USD, their source and day.
type FX struct {
	EntityRate Dec    `yaml:"entity_rate" json:"entity_rate"` // entity currency per 1 payment currency
	USDRate    Dec    `yaml:"usd_rate" json:"usd_rate"`       // USD per 1 payment currency
	Source     string `yaml:"source" json:"source"`
	Date       string `yaml:"date" json:"date"`
}

// Txn is one line of a bank statement (or a manual entry). Every amount is
// kept three times: in the payment currency, in the entity's currency and
// in USD, with the rate, its source and date, so that a corrected rate
// recomputes every report rather than being patched by hand.
type Txn struct {
	ID        string `yaml:"id" json:"id"`
	EntityID  string `yaml:"entity" json:"entity"`
	AccountID string `yaml:"account" json:"account"`
	ImportID  string `yaml:"import,omitempty" json:"import"`
	Date      string `yaml:"date" json:"date"`
	ValueDate string `yaml:"value_date,omitempty" json:"value_date"`
	Amount    Dec    `yaml:"amount" json:"amount"` // in Currency, signed
	Currency  string `yaml:"currency" json:"currency"`
	// The instructed amount when the bank converted (a card payment in
	// EUR from a CZK account): OrigAmount OrigCurrency.
	OrigAmount   Dec    `yaml:"orig_amount,omitempty" json:"orig_amount"`
	OrigCurrency string `yaml:"orig_currency,omitempty" json:"orig_currency"`
	EntityAmount Dec    `yaml:"entity_amount" json:"entity_amount"`
	USDAmount    Dec    `yaml:"usd_amount" json:"usd_amount"`
	FX           FX     `yaml:"fx" json:"fx"`
	// Identity, for dedupe: BankID, then Reference, then Fingerprint.
	BankID      string `yaml:"bank_id,omitempty" json:"bank_id"`
	Reference   string `yaml:"reference,omitempty" json:"reference"`
	Fingerprint string `yaml:"fingerprint" json:"fingerprint"`
	// Czech payment symbols.
	VS string `yaml:"vs,omitempty" json:"vs"`
	KS string `yaml:"ks,omitempty" json:"ks"`
	SS string `yaml:"ss,omitempty" json:"ss"`
	// The other side as the bank names it, and its account.
	Counterparty        string `yaml:"counterparty,omitempty" json:"counterparty"`
	CounterpartyAccount string `yaml:"counterparty_account,omitempty" json:"counterparty_account"`
	// CounterpartyID links the Counterparty record once known.
	CounterpartyID string `yaml:"counterparty_id,omitempty" json:"counterparty_id"`
	Description    string `yaml:"description,omitempty" json:"description"`
	// TxHash is the blockchain transaction of a wallet movement.
	TxHash string            `yaml:"tx_hash,omitempty" json:"tx_hash"`
	Raw    map[string]string `yaml:"raw,omitempty" json:"raw,omitempty"`
	// Splits divide Amount; their amounts sum to it exactly. A transaction
	// that is not split has one split of the whole amount.
	Splits     []Split     `yaml:"splits" json:"splits"`
	Status     string      `yaml:"status" json:"status"`
	Suggestion *Suggestion `yaml:"suggestion,omitempty" json:"suggestion,omitempty"`
	PairID     string      `yaml:"pair,omitempty" json:"pair"`
	ChainID    string      `yaml:"chain,omitempty" json:"chain"`
	DocIDs     []string    `yaml:"docs,omitempty" json:"docs"`
	Note       string      `yaml:"note,omitempty" json:"note"`
	// Adjustment marks a line added after the month closed; Reason says why.
	Adjustment  bool   `yaml:"adjustment,omitempty" json:"adjustment"`
	Reason      string `yaml:"reason,omitempty" json:"reason"`
	ConfirmedBy string `yaml:"confirmed_by,omitempty" json:"confirmed_by"`
	ConfirmedAt string `yaml:"confirmed_at,omitempty" json:"confirmed_at"`
	Version     string `yaml:"-" json:"version"`
}

// Cash-flow classes of a split.
const (
	CashOperating = "operating"
	CashInvesting = "investing"
	CashFinancing = "financing"
	CashInternal  = "internal" // transfers between own accounts and FX exchanges
)

// Split is a part of a transaction with its own category, dimensions and
// amount. Share, when set (0..1), is how the amount was derived; Amount is
// what counts.
type Split struct {
	Amount   Dec    `yaml:"amount" json:"amount"`
	Share    Dec    `yaml:"share,omitempty" json:"share"`
	Category string `yaml:"category,omitempty" json:"category"`
	// Dims: dimension kind → value id: person, team, customer, project,
	// deal, stream (revenue stream), cost_type (cogs|opex), and any kind
	// added later.
	Dims      map[string]string `yaml:"dims,omitempty" json:"dims"`
	CashClass string            `yaml:"cash_class,omitempty" json:"cash_class"`
	// Account overrides the accounting account the mapping gives.
	Account string `yaml:"account,omitempty" json:"account"`
	VAT     *VAT   `yaml:"vat,omitempty" json:"vat,omitempty"`
	// The period the cost or income belongs to, for the accrual view
	// (an annual licence paid in January spreads over the year).
	ServiceFrom string `yaml:"service_from,omitempty" json:"service_from"`
	ServiceTo   string `yaml:"service_to,omitempty" json:"service_to"`
	Memo        string `yaml:"memo,omitempty" json:"memo"`
}

// VAT is the Czech tax data of a split.
type VAT struct {
	Rate          Dec    `yaml:"rate" json:"rate"` // 0.21
	Amount        Dec    `yaml:"amount" json:"amount"`
	ReverseCharge bool   `yaml:"reverse_charge,omitempty" json:"reverse_charge"`
	TaxDate       string `yaml:"tax_date,omitempty" json:"tax_date"` // DUZP
}

// Suggestion is where a proposed categorisation came from and how sure it
// is.
type Suggestion struct {
	Source     string  `yaml:"source" json:"source"`
	RuleID     string  `yaml:"rule,omitempty" json:"rule"`
	FromTxn    string  `yaml:"from_txn,omitempty" json:"from_txn"`
	TemplateID string  `yaml:"template,omitempty" json:"template"`
	Confidence float64 `yaml:"confidence" json:"confidence"` // 0..1
	By         string  `yaml:"by,omitempty" json:"by"`
	Why        string  `yaml:"why,omitempty" json:"why"`
}

// Counterparty is someone the group pays or is paid by.
type Counterparty struct {
	ID       string   `yaml:"id" json:"id"`
	Name     string   `yaml:"name" json:"name"`
	Aliases  []string `yaml:"aliases,omitempty" json:"aliases"`   // names banks write
	Accounts []string `yaml:"accounts,omitempty" json:"accounts"` // IBANs and numbers
	RegID    string   `yaml:"reg_id,omitempty" json:"reg_id"`     // IČO
	VATID    string   `yaml:"vat_id,omitempty" json:"vat_id"`     // DIČ
	Country  string   `yaml:"country,omitempty" json:"country"`
	// Default categorisation of its payments.
	Category string            `yaml:"category,omitempty" json:"category"`
	Dims     map[string]string `yaml:"dims,omitempty" json:"dims"`
	// US tax forms: a 1099 contractor, a W-8BEN on file.
	Is1099  bool `yaml:"is_1099,omitempty" json:"is_1099"`
	W8BEN   bool `yaml:"w8ben,omitempty" json:"w8ben"`
	Related bool `yaml:"related,omitempty" json:"related"` // a related party
	// Links to aemarket's CRM and to a person dimension value.
	CRMCompanyID string `yaml:"crm_company,omitempty" json:"crm_company"`
	PersonID     string `yaml:"person,omitempty" json:"person"`
	Note         string `yaml:"note,omitempty" json:"note"`
	Version      string `yaml:"-" json:"version"`
}

// Invoice directions and statuses. The status is derived from the
// allocations and dates, never typed in, except draft, issued and written
// off.
const (
	InvoiceIssued   = "issued"   // we bill a customer
	InvoiceReceived = "received" // a supplier bills us

	StatusDraft      = "draft"
	StatusOpen       = "open"
	StatusPartial    = "partial"
	StatusPaid       = "paid"
	StatusOverdue    = "overdue"
	StatusWrittenOff = "written_off"
)

// Invoice is an issued or received invoice, uploaded as a PDF (parsed by
// Claude) or an ISDOC file (parsed in code).
type Invoice struct {
	ID             string        `yaml:"id" json:"id"`
	EntityID       string        `yaml:"entity" json:"entity"`
	Direction      string        `yaml:"direction" json:"direction"`
	Number         string        `yaml:"number" json:"number"`
	CounterpartyID string        `yaml:"counterparty" json:"counterparty"`
	CustomerID     string        `yaml:"customer,omitempty" json:"customer"` // the customer dimension value
	IssueDate      string        `yaml:"issue_date" json:"issue_date"`
	DueDate        string        `yaml:"due_date" json:"due_date"`
	TaxDate        string        `yaml:"tax_date,omitempty" json:"tax_date"`
	Currency       string        `yaml:"currency" json:"currency"`
	Total          Dec           `yaml:"total" json:"total"` // positive, with VAT
	VATTotal       Dec           `yaml:"vat_total,omitempty" json:"vat_total"`
	VS             string        `yaml:"vs,omitempty" json:"vs"`
	Lines          []InvoiceLine `yaml:"lines" json:"lines"`
	// Status is draft, open or written_off as set; Derive* computes the rest.
	Status  string `yaml:"status" json:"status"`
	DocID   string `yaml:"doc,omitempty" json:"doc"`
	Source  string `yaml:"source,omitempty" json:"source"` // isdoc, pdf, manual
	Note    string `yaml:"note,omitempty" json:"note"`
	By      string `yaml:"by,omitempty" json:"by"`
	At      string `yaml:"at,omitempty" json:"at"`
	Version string `yaml:"-" json:"version"`
	// Inputs of a write, never stored. CounterpartyName names the other
	// side when its id is not known: aefin finds the counterparty by
	// name or creates it. Recurring marks every line recurring (the
	// whole invoice is a subscription).
	CounterpartyName string `yaml:"-" json:"counterparty_name,omitempty"`
	Recurring        bool   `yaml:"-" json:"recurring,omitempty"`
}

// InvoiceLine is a line of an invoice. ServiceFrom..ServiceTo spreads the
// revenue for the accrual view; Recurring puts it into MRR and ARR.
type InvoiceLine struct {
	Description string            `yaml:"description" json:"description"`
	Amount      Dec               `yaml:"amount" json:"amount"` // without VAT
	VATRate     Dec               `yaml:"vat_rate,omitempty" json:"vat_rate"`
	VAT         Dec               `yaml:"vat,omitempty" json:"vat"`
	Category    string            `yaml:"category,omitempty" json:"category"`
	Dims        map[string]string `yaml:"dims,omitempty" json:"dims"`
	ServiceFrom string            `yaml:"service_from,omitempty" json:"service_from"`
	ServiceTo   string            `yaml:"service_to,omitempty" json:"service_to"`
	Recurring   bool              `yaml:"recurring,omitempty" json:"recurring"`
}

// Allocation links a payment to an invoice, many to many: one payment may
// settle several invoices and one invoice may be paid in parts. Amount is
// in the invoice currency; PaymentAmount in the payment's; FXDiff is the
// realised difference in the entity's currency, Fee a withheld bank fee.
type Allocation struct {
	ID            string `yaml:"id" json:"id"`
	TxnID         string `yaml:"txn" json:"txn"`
	InvoiceID     string `yaml:"invoice" json:"invoice"`
	Amount        Dec    `yaml:"amount" json:"amount"`
	PaymentAmount Dec    `yaml:"payment_amount" json:"payment_amount"`
	FXDiff        Dec    `yaml:"fx_diff,omitempty" json:"fx_diff"`
	Fee           Dec    `yaml:"fee,omitempty" json:"fee"`
	By            string `yaml:"by,omitempty" json:"by"`
	At            string `yaml:"at,omitempty" json:"at"`

	// Date is the payment's date (the transaction's). Reports fill it from
	// the transaction when it is empty; InvoiceState reads it for the paid
	// date and falls back to the day of At.
	Date string `yaml:"date,omitempty" json:"date"`
}

// Pair kinds.
const (
	PairTransfer     = "transfer"     // between own accounts of one entity, same currency
	PairExchange     = "exchange"     // currency exchange between own accounts
	PairIntercompany = "intercompany" // between two entities of the group
	PairCrypto       = "crypto"       // buying or selling crypto: bank ↔ own wallet
)

// Intercompany meanings: each side gets an accounting sense.
const (
	ICService = "service" // revenue of one, expense of the other
	ICLoan    = "loan"    // receivable of one, payable of the other
	ICCapital = "capital" // equity contribution
	ICRepay   = "repayment"
)

// Pair binds the two legs of one movement inside the group: a transfer, an
// exchange, a crypto purchase or an intercompany payment. Fee and FXDiff
// (in USD) are what was lost on the way.
type Pair struct {
	ID      string `yaml:"id" json:"id"`
	Kind    string `yaml:"kind" json:"kind"`
	Out     string `yaml:"out" json:"out"` // the txn that left
	In      string `yaml:"in" json:"in"`   // the txn that arrived
	Meaning string `yaml:"meaning,omitempty" json:"meaning"`
	Fee     Dec    `yaml:"fee,omitempty" json:"fee"`
	FXDiff  Dec    `yaml:"fx_diff,omitempty" json:"fx_diff"`
	Rate    Dec    `yaml:"rate,omitempty" json:"rate"` // executed rate, in per out
	By      string `yaml:"by,omitempty" json:"by"`
	At      string `yaml:"at,omitempty" json:"at"`
}

// Chain follows a payment of the company to the people it finally reached:
// the company pays an intermediary, who converts to crypto and pays two
// engineers. The cost stays on the source payment in the P&L; the people
// and team views read the chain and put the cost on the final recipients;
// what the intermediary kept (fee, spread) is its own line.
type Chain struct {
	ID           string      `yaml:"id" json:"id"`
	Name         string      `yaml:"name" json:"name"`
	SourceTxns   []string    `yaml:"source" json:"source"`                       // the company's payments
	Intermediary string      `yaml:"intermediary,omitempty" json:"intermediary"` // counterparty id
	Links        []ChainLink `yaml:"links" json:"links"`
	Note         string      `yaml:"note,omitempty" json:"note"`
	By           string      `yaml:"by,omitempty" json:"by"`
	At           string      `yaml:"at,omitempty" json:"at"`
	Version      string      `yaml:"-" json:"version"`
}

// ChainLink is what one final recipient received. USDAmount is the value
// at the moment of payment (a stablecoin payout is recorded in USD at that
// moment); Evidence proves it (a tx hash, the intermediary's statement, a
// receipt). Wallets in a chain are not the company's: they are evidence,
// never balances.
type ChainLink struct {
	PersonID  string     `yaml:"person" json:"person"` // person dimension value
	TeamID    string     `yaml:"team,omitempty" json:"team"`
	Amount    Dec        `yaml:"amount" json:"amount"` // positive, in Currency
	Currency  string     `yaml:"currency" json:"currency"`
	USDAmount Dec        `yaml:"usd_amount" json:"usd_amount"`
	Date      string     `yaml:"date" json:"date"`
	Purpose   string     `yaml:"purpose,omitempty" json:"purpose"`
	Category  string     `yaml:"category,omitempty" json:"category"`
	Evidence  []Evidence `yaml:"evidence,omitempty" json:"evidence"`
}

// Evidence kinds.
const (
	EvidenceTxHash    = "tx_hash"
	EvidenceStatement = "statement"
	EvidenceReceipt   = "receipt"
	EvidenceNote      = "note"
)

// Evidence is a proof attached to a chain link.
type Evidence struct {
	Kind    string `yaml:"kind" json:"kind"`
	Value   string `yaml:"value,omitempty" json:"value"` // the hash, a note
	Network string `yaml:"network,omitempty" json:"network"`
	DocID   string `yaml:"doc,omitempty" json:"doc"`
}

// Rule turns a matching transaction into a categorisation. Rules run in
// ascending Priority (1 first); the first match wins.
type Rule struct {
	ID       string    `yaml:"id" json:"id"`
	Name     string    `yaml:"name" json:"name"`
	Priority int       `yaml:"priority" json:"priority"`
	Enabled  bool      `yaml:"enabled" json:"enabled"`
	When     Condition `yaml:"when" json:"when"`
	Then     Action    `yaml:"then" json:"then"`
	// FromTxn is the correction the rule was made from.
	FromTxn string `yaml:"from_txn,omitempty" json:"from_txn"`
	By      string `yaml:"by,omitempty" json:"by"`
	At      string `yaml:"at,omitempty" json:"at"`
	Version string `yaml:"-" json:"version"`
}

// Condition: every set field must match. Text matches are case- and
// accent-insensitive substrings; DescriptionRegex is a Go regexp.
type Condition struct {
	EntityID            string `yaml:"entity,omitempty" json:"entity"`
	AccountID           string `yaml:"account,omitempty" json:"account"`
	Counterparty        string `yaml:"counterparty,omitempty" json:"counterparty"`
	CounterpartyID      string `yaml:"counterparty_id,omitempty" json:"counterparty_id"`
	CounterpartyAccount string `yaml:"counterparty_account,omitempty" json:"counterparty_account"`
	Description         string `yaml:"description,omitempty" json:"description"`
	DescriptionRegex    string `yaml:"description_regex,omitempty" json:"description_regex"`
	Currency            string `yaml:"currency,omitempty" json:"currency"`
	Direction           string `yaml:"direction,omitempty" json:"direction"` // in | out
	// AmountMin/Max bound |Amount| in the payment currency when set.
	AmountMin *Dec `yaml:"amount_min,omitempty" json:"amount_min,omitempty"`
	AmountMax *Dec `yaml:"amount_max,omitempty" json:"amount_max,omitempty"`
}

// Action is what a rule sets: a category and dimensions for a single
// split, or a split template.
type Action struct {
	Category       string            `yaml:"category,omitempty" json:"category"`
	Dims           map[string]string `yaml:"dims,omitempty" json:"dims"`
	CashClass      string            `yaml:"cash_class,omitempty" json:"cash_class"`
	TemplateID     string            `yaml:"template,omitempty" json:"template"`
	CounterpartyID string            `yaml:"counterparty_id,omitempty" json:"counterparty_id"`
}

// Template is a saved split: Google Workspace 60% engineering, 40% sales.
// Parts are by share (summing to 1) or, for a fixed part, by amount; the
// last share part takes the rounding remainder.
type Template struct {
	ID      string         `yaml:"id" json:"id"`
	Name    string         `yaml:"name" json:"name"`
	Parts   []TemplatePart `yaml:"parts" json:"parts"`
	Version string         `yaml:"-" json:"version"`
}

// TemplatePart is one part of a split template.
type TemplatePart struct {
	Share     Dec               `yaml:"share,omitempty" json:"share"`
	Amount    *Dec              `yaml:"amount,omitempty" json:"amount,omitempty"` // a fixed magnitude
	Category  string            `yaml:"category" json:"category"`
	Dims      map[string]string `yaml:"dims,omitempty" json:"dims"`
	CashClass string            `yaml:"cash_class,omitempty" json:"cash_class"`
	Memo      string            `yaml:"memo,omitempty" json:"memo"`
}

// Category kinds.
const (
	KindIncome   = "income"
	KindCOGS     = "cogs"
	KindExpense  = "expense"
	KindTax      = "tax"
	KindTransfer = "transfer" // internal: never in the P&L or burn
	KindFinance  = "finance"  // loans, equity, interest principal
	KindAsset    = "asset"    // capex, crypto purchases
	KindOther    = "other"
)

// Category is a node of the group's single management category tree.
type Category struct {
	ID        string `yaml:"id" json:"id"`
	Name      string `yaml:"name" json:"name"`
	Parent    string `yaml:"parent,omitempty" json:"parent"`
	Kind      string `yaml:"kind" json:"kind"`
	CashClass string `yaml:"cash_class,omitempty" json:"cash_class"` // default for splits
	// Payroll marks the people costs whose amounts only admins see per person.
	Payroll  bool `yaml:"payroll,omitempty" json:"payroll"`
	Order    int  `yaml:"order,omitempty" json:"order"`
	Archived bool `yaml:"archived,omitempty" json:"archived"`
}

// DimKind is a dimension (person, team, customer, project, deal, stream,
// cost_type, or a new one) and its values.
type DimKind struct {
	ID     string     `yaml:"id" json:"id"`
	Name   string     `yaml:"name" json:"name"`
	Values []DimValue `yaml:"values" json:"values"`
}

// DimValue is a value of a dimension. A customer links to the aemarket CRM
// company; a person may carry a team.
type DimValue struct {
	ID           string `yaml:"id" json:"id"`
	Name         string `yaml:"name" json:"name"`
	CRMCompanyID string `yaml:"crm_company,omitempty" json:"crm_company"`
	CRMDealID    string `yaml:"crm_deal,omitempty" json:"crm_deal"`
	TeamID       string `yaml:"team,omitempty" json:"team"`
	Archived     bool   `yaml:"archived,omitempty" json:"archived"`
}

// Well-known dimension kinds.
const (
	DimPerson   = "person"
	DimTeam     = "team"
	DimCustomer = "customer"
	DimProject  = "project"
	DimDeal     = "deal"
	DimStream   = "stream"
	DimCostType = "cost_type" // values: cogs, opex
)

// AccountMap maps management categories to one entity's accounting chart
// for the accountant export.
type AccountMap struct {
	EntityID string            `yaml:"entity" json:"entity"`
	Chart    string            `yaml:"chart" json:"chart"`
	Accounts []LedgerAccount   `yaml:"accounts" json:"accounts"`
	Map      map[string]string `yaml:"map" json:"map"` // category id → account code
	// Bank is the account code of each money account (221xxx in Czech).
	Bank    map[string]string `yaml:"bank,omitempty" json:"bank"`
	Version string            `yaml:"-" json:"version"`
}

// LedgerAccount is an account of an accounting chart.
type LedgerAccount struct {
	Code string `yaml:"code" json:"code"`
	Name string `yaml:"name" json:"name"`
}

// Budget is a plan for one entity and year in one version ("approved",
// "revised", ...). Amounts are in the entity's currency, signed like
// transactions (an expense is negative).
type Budget struct {
	ID       string       `yaml:"id" json:"id"` // <entity>-<year>-<version>
	EntityID string       `yaml:"entity" json:"entity"`
	Year     int          `yaml:"year" json:"year"`
	Name     string       `yaml:"name" json:"name"` // version name
	Active   bool         `yaml:"active" json:"active"`
	Lines    []BudgetLine `yaml:"lines" json:"lines"`
	Version  string       `yaml:"-" json:"version"`
}

// BudgetLine is the plan of one category in one month.
type BudgetLine struct {
	Category string `yaml:"category" json:"category"`
	Month    string `yaml:"month" json:"month"` // YYYY-MM
	Amount   Dec    `yaml:"amount" json:"amount"`
}

// Rate is one exchange rate: Quote units per 1 Base on Date from Source.
type Rate struct {
	Date   string `yaml:"date" json:"date"`
	Base   string `yaml:"base" json:"base"`
	Quote  string `yaml:"quote" json:"quote"`
	Rate   Dec    `yaml:"rate" json:"rate"`
	Source string `yaml:"source" json:"source"`
}

// Document kinds.
const (
	DocStatement = "statement"
	DocInvoice   = "invoice"
	DocReceipt   = "receipt"
	DocContract  = "contract"
	DocEvidence  = "evidence"
	DocOther     = "other"
)

// Document is a file (PDF, ISDOC, receipt, contract) in the blob store.
type Document struct {
	ID       string `yaml:"id" json:"id"`
	Kind     string `yaml:"kind" json:"kind"`
	FileName string `yaml:"file_name" json:"file_name"`
	SHA      string `yaml:"sha" json:"sha"`
	Size     int64  `yaml:"size" json:"size"`
	Mime     string `yaml:"mime" json:"mime"`
	EntityID string `yaml:"entity,omitempty" json:"entity"`
	By       string `yaml:"by" json:"by"`
	At       string `yaml:"at" json:"at"`
}

// Contract is a recurring revenue agreement for MRR and the cash forecast;
// it may come from a won deal in the CRM.
type Contract struct {
	ID           string `yaml:"id" json:"id"`
	EntityID     string `yaml:"entity" json:"entity"`
	CustomerID   string `yaml:"customer" json:"customer"` // customer dimension value
	Name         string `yaml:"name" json:"name"`
	Currency     string `yaml:"currency" json:"currency"`
	MonthlyValue Dec    `yaml:"monthly_value" json:"monthly_value"` // recurring value per month
	OneTime      Dec    `yaml:"one_time,omitempty" json:"one_time"` // a one-off amount (services)
	Start        string `yaml:"start" json:"start"`                 // YYYY-MM-DD
	End          string `yaml:"end,omitempty" json:"end"`
	// Billing: monthly, quarterly, yearly: when the cash is expected.
	Billing      string `yaml:"billing" json:"billing"`
	PaymentDays  int    `yaml:"payment_days,omitempty" json:"payment_days"`
	CRMDealID    string `yaml:"crm_deal,omitempty" json:"crm_deal"`
	CRMCompanyID string `yaml:"crm_company,omitempty" json:"crm_company"`
	// Probability (0..1) weighs a deal not yet signed in the forecast; 1 for signed.
	Probability Dec    `yaml:"probability" json:"probability"`
	Version     string `yaml:"-" json:"version"`
}

// Recurring is a recurring payment template for the cash forecast
// (salaries, contractors, rent, SaaS), derived from history or typed in.
type Recurring struct {
	ID       string            `yaml:"id" json:"id"`
	EntityID string            `yaml:"entity" json:"entity"`
	Name     string            `yaml:"name" json:"name"`
	Category string            `yaml:"category" json:"category"`
	Dims     map[string]string `yaml:"dims,omitempty" json:"dims"`
	Amount   Dec               `yaml:"amount" json:"amount"` // signed, in Currency
	Currency string            `yaml:"currency" json:"currency"`
	Every    string            `yaml:"every" json:"every"` // month | quarter | year | week
	Day      int               `yaml:"day" json:"day"`     // day of the month (or weekday 1..7)
	Start    string            `yaml:"start" json:"start"`
	End      string            `yaml:"end,omitempty" json:"end"`
	Version  string            `yaml:"-" json:"version"`
}

// Close is a closed month of one entity: every line confirmed and every
// account's balance equal to the bank's. After it, the month changes only
// through adjustments with a reason.
type Close struct {
	EntityID string           `yaml:"entity" json:"entity"`
	Month    string           `yaml:"month" json:"month"`
	By       string           `yaml:"by" json:"by"`
	At       string           `yaml:"at" json:"at"`
	Balances []AccountBalance `yaml:"balances" json:"balances"`
	// Reopened records a reopening; a reopened month is open again.
	Reopened []Reopen `yaml:"reopened,omitempty" json:"reopened,omitempty"`
	Open     bool     `yaml:"open,omitempty" json:"open"`
}

// Reopen is a reopening of a closed month, with its reason.
type Reopen struct {
	By     string `yaml:"by" json:"by"`
	At     string `yaml:"at" json:"at"`
	Reason string `yaml:"reason" json:"reason"`
}

// AccountBalance is an account's month-end balance: the bank's statement
// and the one aefin computes from opening + movements.
type AccountBalance struct {
	AccountID string `yaml:"account" json:"account"`
	Currency  string `yaml:"currency" json:"currency"`
	Statement Dec    `yaml:"statement" json:"statement"`
	Computed  Dec    `yaml:"computed" json:"computed"`
	// EntityAmount and USD value Statement at the month-end rate.
	EntityAmount Dec `yaml:"entity_amount" json:"entity_amount"`
	USD          Dec `yaml:"usd" json:"usd"`
}

// Lot is a purchase of crypto held on the balance sheet: quantity and cost
// at acquisition; disposals consume lots first in, first out.
type Lot struct {
	ID        string `yaml:"id" json:"id"`
	AccountID string `yaml:"account" json:"account"`
	Token     string `yaml:"token" json:"token"`
	Acquired  string `yaml:"acquired" json:"acquired"`
	Qty       Dec    `yaml:"qty" json:"qty"`
	CostUSD   Dec    `yaml:"cost_usd" json:"cost_usd"`
	Remaining Dec    `yaml:"remaining" json:"remaining"`
	SourceTxn string `yaml:"source_txn,omitempty" json:"source_txn"`
	// Disposals record what was sold or paid out of the lot.
	Disposals []Disposal `yaml:"disposals,omitempty" json:"disposals"`
}

// Disposal is a part of a lot that left: its cost, proceeds and the
// realised gain in USD.
type Disposal struct {
	Date        string `yaml:"date" json:"date"`
	Qty         Dec    `yaml:"qty" json:"qty"`
	CostUSD     Dec    `yaml:"cost_usd" json:"cost_usd"`
	ProceedsUSD Dec    `yaml:"proceeds_usd" json:"proceeds_usd"`
	GainUSD     Dec    `yaml:"gain_usd" json:"gain_usd"`
	TxnID       string `yaml:"txn,omitempty" json:"txn"`
}

// Valuation is a period-end fair-value remeasurement of a wallet's
// holdings (ASU 2023-08): the change from the carrying value goes to the
// P&L as an unrealised gain or loss.
type Valuation struct {
	ID          string `yaml:"id" json:"id"`
	AccountID   string `yaml:"account" json:"account"`
	Token       string `yaml:"token" json:"token"`
	Date        string `yaml:"date" json:"date"` // period end
	Qty         Dec    `yaml:"qty" json:"qty"`
	PriceUSD    Dec    `yaml:"price_usd" json:"price_usd"`
	FairUSD     Dec    `yaml:"fair_usd" json:"fair_usd"`
	CarryingUSD Dec    `yaml:"carrying_usd" json:"carrying_usd"` // before this remeasurement
	GainUSD     Dec    `yaml:"gain_usd" json:"gain_usd"`
	PriceSource string `yaml:"price_source" json:"price_source"`
	By          string `yaml:"by" json:"by"`
	At          string `yaml:"at" json:"at"`
}

// Settings of the group.
type Settings struct {
	ReportingCurrency string `yaml:"reporting_currency" json:"reporting_currency"` // USD
	HistoryFrom       string `yaml:"history_from" json:"history_from"`             // 2026-01
	// RunwayMonths is the trailing window of the average net burn.
	RunwayMonths int `yaml:"runway_months" json:"runway_months"`
	// Large is the amount (USD) above which a suggestion needs review even
	// from a rule.
	Large Dec `yaml:"large" json:"large"`
}

// Dataset is everything the store holds, as the service reads it.
type Dataset struct {
	Settings       Settings
	Entities       []Entity
	Accounts       []Account
	Imports        []Import
	Txns           []Txn
	Counterparties []Counterparty
	Invoices       []Invoice
	Allocations    []Allocation
	Pairs          []Pair
	Chains         []Chain
	Rules          []Rule
	Templates      []Template
	Categories     []Category
	Dims           []DimKind
	AccountMaps    []AccountMap
	Budgets        []Budget
	Rates          []Rate
	Documents      []Document
	Contracts      []Contract
	Recurring      []Recurring
	Closes         []Close
	Lots           []Lot
	Valuations     []Valuation
}
