package fin

import "strings"

// Month is the "YYYY-MM" of a "YYYY-MM-DD" date.
func Month(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return date
}

// SplitIn converts a split's amount (payment currency) into the
// transaction's entity currency or USD in proportion, so that the parts of
// a converted transaction always sum to its converted total: the last
// split takes the rounding remainder.
func SplitIn(t Txn, i int, total Dec) Dec {
	if len(t.Splits) == 0 || i < 0 || i >= len(t.Splits) {
		return 0
	}
	if t.Amount == 0 {
		return 0
	}
	if i == len(t.Splits)-1 {
		var used Dec
		for j := 0; j < i; j++ {
			used += total.MulRat(int64(t.Splits[j].Amount), int64(t.Amount))
		}
		return total - used
	}
	return total.MulRat(int64(t.Splits[i].Amount), int64(t.Amount))
}

// SplitUSD is the USD value of split i.
func SplitUSD(t Txn, i int) Dec { return SplitIn(t, i, t.USDAmount) }

// SplitEntity is the entity-currency value of split i.
func SplitEntity(t Txn, i int) Dec { return SplitIn(t, i, t.EntityAmount) }

// Index maps ids to positions for quick lookups.
func Index[T any](xs []T, id func(T) string) map[string]int {
	m := make(map[string]int, len(xs))
	for i, x := range xs {
		m[id(x)] = i
	}
	return m
}

// CategoryKind is the kind of a category, walking up to the first parent
// that has one; "" when unknown.
func CategoryKind(cats []Category, id string) string {
	idx := Index(cats, func(c Category) string { return c.ID })
	for range 32 {
		i, ok := idx[id]
		if !ok {
			return ""
		}
		if cats[i].Kind != "" {
			return cats[i].Kind
		}
		id = cats[i].Parent
	}
	return ""
}

// Fold lower-cases s and drops diacritics, for matching bank texts
// ("ČEZ Prodej" matches "cez prodej").
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := fold[r]; ok {
			b.WriteString(f)
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var fold = map[rune]string{
	'á': "a", 'ä': "a", 'à': "a", 'â': "a", 'ã': "a", 'å': "a", 'ą': "a",
	'č': "c", 'ć': "c", 'ç': "c", 'ď': "d", 'é': "e", 'ě': "e", 'ë': "e", 'è': "e", 'ê': "e", 'ę': "e",
	'í': "i", 'ï': "i", 'ì': "i", 'î': "i", 'ľ': "l", 'ĺ': "l", 'ł': "l", 'ň': "n", 'ń': "n", 'ñ': "n",
	'ó': "o", 'ö': "o", 'ò': "o", 'ô': "o", 'õ': "o", 'ő': "o", 'ø': "o", 'ř': "r", 'ŕ': "r",
	'š': "s", 'ś': "s", 'ß': "ss", 'ť': "t", 'ú': "u", 'ů': "u", 'ü': "u", 'ù': "u", 'û': "u", 'ű': "u",
	'ý': "y", 'ÿ': "y", 'ž': "z", 'ź': "z", 'ż': "z",
}
