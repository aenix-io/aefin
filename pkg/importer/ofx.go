package importer

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aenix-io/aefin/pkg/fin"
)

// OFX 1.x (SGML: leaf elements have no closing tag) and 2.x (XML). One
// tolerant reader builds a tree for both: an element followed by text is a
// leaf, an element followed by another tag is an aggregate closed by its
// end tag.

type ofxNode struct {
	name     string
	value    string
	children []*ofxNode
	parent   *ofxNode
}

func (n *ofxNode) child(name string) *ofxNode {
	for _, c := range n.children {
		if c.name == name {
			return c
		}
	}
	return nil
}

// get follows a path of child names and returns the leaf value.
func (n *ofxNode) get(path ...string) string {
	cur := n
	for _, p := range path {
		if cur = cur.child(p); cur == nil {
			return ""
		}
	}
	return strings.TrimSpace(cur.value)
}

func (n *ofxNode) findAll(name string, out *[]*ofxNode) {
	for _, c := range n.children {
		if c.name == name {
			*out = append(*out, c)
		}
		c.findAll(name, out)
	}
}

var ofxEntities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&nbsp;", " ")

func ofxParseTree(text string) (*ofxNode, error) {
	start := strings.Index(text, "<OFX>")
	if start < 0 {
		start = strings.Index(strings.ToUpper(text), "<OFX>")
	}
	if start < 0 {
		return nil, errors.New("no <OFX> element: the file is not OFX")
	}
	lineAt := func(pos int) int { return strings.Count(text[:pos], "\n") + 1 }
	root := &ofxNode{name: "#root"}
	cur := root
	i := start
	for i < len(text) {
		lt := strings.IndexByte(text[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		gt := strings.IndexByte(text[i:], '>')
		if gt < 0 {
			return nil, fmt.Errorf("line %d: a tag is not closed with '>'", lineAt(i))
		}
		tag := strings.TrimSpace(text[i+1 : i+gt])
		i += gt + 1
		if tag == "" || strings.HasPrefix(tag, "?") || strings.HasPrefix(tag, "!") {
			continue
		}
		if strings.HasPrefix(tag, "/") {
			name := strings.ToUpper(strings.TrimSpace(tag[1:]))
			// Close up to the matching aggregate; a closing tag of a leaf
			// (OFX 2.x) was consumed with the leaf, so an unmatched one is
			// ignored.
			for n := cur; n != nil; n = n.parent {
				if n.name == name {
					cur = n.parent
					break
				}
			}
			if cur == nil {
				cur = root
			}
			continue
		}
		name := strings.ToUpper(strings.Fields(tag)[0])
		selfClosing := strings.HasSuffix(tag, "/")
		name = strings.TrimSuffix(name, "/")
		next := strings.IndexByte(text[i:], '<')
		var val string
		if next < 0 {
			val = text[i:]
		} else {
			val = text[i : i+next]
		}
		node := &ofxNode{name: name, parent: cur}
		cur.children = append(cur.children, node)
		if selfClosing {
			continue
		}
		if strings.TrimSpace(val) != "" {
			node.value = ofxEntities.Replace(strings.TrimSpace(val))
			i += len(val)
			// Consume the leaf's own closing tag (OFX 2.x).
			closing := "</" + name + ">"
			if strings.HasPrefix(strings.ToUpper(text[i:min(len(text), i+len(closing))]), closing) {
				i += len(closing)
			}
			continue
		}
		cur = node
	}
	return root, nil
}

func parseOFX(data []byte) (Statement, error) {
	data = trimBOM(data)
	enc := ""
	if !utf8.Valid(data) {
		enc = "windows-1252"
		if strings.Contains(string(data[:min(len(data), 400)]), "CHARSET:1250") {
			enc = "windows-1250"
		}
	}
	text, err := decodeText(data, enc)
	if err != nil {
		return Statement{}, err
	}
	root, err := ofxParseTree(text)
	if err != nil {
		return Statement{}, err
	}
	var stmts []*ofxNode
	root.findAll("STMTRS", &stmts)
	root.findAll("CCSTMTRS", &stmts)
	if len(stmts) == 0 {
		return Statement{}, errors.New("no <STMTRS> or <CCSTMTRS> element: the file has no bank or card statement")
	}
	s := Statement{Parser: parserOFX, Raw: map[string]string{}}
	var ledger *ofxNode
	for si, st := range stmts {
		acct := st.child("BANKACCTFROM")
		if acct == nil {
			acct = st.child("CCACCTFROM")
		}
		var number, bank string
		if acct != nil {
			number, bank = acct.get("ACCTID"), acct.get("BANKID")
		}
		if si == 0 {
			s.Number, s.BankCode = number, bank
			s.Currency = st.get("CURDEF")
			if acct != nil {
				s.Raw["acct_type"] = acct.get("ACCTTYPE")
			}
		} else if number != s.Number {
			return Statement{}, fmt.Errorf("the file has statements for accounts %s and %s: export one account per file", s.Number, number)
		}
		list := st.child("BANKTRANLIST")
		if list != nil {
			if d := ofxDate(list.get("DTSTART")); d != "" && (s.From == "" || d < s.From) {
				s.From = d
			}
			if d := ofxDate(list.get("DTEND")); d > s.To {
				s.To = d
			}
			for ti, tn := range list.children {
				if tn.name != "STMTTRN" {
					continue
				}
				r, err := ofxRow(tn, s.Currency)
				if err != nil {
					return Statement{}, fmt.Errorf("transaction %d (FITID %s): %w", ti+1, tn.get("FITID"), err)
				}
				s.Rows = append(s.Rows, r)
			}
		}
		if lb := st.child("LEDGERBAL"); lb != nil {
			ledger = lb
		}
	}
	// OFX states only the closing (ledger) balance; the opening is that
	// minus the movements in the file.
	if ledger != nil && ledger.get("BALAMT") != "" {
		c, err := fin.ParseLocaleDec(ledger.get("BALAMT"), '.')
		if err != nil {
			return Statement{}, fmt.Errorf("LEDGERBAL/BALAMT %q is not a number", ledger.get("BALAMT"))
		}
		s.HasBalances = true
		s.Closing = c
		s.Opening = c - s.Movements()
		s.Raw["opening"] = "derived"
		s.Raw["ledger_date"] = ofxDate(ledger.get("DTASOF"))
	}
	s.Raw = compact(s.Raw)
	return s, nil
}

// ofxDate turns "20261105120000.000[-5:EST]" into "2026-11-05".
func ofxDate(v string) string {
	if len(v) < 8 || !isDigits(v[:8]) {
		return ""
	}
	d, ok := isoDate(v[:4] + "-" + v[4:6] + "-" + v[6:8])
	if !ok {
		return ""
	}
	return d
}

func ofxRow(n *ofxNode, curdef string) (Row, error) {
	amt, err := fin.ParseLocaleDec(n.get("TRNAMT"), '.')
	if err != nil {
		return Row{}, fmt.Errorf("TRNAMT %q is not a number", n.get("TRNAMT"))
	}
	date := ofxDate(n.get("DTPOSTED"))
	if date == "" {
		return Row{}, fmt.Errorf("DTPOSTED %q is not a date", n.get("DTPOSTED"))
	}
	r := Row{
		BankID:      n.get("FITID"),
		Reference:   firstNonEmpty(n.get("REFNUM"), n.get("CHECKNUM")),
		Date:        date,
		ValueDate:   ofxDate(n.get("DTAVAIL")),
		Amount:      amt,
		Currency:    curdef,
		Description: n.get("MEMO"),
		Raw:         map[string]string{},
	}
	if r.BankID == "" {
		return Row{}, errors.New("FITID (the bank's transaction id) is missing")
	}
	r.Counterparty = firstNonEmpty(n.get("NAME"), n.get("PAYEE", "NAME"))
	if to := n.child("BANKACCTTO"); to != nil {
		r.CounterpartyAccount = to.get("ACCTID")
		if b := to.get("BANKID"); b != "" && r.CounterpartyAccount != "" {
			r.CounterpartyAccount += "/" + b
		}
	}
	// CURRENCY: the amounts are in CURSYM, CURRATE converts them to CURDEF.
	// ORIGCURRENCY: the amounts are already in CURDEF, CURSYM was the
	// original currency.
	if c := n.child("CURRENCY"); c != nil {
		rate, rerr := fin.ParseLocaleDec(c.get("CURRATE"), '.')
		if sym := c.get("CURSYM"); sym != "" && sym != curdef && rerr == nil && rate != 0 {
			r.OrigAmount, r.OrigCurrency, r.FXRate = amt, sym, rate
			r.Amount = amt.Mul(rate).Round(2)
			r.Raw["amount"] = "converted"
		}
	} else if c := n.child("ORIGCURRENCY"); c != nil {
		rate, rerr := fin.ParseLocaleDec(c.get("CURRATE"), '.')
		if sym := c.get("CURSYM"); sym != "" && sym != curdef && rerr == nil && rate != 0 {
			r.OrigCurrency, r.FXRate = sym, rate
			r.OrigAmount = amt.Div(rate).Round(2)
			r.Raw["orig_amount"] = "derived"
		}
	}
	for _, c := range n.children {
		if c.value != "" {
			r.Raw[c.name] = c.value
		}
	}
	r.VS, r.KS, r.SS = symbols(r.Description, r.Reference)
	r.Raw = compact(r.Raw)
	return r, nil
}
