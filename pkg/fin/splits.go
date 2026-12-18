package fin

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
)

// ValidateSplits checks that the splits divide the transaction: their
// amounts sum to t.Amount exactly, each has the transaction's sign (or is
// zero), every category exists, shares lie within 0..1, and, once the
// transaction is confirmed, every split has a category that is not
// archived.
func ValidateSplits(t Txn, cats []Category) error {
	if len(t.Splits) == 0 {
		return errors.New("the transaction has no splits; give it at least one split of the whole amount")
	}
	idx := Index(cats, func(c Category) string { return c.ID })
	var sum Dec
	var errs []error
	for i, s := range t.Splits {
		n := i + 1
		sum += s.Amount
		if s.Amount != 0 && s.Amount.Sign() != t.Amount.Sign() {
			errs = append(errs, fmt.Errorf("split %d is %s %s but the transaction is %s %s; a part must have the same sign as the whole", n, s.Amount, t.Currency, t.Amount, t.Currency))
		}
		if s.Share < 0 || s.Share > One {
			errs = append(errs, fmt.Errorf("split %d has share %s; a share must be between 0 and 1", n, s.Share))
		}
		if s.Category == "" {
			if t.Status == TxnConfirmed {
				errs = append(errs, fmt.Errorf("split %d has no category; choose one before confirming", n))
			}
			continue
		}
		ci, ok := idx[s.Category]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("split %d: category %q does not exist", n, s.Category))
		case cats[ci].Archived && t.Status == TxnConfirmed:
			errs = append(errs, fmt.Errorf("split %d: category %q is archived; choose a current one", n, cats[ci].Name))
		}
	}
	if sum != t.Amount {
		errs = append(errs, fmt.Errorf("the splits sum to %s %s but the transaction is %s %s; the difference is %s %s", sum, t.Currency, t.Amount, t.Currency, t.Amount-sum, t.Currency))
	}
	return errors.Join(errs...)
}

// splitUnit is the step parts of total are cut in: cents when total is a
// whole number of cents (money), else the finest step (crypto quantities).
func splitUnit(total Dec) int64 {
	for _, u := range []int64{1_000_000, 100_000, 10_000, 1_000, 100, 10} {
		if int64(total)%u == 0 {
			return u
		}
	}
	return 1
}

// SplitByShares divides total in proportion to shares with the largest
// remainder method, so the parts sum to total exactly. Parts are cut in
// cents when total is a whole number of cents. Shares need not sum to 1:
// they are weights. With no positive weight every part is zero except the
// last, which takes the total.
func SplitByShares(total Dec, shares []Dec) []Dec {
	parts := make([]Dec, len(shares))
	if len(shares) == 0 {
		return parts
	}
	var wsum int64
	for _, s := range shares {
		if s > 0 {
			wsum += int64(s)
		}
	}
	if wsum == 0 {
		parts[len(parts)-1] = total
		return parts
	}
	unit := splitUnit(total)
	steps := int64(total.Abs()) / unit
	sign := Dec(1)
	if total < 0 {
		sign = -1
	}
	type rem struct {
		i int
		r *big.Int
	}
	rems := make([]rem, 0, len(shares))
	var given int64
	den := big.NewInt(wsum)
	for i, s := range shares {
		if s <= 0 {
			continue
		}
		num := new(big.Int).Mul(big.NewInt(steps), big.NewInt(int64(s)))
		q, r := new(big.Int).QuoRem(num, den, new(big.Int))
		parts[i] = Dec(q.Int64())
		given += q.Int64()
		rems = append(rems, rem{i, r})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r.Cmp(rems[b].r) > 0 })
	for k := int64(0); k < steps-given; k++ {
		parts[rems[k%int64(len(rems))].i]++
	}
	for i := range parts {
		parts[i] = parts[i] * Dec(unit) * sign
	}
	return parts
}

// ApplyTemplate turns a template into splits of t: fixed parts first
// (their magnitude with the transaction's sign), then the share parts
// divide the rest, the last share part taking the rounding remainder. A
// template with no share parts puts any remainder on its last part.
func ApplyTemplate(t Txn, tpl Template) []Split {
	splits := make([]Split, len(tpl.Parts))
	sign := Dec(1)
	if t.Amount < 0 {
		sign = -1
	}
	rest := t.Amount
	lastShare := -1
	for i, p := range tpl.Parts {
		splits[i] = Split{Category: p.Category, Dims: ruleCopyDims(p.Dims), CashClass: p.CashClass, Memo: p.Memo}
		if p.Amount != nil {
			splits[i].Amount = p.Amount.Abs() * sign
			rest -= splits[i].Amount
		} else {
			splits[i].Share = p.Share
			lastShare = i
		}
	}
	if lastShare < 0 {
		if len(splits) > 0 {
			splits[len(splits)-1].Amount += rest
		}
		return splits
	}
	unit := Dec(splitUnit(rest))
	var used Dec
	for i, p := range tpl.Parts {
		if p.Amount != nil || i == lastShare {
			continue
		}
		a := splitRound(rest.Mul(p.Share), unit)
		splits[i].Amount = a
		used += a
	}
	splits[lastShare].Amount = rest - used
	return splits
}

// Rebalance keeps the parts summing to total after the owner changed the
// amount of part edited: the last other part absorbs the difference. A
// single part becomes the total.
func Rebalance(splits []Split, total Dec, edited int) []Split {
	out := append([]Split(nil), splits...)
	if len(out) == 0 {
		return out
	}
	if len(out) == 1 {
		out[0].Amount = total
		return out
	}
	absorb := len(out) - 1
	if absorb == edited {
		absorb--
	}
	var sum Dec
	for _, s := range out {
		sum += s.Amount
	}
	out[absorb].Amount += total - sum
	return out
}

// ScaleSplits copies the categorisation of splits onto a new total, the
// parts keeping their proportions to from (the total they divided) and the
// last part taking the rounding remainder.
func ScaleSplits(splits []Split, from, total Dec) []Split {
	out := make([]Split, len(splits))
	var used Dec
	for i, s := range splits {
		out[i] = s
		out[i].Dims = ruleCopyDims(s.Dims)
		out[i].VAT = nil
		if i == len(splits)-1 {
			out[i].Amount = total - used
			continue
		}
		var a Dec
		if from != 0 {
			a = splitRound(total.MulRat(int64(s.Amount), int64(from)), Dec(splitUnit(total)))
		}
		out[i].Amount = a
		used += a
	}
	return out
}

func ruleCopyDims(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// splitRound rounds d to a multiple of unit, half away from zero.
func splitRound(d, unit Dec) Dec {
	q := (d / unit) * unit
	if r := d - q; r.Abs()*2 >= unit {
		q += unit * Dec(r.Sign())
	}
	return q
}
