package report

import (
	"strconv"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// plural writes a count with its noun in agreement: "1 invoice",
// "2 invoices".
func plural(n int, one, many string) string {
	if n == 1 || n == -1 {
		return strconv.Itoa(n) + " " + one
	}
	return strconv.Itoa(n) + " " + many
}

// moneyPrefix are the currencies written before the amount, as the
// interface writes them (web/src/fmt.ts money).
var moneyPrefix = map[string]string{"USD": "$", "EUR": "€", "GBP": "£"}

// moneyText writes an amount with its currency and two decimals, the way
// the interface does: "$1,234.50", "−€12.00", "12,500.00 CZK".
func moneyText(v Dec, cur string) string {
	cur = strings.ToUpper(cur)
	s := v.Abs().Fixed(2)
	intPart, frac, _ := strings.Cut(s, ".")
	var groups []string
	for len(intPart) > 3 {
		groups = append([]string{intPart[len(intPart)-3:]}, groups...)
		intPart = intPart[:len(intPart)-3]
	}
	groups = append([]string{intPart}, groups...)
	body := strings.Join(groups, ",") + "." + frac
	sign := ""
	if v.Round(2) < 0 {
		sign = "−"
	}
	if p, ok := moneyPrefix[cur]; ok {
		return sign + p + body
	}
	if cur == "" {
		return sign + body
	}
	return sign + body + " " + cur
}

// customerName names an MRR customer key: a customer value, or "cp:<id>"
// for a counterparty with no customer.
func (c *ctx) customerName(cu string) string {
	if id, ok := strings.CutPrefix(cu, "cp:"); ok {
		if cp, ok := c.cps[id]; ok && cp.Name != "" {
			return cp.Name
		}
		return "a customer with no name"
	}
	return c.dimName(fin.DimCustomer, cu)
}
