package importer

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// camt.053 (ISO 20022 BankToCustomerStatement), versions .001.02 to
// .001.08. Struct tags carry no namespace, so encoding/xml matches the
// local names whatever version the namespace names.

type camtDoc struct {
	Stmts []camtStmt `xml:"BkToCstmrStmt>Stmt"`
}

type camtStmt struct {
	ID           string `xml:"Id"`
	ElctrncSeqNb string `xml:"ElctrncSeqNb"`
	FrDt         string `xml:"FrToDt>FrDtTm"`
	ToDt         string `xml:"FrToDt>ToDtTm"`
	Acct         struct {
		ID   camtAcctID `xml:"Id"`
		Ccy  string     `xml:"Ccy"`
		Nm   string     `xml:"Nm"`
		Ownr struct {
			Nm string `xml:"Nm"`
		} `xml:"Ownr"`
	} `xml:"Acct"`
	Bal  []camtBal  `xml:"Bal"`
	Ntry []camtNtry `xml:"Ntry"`
}

type camtAcctID struct {
	IBAN string `xml:"IBAN"`
	Othr string `xml:"Othr>Id"`
}

type camtAmt struct {
	Value string `xml:",chardata"`
	Ccy   string `xml:"Ccy,attr"`
}

type camtDate struct {
	Dt   string `xml:"Dt"`
	DtTm string `xml:"DtTm"`
}

func (d camtDate) date() string {
	if v, ok := isoDate(d.Dt); ok {
		return v
	}
	if v, ok := isoDate(d.DtTm); ok {
		return v
	}
	return ""
}

type camtBal struct {
	Cd        string   `xml:"Tp>CdOrPrtry>Cd"`
	Prtry     string   `xml:"Tp>CdOrPrtry>Prtry"`
	Amt       camtAmt  `xml:"Amt"`
	CdtDbtInd string   `xml:"CdtDbtInd"`
	Dt        camtDate `xml:"Dt"`
}

type camtNtry struct {
	NtryRef      string     `xml:"NtryRef"`
	Amt          camtAmt    `xml:"Amt"`
	CdtDbtInd    string     `xml:"CdtDbtInd"`
	RvslInd      string     `xml:"RvslInd"`
	Sts          camtStatus `xml:"Sts"`
	BookgDt      camtDate   `xml:"BookgDt"`
	ValDt        camtDate   `xml:"ValDt"`
	AcctSvcrRef  string     `xml:"AcctSvcrRef"`
	AmtDtls      camtAmtDtl `xml:"AmtDtls"`
	TxDtls       []camtTx   `xml:"NtryDtls>TxDtls"`
	AddtlNtryInf string     `xml:"AddtlNtryInf"`
}

// camtStatus is <Sts>BOOK</Sts> up to .001.06 and <Sts><Cd>BOOK</Cd></Sts> after.
type camtStatus struct {
	Text string `xml:",chardata"`
	Cd   string `xml:"Cd"`
}

func (s camtStatus) code() string {
	if c := strings.TrimSpace(s.Cd); c != "" {
		return c
	}
	return strings.TrimSpace(s.Text)
}

type camtAmtDtl struct {
	Instd struct {
		Amt     camtAmt     `xml:"Amt"`
		CcyXchg camtCcyXchg `xml:"CcyXchg"`
	} `xml:"InstdAmt"`
	Tx struct {
		Amt     camtAmt     `xml:"Amt"`
		CcyXchg camtCcyXchg `xml:"CcyXchg"`
	} `xml:"TxAmt"`
}

type camtCcyXchg struct {
	SrcCcy   string `xml:"SrcCcy"`
	TrgtCcy  string `xml:"TrgtCcy"`
	XchgRate string `xml:"XchgRate"`
}

type camtParty struct {
	Nm    string `xml:"Nm"`
	PtyNm string `xml:"Pty>Nm"` // .001.08 wraps the party
}

func (p camtParty) name() string {
	if p.Nm != "" {
		return p.Nm
	}
	return p.PtyNm
}

type camtAgent struct {
	BIC   string `xml:"FinInstnId>BIC"`
	BICFI string `xml:"FinInstnId>BICFI"`
	MmbID string `xml:"FinInstnId>ClrSysMmbId>MmbId"`
	Othr  string `xml:"FinInstnId>Othr>Id"`
}

