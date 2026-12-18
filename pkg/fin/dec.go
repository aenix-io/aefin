// Package fin is aefin's domain: the records of the finance repository and
// the pure rules over them (dedupe, pairing, suggestions, splits, chains,
// FX, the month close). Side effects live in internal/*.
package fin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Dec is a fixed-point decimal with 8 places, stored as an int64 count of
// 1e-8 units. It holds money in any fiat currency and crypto quantities
// down to the satoshi, up to about 92 billion units, and it is exact:
// sums of statement lines never drift as floats do. It is written to YAML
// and JSON as a decimal string ("-1234.5").
type Dec int64

// Places is the number of decimal places a Dec keeps.
const Places = 8

// One is the Dec 1.
const One Dec = 100_000_000

// ErrDec is returned for text that is not a decimal number.
var ErrDec = errors.New("not a decimal number")

// D builds a Dec from an integer number of units.
func D(units int64) Dec { return Dec(units) * One }

// MustDec parses s and panics on error; for tests and constants.
func MustDec(s string) Dec {
	d, err := ParseDec(s)
	if err != nil {
		panic(err)
	}
	return d
}

// ParseDec reads a canonical decimal: an optional sign, digits, and an
// optional point with up to 8 digits ("-1234.56", "+0.5", "12"). Digits
// beyond the 8th place are rounded half away from zero. Locale forms with
// thousands separators or a decimal comma are the importers' job
// (ParseLocaleDec).
func ParseDec(s string) (Dec, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, ErrDec
	}
	neg := false
	switch s[0] {
	case '-':
		neg, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	intPart, frac, hasPoint := strings.Cut(s, ".")
	if intPart == "" && frac == "" || hasPoint && frac == "" && intPart == "" {
		return 0, ErrDec
	}
	for _, part := range []string{intPart, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, ErrDec
			}
		}
	}
	if intPart == "" {
		intPart = "0"
	}
	roundUp := false
	if len(frac) > Places {
		roundUp = frac[Places] >= '5'
		frac = frac[:Places]
	}
	frac += strings.Repeat("0", Places-len(frac))
	i, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil || i > int64(maxUnits) {
		return 0, ErrDec
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := i*int64(One) + f
	if roundUp {
		v++
	}
	if neg {
		v = -v
	}
	return Dec(v), nil
}

const maxUnits = (1<<63 - 1) / int64(One)

// ParseLocaleDec reads a number written with the given decimal separator
// (',' or '.'), ignoring spaces, non-breaking spaces, apostrophes and the
// other separator used for thousands. A trailing minus ("123.45-") and
// parentheses ("(123.45)") mean a negative number.
func ParseLocaleDec(s string, decimal rune) (Dec, error) {
	s = strings.TrimSpace(s)
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, s[1:len(s)-1]
	}
	if strings.HasSuffix(s, "-") {
		neg, s = true, strings.TrimSuffix(s, "-")
	}
	var b strings.Builder
	for _, c := range s {
		switch {
		case c == decimal:
			b.WriteByte('.')
		case c >= '0' && c <= '9', c == '-', c == '+':
			b.WriteRune(c)
		case c == ' ', c == '\u00a0', c == '\u202f', c == '\'', c == ',', c == '.':
			// a thousands separator
		default:
			return 0, ErrDec
		}
	}
	d, err := ParseDec(b.String())
	if err != nil {
		return 0, err
	}
	if neg {
		d = -d
	}
	return d, nil
}

// String writes the number with at least two decimal places and no
// trailing zeros beyond them: "1234.50", "-0.12345", "7.00".
func (d Dec) String() string {
	v := int64(d)
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	i, f := v/int64(One), v%int64(One)
	fs := fmt.Sprintf("%08d", f)
	fs = strings.TrimRight(fs, "0")
	for len(fs) < 2 {
		fs += "0"
	}
	return sign + strconv.FormatInt(i, 10) + "." + fs
}

// Fixed writes the number rounded to places decimals ("1234.50" for 2).
func (d Dec) Fixed(places int) string {
	r := d.Round(places)
	s := r.String()
	i, f, _ := strings.Cut(s, ".")
	if places == 0 {
		return i
	}
	for len(f) < places {
		f += "0"
	}
	return i + "." + f[:places]
}

// Float is the number as a float64, for charts only.
func (d Dec) Float() float64 { return float64(d) / float64(One) }

// IsZero reports d == 0.
func (d Dec) IsZero() bool { return d == 0 }

// Sign is -1, 0 or 1.
func (d Dec) Sign() int {
	switch {
	case d < 0:
		return -1
	case d > 0:
		return 1
	}
	return 0
}

// Neg is -d.
func (d Dec) Neg() Dec { return -d }

// Abs is |d|.
func (d Dec) Abs() Dec {
	if d < 0 {
		return -d
	}
	return d
}

// Round rounds to places decimals (0..8), half away from zero.
func (d Dec) Round(places int) Dec {
	if places >= Places {
		return d
	}
	if places < 0 {
		places = 0
	}
	unit := int64(1)
	for range Places - places {
		unit *= 10
	}
	v := int64(d)
	q, r := v/unit, v%unit
	if r*2 >= unit {
		q++
	} else if r*2 <= -unit {
		q--
	}
	return Dec(q * unit)
}

// Mul is d × o, rounded half away from zero to 8 places. It goes through
// big integers, so a large amount times a rate never overflows midway.
func (d Dec) Mul(o Dec) Dec {
	p := new(big.Int).Mul(big.NewInt(int64(d)), big.NewInt(int64(o)))
	return Dec(divRound(p, big.NewInt(int64(One))))
}

// Div is d ÷ o, rounded half away from zero to 8 places; 0 when o is 0.
func (d Dec) Div(o Dec) Dec {
	if o == 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(int64(d)), big.NewInt(int64(One)))
	return Dec(divRound(p, big.NewInt(int64(o))))
}

// MulRat is d × num ÷ den in one rounding step (shares of a split).
func (d Dec) MulRat(num, den int64) Dec {
	if den == 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(int64(d)), big.NewInt(num))
	return Dec(divRound(p, big.NewInt(den)))
}

func divRound(n, m *big.Int) int64 {
	neg := (n.Sign() < 0) != (m.Sign() < 0)
	a := new(big.Int).Abs(n)
	b := new(big.Int).Abs(m)
	q, r := new(big.Int).QuoRem(a, b, new(big.Int))
	if new(big.Int).Mul(r, big.NewInt(2)).Cmp(b) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}

// Sum adds the numbers.
func Sum(xs ...Dec) Dec {
	var s Dec
	for _, x := range xs {
		s += x
	}
	return s
}

// MarshalJSON writes the decimal string.
func (d Dec) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts a decimal string or a JSON number.
func (d *Dec) UnmarshalJSON(b []byte) error {
	s := string(b)
	if s == "null" {
		*d = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
	}
	v, err := ParseDec(s)
	if err != nil {
		return fmt.Errorf("%q: %w", s, err)
	}
	*d = v
	return nil
}

// MarshalYAML writes the decimal string.
func (d Dec) MarshalYAML() (any, error) { return d.String(), nil }

// UnmarshalYAML accepts a decimal string or a number.
func (d *Dec) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDec(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %q: %w", n.Line, n.Value, err)
	}
	*d = v
	return nil
}
