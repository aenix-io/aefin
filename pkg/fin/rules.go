package fin

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Directions of a rule condition.
const (
	DirectionIn  = "in"
	DirectionOut = "out"
)

// ruleRegexps caches compiled description patterns: a rule is matched
// against thousands of lines, and its pattern is compiled once.
var ruleRegexps sync.Map // pattern → *regexp.Regexp or error

func ruleRegexp(pattern string) (*regexp.Regexp, error) {
	if v, ok := ruleRegexps.Load(pattern); ok {
		if re, ok := v.(*regexp.Regexp); ok {
			return re, nil
		}
		return nil, v.(error)
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		ruleRegexps.Store(pattern, err)
		return nil, err
	}
	ruleRegexps.Store(pattern, re)
	return re, nil
}

// Matches reports whether every set field of the rule's condition holds
// for t. A disabled rule matches nothing. Text conditions are case- and
// accent-insensitive substrings; the description condition and the regexp
// look at the description and the payment reference.
func (r Rule) Matches(t Txn) bool {
	if !r.Enabled {
		return false
	}
	return r.When.matches(t, quickFold(t.Description+" "+t.Reference), quickFold(t.Counterparty), quickFold(r.When.Counterparty), quickFold(r.When.Description))
}

// matches checks the condition with the transaction's texts and the
// condition's own texts already folded.
func (c Condition) matches(t Txn, foldedText, foldedCP, condCP, condDesc string) bool {
	if c.EntityID != "" && c.EntityID != t.EntityID {
		return false
	}
	if c.AccountID != "" && c.AccountID != t.AccountID {
		return false
	}
	if c.CounterpartyID != "" && c.CounterpartyID != t.CounterpartyID {
		return false
	}
	if c.Counterparty != "" && !strings.Contains(foldedCP, condCP) {
		return false
	}
	if c.CounterpartyAccount != "" && !SameAccountNumber(c.CounterpartyAccount, t.CounterpartyAccount) {
		return false
	}
	if c.Description != "" && !strings.Contains(foldedText, condDesc) {
		return false
	}
	if c.DescriptionRegex != "" {
		re, err := ruleRegexp(c.DescriptionRegex)
		if err != nil || !re.MatchString(t.Description+" "+t.Reference) {
			return false
		}
	}
	if c.Currency != "" && !strings.EqualFold(c.Currency, t.Currency) {
		return false
	}
	switch c.Direction {
	case DirectionIn:
		if t.Amount <= 0 {
			return false
		}
	case DirectionOut:
		if t.Amount >= 0 {
			return false
		}
	}
	a := t.Amount.Abs()
	if c.AmountMin != nil && a < *c.AmountMin {
		return false
	}
	if c.AmountMax != nil && a > *c.AmountMax {
		return false
	}
	return true
}

func (c Condition) empty() bool {
	return c.EntityID == "" && c.AccountID == "" && c.Counterparty == "" && c.CounterpartyID == "" &&
		c.CounterpartyAccount == "" && c.Description == "" && c.DescriptionRegex == "" &&
		c.Currency == "" && c.Direction == "" && c.AmountMin == nil && c.AmountMax == nil
}

// ValidateRule checks a rule before it is saved: it has a name, at least
// one condition, a valid regexp, a known direction, sane amount bounds and
// an action that sets a category or a template (not both).
func ValidateRule(r Rule) error {
	var errs []error
	if strings.TrimSpace(r.Name) == "" {
		errs = append(errs, errors.New("the rule has no name; give it one that says what it catches"))
	}
	if r.Priority < 0 {
		errs = append(errs, fmt.Errorf("priority %d is negative; priorities start at 1", r.Priority))
	}
	if r.When.empty() {
		errs = append(errs, errors.New("the rule has no condition and would catch every transaction; add a counterparty, description, account or amount condition"))
	}
	if r.When.DescriptionRegex != "" {
		if _, err := regexp.Compile(r.When.DescriptionRegex); err != nil {
			errs = append(errs, fmt.Errorf("the description pattern %q is not a valid regular expression: %v", r.When.DescriptionRegex, err))
		}
	}
	switch r.When.Direction {
	case "", DirectionIn, DirectionOut:
	default:
		errs = append(errs, fmt.Errorf("direction %q is unknown; use %q or %q", r.When.Direction, DirectionIn, DirectionOut))
	}
	if r.When.AmountMin != nil && *r.When.AmountMin < 0 || r.When.AmountMax != nil && *r.When.AmountMax < 0 {
		errs = append(errs, errors.New("amount bounds apply to the absolute amount and cannot be negative"))
	}
	if r.When.AmountMin != nil && r.When.AmountMax != nil && *r.When.AmountMin > *r.When.AmountMax {
		errs = append(errs, fmt.Errorf("the minimum amount %s is above the maximum %s", *r.When.AmountMin, *r.When.AmountMax))
	}
	switch {
	case r.Then.Category == "" && r.Then.TemplateID == "":
		errs = append(errs, errors.New("the rule sets nothing; choose a category or a split template"))
	case r.Then.Category != "" && r.Then.TemplateID != "":
		errs = append(errs, errors.New("the rule sets both a category and a split template; keep one"))
	}
	return errors.Join(errs...)
}