type camtTx struct {
	Refs struct {
		MsgID       string `xml:"MsgId"`
		AcctSvcrRef string `xml:"AcctSvcrRef"`
		PmtInfID    string `xml:"PmtInfId"`
		InstrID     string `xml:"InstrId"`
		EndToEndID  string `xml:"EndToEndId"`
		TxID        string `xml:"TxId"`
	} `xml:"Refs"`
	Amt       camtAmt    `xml:"Amt"`
	CdtDbtInd string     `xml:"CdtDbtInd"`
	AmtDtls   camtAmtDtl `xml:"AmtDtls"`
	Parties   struct {
		Dbtr     camtParty  `xml:"Dbtr"`
		DbtrAcct camtAcctID `xml:"DbtrAcct>Id"`
		Cdtr     camtParty  `xml:"Cdtr"`
		CdtrAcct camtAcctID `xml:"CdtrAcct>Id"`
	} `xml:"RltdPties"`
	Agents struct {
		DbtrAgt camtAgent `xml:"DbtrAgt"`
		CdtrAgt camtAgent `xml:"CdtrAgt"`
	} `xml:"RltdAgts"`
	RmtInf struct {
		Ustrd []string `xml:"Ustrd"`
		Strd  []struct {
			Ref string `xml:"CdtrRefInf>Ref"`
		} `xml:"Strd"`
	} `xml:"RmtInf"`
	AddtlTxInf string `xml:"AddtlTxInf"`
}

func parseCAMT(data []byte) (Statement, error) {
	var doc camtDoc
	dec := xml.NewDecoder(bytes.NewReader(trimBOM(data)))
	dec.CharsetReader = charsetReader
	if err := dec.Decode(&doc); err != nil {
		return Statement{}, xmlError(data, err)
	}
	if len(doc.Stmts) == 0 {
		return Statement{}, errors.New("no <Stmt> element under <BkToCstmrStmt>: the file is not a camt.053 statement")
	}
	s := Statement{Parser: parserCAMT, Raw: map[string]string{}}
	var opened bool
	for si, st := range doc.Stmts {
		acct := st.Acct.ID.IBAN
		if acct == "" {
			acct = st.Acct.ID.Othr
		}
		if si == 0 {
			s.IBAN = strings.ReplaceAll(st.Acct.ID.IBAN, " ", "")
			s.Number = st.Acct.ID.Othr
			s.Currency = st.Acct.Ccy
			s.AccountName = st.Acct.Nm
			if s.AccountName == "" {
				s.AccountName = st.Acct.Ownr.Nm
			}
			s.Raw["stmt_id"] = st.ID
			s.Raw["seq"] = st.ElctrncSeqNb
		} else if strings.ReplaceAll(acct, " ", "") != firstNonEmpty(s.IBAN, s.Number) {
			return Statement{}, fmt.Errorf("statement %d is for account %s, the first one for %s: export one account per file", si+1, acct, firstNonEmpty(s.IBAN, s.Number))
		}
		if d, ok := isoDate(st.FrDt); ok && (s.From == "" || d < s.From) {
			s.From = d
		}
		if d, ok := isoDate(st.ToDt); ok && d > s.To {
			s.To = d
		}
		var opening, closing *camtBal
		for i := range st.Bal {
			b := &st.Bal[i]
			switch strings.ToUpper(strings.TrimSpace(firstNonEmpty(b.Cd, b.Prtry))) {
			case "OPBD":
				opening = b
			case "PRCD":
				if opening == nil {
					opening = b
				}
			case "CLBD":
				closing = b
			}
		}
		if opening != nil && closing != nil {
			o, err := camtSigned(opening.Amt, opening.CdtDbtInd)
			if err != nil {
				return Statement{}, fmt.Errorf("statement %d, opening balance: %w", si+1, err)
			}
			c, err := camtSigned(closing.Amt, closing.CdtDbtInd)
			if err != nil {
				return Statement{}, fmt.Errorf("statement %d, closing balance: %w", si+1, err)
			}
			if !opened {
				s.Opening, opened = o, true
			}
			s.Closing = c
			s.HasBalances = true
			if s.Currency == "" {
				s.Currency = opening.Amt.Ccy
			}
		} else if si == 0 && (opening != nil) != (closing != nil) {
			return Statement{}, fmt.Errorf("statement %d has only one of the opening (OPBD) and closing (CLBD) balances; both are needed to check the file", si+1)
		}
		for ni, n := range st.Ntry {
			rows, err := camtEntry(n, s.Currency)
			if err != nil {
				return Statement{}, fmt.Errorf("statement %d, entry %d (Ntry %s): %w", si+1, ni+1, firstNonEmpty(n.AcctSvcrRef, n.NtryRef), err)
			}
			s.Rows = append(s.Rows, rows...)
		}
	}
	s.Raw = compact(s.Raw)
	return s, nil
}

