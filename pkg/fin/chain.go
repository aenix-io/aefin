package fin

import (
	"errors"
	"fmt"
	"strings"
)

// ValidateChain checks a chain before it is saved: it starts at one or
// more existing outgoing payments of the company, and every link names a
// person and has a positive amount, a currency, a positive USD value and a
// date.
func ValidateChain(c Chain, txns map[string]Txn) error {
	var errs []error
	if strings.TrimSpace(c.Name) == "" {
		errs = append(errs, errors.New("the chain has no name; name it after the intermediary or the purpose"))
	}
	if len(c.SourceTxns) == 0 {
		errs = append(errs, errors.New("the chain has no source payment; choose the company's payment it starts from"))
	}
	seen := map[string]bool{}
	for _, id := range c.SourceTxns {
		if seen[id] {
			errs = append(errs, fmt.Errorf("source payment %s is listed twice", id))
			continue
		}
		seen[id] = true
		t, ok := txns[id]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("source payment %s does not exist", id))
		case t.Amount >= 0:
			errs = append(errs, fmt.Errorf("source %s is incoming (%s %s); a chain starts from money the company paid out", id, t.Amount, t.Currency))
		}
	}
	if len(c.Links) == 0 {
		errs = append(errs, errors.New("the chain has no recipients; add who received the money"))
	}
	for i, l := range c.Links {
		n := i + 1
		if l.PersonID == "" {
			errs = append(errs, fmt.Errorf("recipient %d has no person", n))
		}
		if l.Amount <= 0 {
			errs = append(errs, fmt.Errorf("recipient %d: the amount %s must be positive", n, l.Amount))
		}
		if l.Currency == "" {
			errs = append(errs, fmt.Errorf("recipient %d has no currency", n))
		}
		if l.USDAmount <= 0 {
			errs = append(errs, fmt.Errorf("recipient %d: the USD value %s must be positive; record what the payout was worth in USD when it was made", n, l.USDAmount))
		}
		if _, ok := fxDay(l.Date); !ok {
			errs = append(errs, fmt.Errorf("recipient %d: %q is not a date (YYYY-MM-DD)", n, l.Date))
		}
	}
	return errors.Join(errs...)
}

// ChainTotals is the money that went into a chain and what reached
// people, in USD. Kept is what the intermediary kept (fee and FX spread);
// it is negative when the intermediary added money of its own, and
// ToppedUp says so.
type ChainTotals struct {
	SourceUSD    Dec  `json:"source_usd"`
	DeliveredUSD Dec  `json:"delivered_usd"`
	KeptUSD      Dec  `json:"kept_usd"`
	ToppedUp     bool `json:"topped_up"`
}

// ChainBreakdown sums a chain: the USD value of its source payments (as a
// positive number), of what its links delivered, and the difference.
// Missing source transactions count as zero; ValidateChain reports them.
func ChainBreakdown(c Chain, txns map[string]Txn) ChainTotals {
	var ct ChainTotals
	for _, id := range c.SourceTxns {
		if t, ok := txns[id]; ok {
			ct.SourceUSD += t.USDAmount.Abs()
		}
	}
	for _, l := range c.Links {
		ct.DeliveredUSD += l.USDAmount
	}
	ct.KeptUSD = ct.SourceUSD - ct.DeliveredUSD
	ct.ToppedUp = ct.KeptUSD < 0
	return ct
}

// ChainSummary is ChainBreakdown as three numbers: the source, the
// delivered and the kept USD.
func ChainSummary(c Chain, txns map[string]Txn) (sourceUSD, deliveredUSD, keptUSD Dec) {
	ct := ChainBreakdown(c, txns)
	return ct.SourceUSD, ct.DeliveredUSD, ct.KeptUSD
}