// ReorderRules moves rule id to priority newPriority (1 is first; values
// out of range go to the ends) and renumbers all rules 1..n in their new
// order. The input is not changed; the result is sorted by priority.
func ReorderRules(rules []Rule, id string, newPriority int) []Rule {
	out := append([]Rule(nil), rules...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Priority < out[j].Priority })
	from := -1
	for i, r := range out {
		if r.ID == id {
			from = i
			break
		}
	}
	if from >= 0 {
		moved := out[from]
		out = append(out[:from], out[from+1:]...)
		to := min(max(newPriority-1, 0), len(out))
		out = append(out[:to], append([]Rule{moved}, out[to:]...)...)
	}
	for i := range out {
		out[i].Priority = i + 1
	}
	return out
}

// RuleFromCorrection makes a rule from an owner's correction of t, so the
// next payment like it is categorised the same way. The condition names
// the counterparty (its id, else its folded name, else its account, else
// the description, narrowed to the account and currency because a bare
// description is a weak signal) and the direction.
// One split gives an action with its category and dimensions; several give
// a new split template by shares, returned as well. The caller assigns the
// priority and the ids' uniqueness.
func RuleFromCorrection(t Txn, corrected []Split, name string) (Rule, *Template) {
	r := Rule{
		ID:      "rule-" + ruleSlug(name),
		Name:    name,
		Enabled: true,
		FromTxn: t.ID,
	}
	switch {
	case t.CounterpartyID != "":
		r.When.CounterpartyID = t.CounterpartyID
	case quickFold(t.Counterparty) != "":
		r.When.Counterparty = quickFold(t.Counterparty)
	case t.CounterpartyAccount != "":
		r.When.CounterpartyAccount = t.CounterpartyAccount
	default:
		r.When.Description = quickFold(t.Description)
		r.When.AccountID = t.AccountID
		r.When.Currency = t.Currency
	}
	switch {
	case t.Amount < 0:
		r.When.Direction = DirectionOut
	case t.Amount > 0:
		r.When.Direction = DirectionIn
	}
	r.Then.CounterpartyID = t.CounterpartyID
	if len(corrected) == 1 {
		s := corrected[0]
		r.Then.Category, r.Then.Dims, r.Then.CashClass = s.Category, ruleCopyDims(s.Dims), s.CashClass
		return r, nil
	}
	tpl := &Template{ID: "tpl-" + ruleSlug(name), Name: name}
	var used Dec
	for i, s := range corrected {
		p := TemplatePart{Category: s.Category, Dims: ruleCopyDims(s.Dims), CashClass: s.CashClass, Memo: s.Memo}
		if i == len(corrected)-1 {
			p.Share = One - used
		} else if t.Amount != 0 {
			p.Share = s.Amount.Div(t.Amount)
			used += p.Share
		}
		tpl.Parts = append(tpl.Parts, p)
	}
	r.Then.TemplateID = tpl.ID
	return r, tpl
}

func ruleSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range quickFold(s) {
		if unicode.IsLetter(c) && c < 128 || unicode.IsDigit(c) {
			b.WriteRune(c)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "rule"
	}
	return out
}

// AccountNumberKeys are the normalised forms an account number is known
// by: the IBAN without spaces, and for a Czech IBAN also the local number
// "prefix-number/bank" without leading zeros, so "CZ65 0800 0000 1920
// 0014 5399" and "19-2000145399/0800" compare equal.
func AccountNumberKeys(s string) []string {
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	if s == "" {
		return nil
	}
	keys := []string{s}
	if len(s) == 24 && strings.HasPrefix(s, "CZ") && acctAllDigits(s[4:]) {
		keys = append(keys, acctCZLocal(s[8:14], s[14:24], s[4:8]))
	} else if num, bank, ok := strings.Cut(s, "/"); ok && acctAllDigits(bank) {
		prefix, n, hasPrefix := strings.Cut(num, "-")
		if !hasPrefix {
			prefix, n = "", num
		}
		if acctAllDigits(prefix) && acctAllDigits(n) {
			keys[0] = acctCZLocal(prefix, n, bank)
		}
	}
	return keys
}

func acctCZLocal(prefix, number, bank string) string {
	prefix = strings.TrimLeft(prefix, "0")
	number = strings.TrimLeft(number, "0")
	if prefix != "" {
		return prefix + "-" + number + "/" + bank
	}
	return number + "/" + bank
}

func acctAllDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// SameAccountNumber reports whether two account numbers (IBANs or Czech
// local numbers, in any spacing) name the same account.
func SameAccountNumber(a, b string) bool {
	ka, kb := AccountNumberKeys(a), AccountNumberKeys(b)
	for _, x := range ka {
		for _, y := range kb {
			if x == y {
				return true
			}
		}
	}
	return false
}

// quickFold is Fold with a fast path for plain ASCII text, which most
// bank lines are: rules and suggestions fold every line many times.
func quickFold(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return Fold(s)
		}
	}
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}
