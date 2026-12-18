package fin

import (
	"fmt"
	"testing"
)

func TestDedupeBatch(t *testing.T) {
	existing := []Txn{
		{ID: "t1", AccountID: "acc-a", BankID: "B-100", Amount: D(-50), Fingerprint: "fp-x"},
		{ID: "t2", AccountID: "acc-a", Reference: "INV-7", Amount: D(1200), Fingerprint: "fp-y"},
		{ID: "t3", AccountID: "acc-a", Amount: MustDec("-4.50"), Fingerprint: "fp-coffee"},
		{ID: "t4", AccountID: "acc-a", Amount: MustDec("-4.50"), Fingerprint: "fp-coffee"},
		{ID: "t5", AccountID: "acc-b", BankID: "B-200", Amount: D(10), Fingerprint: "fp-other"},
	}
	cases := []struct {
		name string
		cs   []Candidate
		want []Verdict
	}{
		{"bank id first", []Candidate{{BankID: "B-100", Fingerprint: "zzz"}},
			[]Verdict{{DupOf: "t1", How: DupBankID, DupOfCandidate: -1}}},
		{"reference and amount", []Candidate{{Reference: "INV-7", Amount: D(1200)}},
			[]Verdict{{DupOf: "t2", How: DupReference, DupOfCandidate: -1}}},
		{"same reference, other amount is new", []Candidate{{Reference: "INV-7", Amount: D(1100)}},
			[]Verdict{{DupOfCandidate: -1}}},
		{"fingerprint across formats", []Candidate{{BankID: "MT940-REF", Fingerprint: "fp-y"}},
			[]Verdict{{DupOf: "t2", How: DupFingerprint, DupOfCandidate: -1}}},
		{"other account is not a duplicate", []Candidate{{BankID: "B-200", Fingerprint: "fp-other"}},
			[]Verdict{{DupOfCandidate: -1}}},
		{"three coffees, two stored: one is new", []Candidate{
			{Fingerprint: "fp-coffee"}, {Fingerprint: "fp-coffee"}, {Fingerprint: "fp-coffee"}},
			[]Verdict{{DupOf: "t3", How: DupFingerprint, DupOfCandidate: -1}, {DupOf: "t4", How: DupFingerprint, DupOfCandidate: -1}, {DupOfCandidate: -1}}},
		{"two equal new lines in one file are both kept", []Candidate{{Fingerprint: "fp-new"}, {Fingerprint: "fp-new"}},
			[]Verdict{{DupOfCandidate: -1}, {DupOfCandidate: -1}}},
		{"same bank id twice in one file", []Candidate{{BankID: "N-1"}, {BankID: "N-1"}},
			[]Verdict{{DupOfCandidate: -1}, {How: DupBankID, DupOfCandidate: 0}}},
		{"a stored row absorbs one candidate only", []Candidate{{BankID: "B-100"}, {Fingerprint: "fp-x"}},
			[]Verdict{{DupOf: "t1", How: DupBankID, DupOfCandidate: -1}, {DupOfCandidate: -1}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := DedupeBatch(existing, "acc-a", c.cs)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
	if id, how := Duplicate(existing, "acc-a", Candidate{BankID: "B-100"}); id != "t1" || how != DupBankID {
		t.Fatalf("Duplicate = %q %q", id, how)
	}
}

func benchTxns(n int) []Txn {
	txns := make([]Txn, n)
	for i := range txns {
		day := 1 + i%28
		month := 1 + (i/28)%12
		amt := D(int64(-(i%97)*10 - 5))
		if i%5 == 0 {
			amt = D(int64(i%89)*100 + 100)
		}
		txns[i] = Txn{
			ID: fmt.Sprintf("t%05d", i), EntityID: []string{"inc", "sro"}[i%2],
			AccountID: fmt.Sprintf("acc-%d", i%4), Date: fmt.Sprintf("2026-%02d-%02d", month, day),
			Amount: amt, Currency: []string{"USD", "CZK", "EUR", "USD"}[i%4], USDAmount: amt,
			BankID: fmt.Sprintf("B%d", i), Fingerprint: fmt.Sprintf("fp%d", i),
			Counterparty: fmt.Sprintf("Supplier %d", i%150), Status: TxnConfirmed,
			Splits: []Split{{Amount: amt, Category: []string{"saas", "infrastructure", "travel"}[i%3]}},
		}
	}
	return txns
}

func BenchmarkDedupeBatch(b *testing.B) {
	existing := benchTxns(10000)
	cs := make([]Candidate, 500)
	for i := range cs {
		cs[i] = Candidate{BankID: fmt.Sprintf("X%d", i), Fingerprint: fmt.Sprintf("fp%d", i*4)}
	}
	b.ResetTimer()
	for b.Loop() {
		DedupeBatch(existing, "acc-0", cs)
	}
}
