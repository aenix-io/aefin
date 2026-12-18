package fin

// How a candidate line was recognised as a duplicate.
const (
	DupBankID      = "bank_id"
	DupReference   = "reference"
	DupFingerprint = "fingerprint"
)

// Candidate is an imported line before it becomes a transaction: the
// identity fields dedupe compares. Fingerprint is computed by the importer
// and does not depend on the file format (account, date, amount, currency,
// normalised counterparty).
type Candidate struct {
	BankID      string `yaml:"bank_id,omitempty" json:"bank_id"`
	Reference   string `yaml:"reference,omitempty" json:"reference"`
	Fingerprint string `yaml:"fingerprint" json:"fingerprint"`
	Date        string `yaml:"date" json:"date"`
	Amount      Dec    `yaml:"amount" json:"amount"`
	Currency    string `yaml:"currency" json:"currency"`
}

// Verdict is what dedupe decided about one candidate (the verdicts come in
// the order of the candidates). How is empty for a new line. DupOf is the
// id of the stored transaction it repeats; when the candidate repeats an
// earlier line of the same batch (the same bank id twice in one file),
// DupOf is empty and DupOfCandidate is that line's index, otherwise
// DupOfCandidate is -1.
type Verdict struct {
	DupOf          string `yaml:"dup_of" json:"dup_of"`
	How            string `yaml:"how" json:"how"`
	DupOfCandidate int    `yaml:"dup_of_candidate" json:"dup_of_candidate"`
}

// Duplicate reports whether c repeats a stored transaction of the account:
// the same bank id first, then the same reference and amount, then the
// same fingerprint. It returns the id of the stored transaction and how it
// matched, or two empty strings for a new line.
func Duplicate(existing []Txn, accountID string, c Candidate) (dupOf string, how string) {
	v := DedupeBatch(existing, accountID, []Candidate{c})
	return v[0].DupOf, v[0].How
}

// DedupeBatch decides every candidate of one import at once. Stored rows
// are indexed once, so the cost is linear in len(existing)+len(cs).
//
// A stored transaction absorbs at most one candidate. Fingerprints are
// therefore counted as a multiset: two equal coffees on the same day that
// were stored once each absorb two candidates, and a file with three of
// them where two are stored adds exactly one. Two equal lines inside one
// new file are both kept, because nothing stored matches the second.
func DedupeBatch(existing []Txn, accountID string, cs []Candidate) []Verdict {
	byBank := map[string]int{}
	byRef := map[string][]int{}
	byFP := map[string][]int{}
	for i := range existing {
		t := &existing[i]
		if t.AccountID != accountID {
			continue
		}
		if t.BankID != "" {
			if _, ok := byBank[t.BankID]; !ok {
				byBank[t.BankID] = i
			}
		}
		if t.Reference != "" {
			k := dedupeRefKey(t.Reference, t.Amount)
			byRef[k] = append(byRef[k], i)
		}
		if t.Fingerprint != "" {
			byFP[t.Fingerprint] = append(byFP[t.Fingerprint], i)
		}
	}
	used := make(map[int]bool)
	batchBank := map[string]int{}
	takeFree := func(list []int) (int, bool) {
		for _, i := range list {
			if !used[i] {
				return i, true
			}
		}
		return 0, false
	}
	out := make([]Verdict, len(cs))
	for ci, c := range cs {
		v := Verdict{DupOfCandidate: -1}
		if i, ok := byBank[c.BankID]; ok && c.BankID != "" {
			used[i] = true
			v.DupOf, v.How = existing[i].ID, DupBankID
		} else if j, ok := batchBank[c.BankID]; ok && c.BankID != "" {
			v.DupOfCandidate, v.How = j, DupBankID
		} else {
			if c.Reference != "" {
				if i, ok := takeFree(byRef[dedupeRefKey(c.Reference, c.Amount)]); ok {
					used[i] = true
					v.DupOf, v.How = existing[i].ID, DupReference
				}
			}
			if v.How == "" && c.Fingerprint != "" {
				if i, ok := takeFree(byFP[c.Fingerprint]); ok {
					used[i] = true
					v.DupOf, v.How = existing[i].ID, DupFingerprint
				}
			}
		}
		if c.BankID != "" && v.How == "" {
			batchBank[c.BankID] = ci
		}
		out[ci] = v
	}
	return out
}

func dedupeRefKey(ref string, amount Dec) string {
	return ref + "\x00" + amount.String()
}
