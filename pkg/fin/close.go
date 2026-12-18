package fin

import (
	"fmt"
	"sort"
	"time"
)

// Kinds of close problems. Every kind blocks the close except
// missing_document, which is a warning.
const (
	CloseUnconfirmed     = "unconfirmed"
	CloseBalanceMismatch = "balance_mismatch"
	CloseNoStatement     = "no_statement"
	ClosePreviousOpen    = "previous_open"
	CloseBeforeHistory   = "before_history"
	CloseAlreadyClosed   = "already_closed"
	CloseMissingDocument = "missing_document"
)

// CloseProblem is one reason a month cannot close yet, or a warning.
type CloseProblem struct {
	Kind      string `yaml:"kind" json:"kind"`
	AccountID string `yaml:"account,omitempty" json:"account"`
	TxnID     string `yaml:"txn,omitempty" json:"txn"`
	Detail    string `yaml:"detail" json:"detail"`
	Blocking  bool   `yaml:"blocking" json:"blocking"`
}

// CloseStatus says whether an entity's month can close and why not.
type CloseStatus struct {
	EntityID    string           `yaml:"entity" json:"entity"`
	Month       string           `yaml:"month" json:"month"`
	Ready       bool             `yaml:"ready" json:"ready"`
	Unconfirmed int              `yaml:"unconfirmed" json:"unconfirmed"`
	Problems    []CloseProblem   `yaml:"problems" json:"problems"`
	Balances    []AccountBalance `yaml:"balances" json:"balances"`
}

// closeMonthEnd is the last day of a "YYYY-MM" month, "" for a bad month.
func closeMonthEnd(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 1, -1).Format(time.DateOnly)
}

// closePrevMonth is the month before a "YYYY-MM" month.
func closePrevMonth(month string) string {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return ""
	}
	return t.AddDate(0, -1, 0).Format("2006-01")
}