func camtSigned(a camtAmt, ind string) (fin.Dec, error) {
	v, err := fin.ParseDec(a.Value)
	if err != nil {
		return 0, fmt.Errorf("amount %q is not a number", a.Value)
	}
	switch strings.ToUpper(strings.TrimSpace(ind)) {
	case "CRDT":
		return v, nil
	case "DBIT":
		return -v, nil
	}
	return 0, fmt.Errorf("credit/debit indicator %q is neither CRDT nor DBIT", ind)
}

func camtEntry(n camtNtry, acctCcy string) ([]Row, error) {
	switch strings.ToUpper(n.Sts.code()) {
	case "PDNG", "INFO", "FUTR":
		// Pending and informational entries do not move the booked balance.
		return nil, nil
	}
	amt, err := camtSigned(n.Amt, n.CdtDbtInd)
	if err != nil {
		return nil, err
	}
	date := n.BookgDt.date()
	if date == "" {
		date = n.ValDt.date()
	}
	if date == "" {
		return nil, errors.New("no booking date (BookgDt) or value date (ValDt)")
	}
	ccy := firstNonEmpty(n.Amt.Ccy, acctCcy)
	base := Row{
		BankID:    firstNonEmpty(n.AcctSvcrRef, n.NtryRef),
		Date:      date,
		ValueDate: n.ValDt.date(),
		Currency:  ccy,
		Raw: map[string]string{
			"NtryRef":      n.NtryRef,
			"AcctSvcrRef":  n.AcctSvcrRef,
			"Amt":          n.Amt.Value,
			"CdtDbtInd":    n.CdtDbtInd,
			"RvslInd":      n.RvslInd,
			"AddtlNtryInf": n.AddtlNtryInf,
		},
	}
	// A batch entry is split into its transactions when their amounts add
	// up to the entry; otherwise the entry stays one row, described by its
	// first transaction.
	if len(n.TxDtls) > 1 {
		var sum fin.Dec
		parts := make([]fin.Dec, len(n.TxDtls))
		ok := true
		for i, tx := range n.TxDtls {
			if tx.Amt.Value == "" {
				ok = false
				break
			}
			ind := firstNonEmpty(tx.CdtDbtInd, n.CdtDbtInd)
			v, err := camtSigned(tx.Amt, ind)
			if err != nil {
				ok = false
				break
			}
			parts[i] = v
			sum += v
		}
		if ok && sum == amt {
			rows := make([]Row, 0, len(n.TxDtls))
			for i, tx := range n.TxDtls {
				r := base
				r.Raw = copyMap(base.Raw)
				r.Amount = parts[i]
				r.Currency = firstNonEmpty(tx.Amt.Ccy, ccy)
				camtFillTx(&r, tx, n, parts[i].Sign() > 0)
				if tx.Refs.AcctSvcrRef != "" && tx.Refs.AcctSvcrRef != base.BankID {
					r.BankID = tx.Refs.AcctSvcrRef
				} else {
					r.BankID = fmt.Sprintf("%s#%d", base.BankID, i+1)
				}
				r.Raw = compact(r.Raw)
				rows = append(rows, r)
			}
			return rows, nil
		}
	}
	r := base
	r.Amount = amt
	var tx camtTx
	if len(n.TxDtls) > 0 {
		tx = n.TxDtls[0]
	}
	if r.BankID == "" {
		r.BankID = tx.Refs.AcctSvcrRef
	}
	camtFillTx(&r, tx, n, amt.Sign() > 0)
	r.Raw = compact(r.Raw)
	return []Row{r}, nil
}