// CloseCheck decides whether the entity's month can close:
//   - the month is not before the history start and not closed already;
//   - the previous month is closed, unless this is the first month of
//     history;
//   - every transaction of the entity in the month is confirmed;
//   - for every account of the entity the computed closing balance
//     (opening + every movement up to the month end) equals the bank's
//     closing: statementBalances[account] when given, else the closing of
//     the latest accepted import with balances whose period ends on the
//     month end.
//
// Expenses at or above the entity's DocThreshold without a document are
// listed as non-blocking warnings. Balances carry the statement, the
// computed balance and the statement's value in the entity's currency and
// in USD at the month-end rate (zero when no rate is known).
func CloseCheck(entity Entity, month string, d *Dataset, statementBalances map[string]Dec) CloseStatus {
	st := CloseStatus{EntityID: entity.ID, Month: month, Problems: []CloseProblem{}, Balances: []AccountBalance{}}
	block := func(kind, acct, txn, detail string) {
		st.Problems = append(st.Problems, CloseProblem{Kind: kind, AccountID: acct, TxnID: txn, Detail: detail, Blocking: true})
	}
	end := closeMonthEnd(month)
	if end == "" {
		block(CloseBeforeHistory, "", "", fmt.Sprintf("%q is not a month; use YYYY-MM", month))
		return st
	}
	from := entity.HistoryFrom
	if from == "" {
		from = d.Settings.HistoryFrom
	}
	if from == "" {
		// Without a declared start, history starts at the first movement.
		for _, t := range d.Txns {
			if t.EntityID == entity.ID && (from == "" || Month(t.Date) < from) {
				from = Month(t.Date)
			}
		}
	}
	switch {
	case from != "" && month < from:
		block(CloseBeforeHistory, "", "", fmt.Sprintf("%s is before %s, the first month aefin holds for %s", month, from, entity.Name))
	case IsClosed(d.Closes, entity.ID, month):
		block(CloseAlreadyClosed, "", "", fmt.Sprintf("%s is already closed; reopen it to change it", month))
	case month != from && !IsClosed(d.Closes, entity.ID, closePrevMonth(month)):
		block(ClosePreviousOpen, "", "", fmt.Sprintf("%s is not closed yet; close it first", closePrevMonth(month)))
	}

	cats := Index(d.Categories, func(c Category) string { return c.ID })
	movements := map[string]Dec{}
	accs := map[string]Account{}
	for _, a := range d.Accounts {
		if a.EntityID == entity.ID {
			accs[a.ID] = a
		}
	}
	active := map[string]bool{}
	for i := range d.Txns {
		t := &d.Txns[i]
		if t.EntityID != entity.ID || t.Date > end {
			continue
		}
		if a, ok := accs[t.AccountID]; ok && (a.OpeningDate == "" || t.Date >= a.OpeningDate) {
			movements[t.AccountID] += t.Amount
		}
		if Month(t.Date) != month {
			continue
		}
		active[t.AccountID] = true
		if t.Status != TxnConfirmed {
			st.Unconfirmed++
			block(CloseUnconfirmed, t.AccountID, t.ID,
				fmt.Sprintf("%s %s %s %s is not confirmed", t.Date, t.Amount, t.Currency, closeFirstNonEmpty(t.Counterparty, t.Description)))
		}
		if entity.DocThreshold > 0 && t.Amount < 0 && t.PairID == "" && len(t.DocIDs) == 0 &&
			t.EntityAmount.Abs() >= entity.DocThreshold && closeNeedsDocument(*t, d.Categories, cats) {
			st.Problems = append(st.Problems, CloseProblem{Kind: CloseMissingDocument, AccountID: t.AccountID, TxnID: t.ID,
				Detail: fmt.Sprintf("%s %s %s %s has no document", t.Date, t.Amount, t.Currency, closeFirstNonEmpty(t.Counterparty, t.Description))})
		}
	}

	// The bank's closing of each account for this month.
	stmt := map[string]Import{}
	for _, im := range d.Imports {
		if im.EntityID != entity.ID && accs[im.AccountID].EntityID != entity.ID {
			continue
		}
		if im.Status != ImportAccepted || !im.HasBalances || im.To != end {
			continue
		}
		if cur, ok := stmt[im.AccountID]; !ok || im.At > cur.At {
			stmt[im.AccountID] = im
		}
	}

	ids := make([]string, 0, len(accs))
	for id, a := range accs {
		if a.OpeningDate > end {
			continue
		}
		if a.Archived && !active[id] && movements[id] == 0 {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	book := NewRateBook(d.Rates)
	for _, id := range ids {
		a := accs[id]
		b := AccountBalance{AccountID: id, Currency: a.Currency, Computed: a.Opening + movements[id]}
		statement, ok := statementBalances[id]
		if !ok {
			if im, found := stmt[id]; found {
				statement, ok = im.Closing, true
			}
		}
		if !ok {
			block(CloseNoStatement, id, "", fmt.Sprintf("%s has no statement ending on %s; import it or enter the bank's closing balance", a.Name, end))
		} else {
			b.Statement = statement
			if statement != b.Computed {
				block(CloseBalanceMismatch, id, "",
					fmt.Sprintf("%s: the bank says %s %s on %s, aefin computes %s; the difference is %s", a.Name, statement, a.Currency, end, b.Computed, statement-b.Computed))
			}
		}
		value := b.Statement
		if !ok {
			value = b.Computed
		}
		if r, _, found := book.Rate(a.Currency, entity.Currency, end, closeRateSource(entity)); found {
			b.EntityAmount = value.Mul(r).Round(2)
		}
		if r, _, found := book.Rate(a.Currency, "USD", end, closeRateSource(entity)); found {
			b.USD = value.Mul(r).Round(2)
		} else if r, _, found := book.Rate(a.Currency, "USD", end, RateECB); found {
			b.USD = value.Mul(r).Round(2)
		}
		st.Balances = append(st.Balances, b)
	}

	st.Ready = true
	for _, p := range st.Problems {
		if p.Blocking {
			st.Ready = false
			break
		}
	}
	return st
}

// closeRateSource is where month-end balances are valued from: ČNB for
// an entity on ČNB, else the ECB.
func closeRateSource(e Entity) string {
	if e.RateSource == RateCNB {
		return RateCNB
	}
	return RateECB
}

// closeNeedsDocument: an expense, cost of revenue, tax or asset purchase
// needs a document; transfers and financing do not.
func closeNeedsDocument(t Txn, cats []Category, idx map[string]int) bool {
	if len(t.Splits) == 0 {
		return true
	}
	for _, s := range t.Splits {
		kind := ""
		if _, ok := idx[s.Category]; ok {
			kind = CategoryKind(cats, s.Category)
		}
		switch kind {
		case KindExpense, KindCOGS, KindAsset, KindTax, "":
			return true
		}
	}
	return false
}

func closeFirstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// IsClosed reports whether the entity's month is closed and not reopened.
// When several records exist for one month, the last one counts.
func IsClosed(closes []Close, entityID, month string) bool {
	closed := false
	for _, c := range closes {
		if c.EntityID == entityID && c.Month == month {
			closed = !c.Open
		}
	}
	return closed
}

// LockedFor reports whether a transaction dated date belongs to a closed
// month of the entity. The service refuses every change to such a
// transaction except an adjustment with a reason.
func LockedFor(closes []Close, entityID, date string) bool {
	return IsClosed(closes, entityID, Month(date))
}