func camtFillTx(r *Row, tx camtTx, n camtNtry, credit bool) {
	e2e := strings.TrimSpace(tx.Refs.EndToEndID)
	if strings.EqualFold(e2e, "NOTPROVIDED") {
		e2e = ""
	}
	var strd []string
	for _, s := range tx.RmtInf.Strd {
		if s.Ref != "" {
			strd = append(strd, s.Ref)
		}
	}
	ustrd := strings.Join(tx.RmtInf.Ustrd, " ")
	r.Reference = e2e
	if r.Reference == "" && len(strd) > 0 {
		r.Reference = strd[0]
	}
	r.Description = joinText(ustrd, tx.AddtlTxInf, n.AddtlNtryInf)
	r.VS, r.KS, r.SS = symbols(e2e, strings.Join(strd, " "), ustrd, tx.Refs.InstrID, tx.AddtlTxInf, n.AddtlNtryInf)
	// A Czech structured reference is often the bare VS.
	if r.VS == "" && len(strd) > 0 && isDigits(strd[0]) && len(strd[0]) <= 10 {
		r.VS = normSymbol(strd[0])
	}
	party, acct, agent := tx.Parties.Cdtr, tx.Parties.CdtrAcct, tx.Agents.CdtrAgt
	if credit {
		party, acct, agent = tx.Parties.Dbtr, tx.Parties.DbtrAcct, tx.Agents.DbtrAgt
	}
	r.Counterparty = strings.TrimSpace(party.name())
	switch {
	case acct.IBAN != "":
		r.CounterpartyAccount = strings.ReplaceAll(acct.IBAN, " ", "")
	case acct.Othr != "":
		r.CounterpartyAccount = acct.Othr
		if code := strings.TrimSpace(agent.MmbID); len(code) == 4 && isDigits(code) && !strings.Contains(acct.Othr, "/") {
			r.CounterpartyAccount += "/" + code
		}
	}
	// The instructed amount when the bank converted it.
	ins := n.AmtDtls.Instd
	if tx.AmtDtls.Instd.Amt.Value != "" {
		ins = tx.AmtDtls.Instd
	}
	if ins.Amt.Value != "" && ins.Amt.Ccy != "" && ins.Amt.Ccy != r.Currency {
		if v, err := fin.ParseDec(ins.Amt.Value); err == nil {
			if r.Amount < 0 {
				v = -v
			}
			r.OrigAmount, r.OrigCurrency = v, ins.Amt.Ccy
		}
		if rate, err := fin.ParseDec(ins.CcyXchg.XchgRate); err == nil {
			r.FXRate = rate
		}
	}
	if r.FXRate == 0 {
		for _, x := range []camtCcyXchg{tx.AmtDtls.Tx.CcyXchg, n.AmtDtls.Tx.CcyXchg} {
			if rate, err := fin.ParseDec(x.XchgRate); err == nil && rate != 0 && r.OrigCurrency != "" {
				r.FXRate = rate
				break
			}
		}
	}
	for k, v := range map[string]string{
		"EndToEndId": e2e, "InstrId": tx.Refs.InstrID, "TxId": tx.Refs.TxID, "TxAcctSvcrRef": tx.Refs.AcctSvcrRef,
		"Ustrd": ustrd, "Strd": strings.Join(strd, " "), "AddtlTxInf": tx.AddtlTxInf,
		"TxAmt": tx.Amt.Value, "Dbtr": tx.Parties.Dbtr.name(), "Cdtr": tx.Parties.Cdtr.name(),
		"DbtrAcct": firstNonEmpty(tx.Parties.DbtrAcct.IBAN, tx.Parties.DbtrAcct.Othr),
		"CdtrAcct": firstNonEmpty(tx.Parties.CdtrAcct.IBAN, tx.Parties.CdtrAcct.Othr),
		"InstdAmt": ins.Amt.Value, "InstdCcy": ins.Amt.Ccy, "XchgRate": ins.CcyXchg.XchgRate,
	} {
		r.Raw[k] = v
	}
}

// xmlError names the line of an XML syntax error.
func xmlError(data []byte, err error) error {
	var se *xml.SyntaxError
	if errors.As(err, &se) {
		return fmt.Errorf("the XML is malformed at line %d: %s", se.Line, se.Msg)
	}
	return fmt.Errorf("the XML cannot be read: %w", err)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
