package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/importer"
)

// RateFetcher fetches official rates.
type RateFetcher interface {
	Fetch(ctx context.Context, source, from, to string) ([]fin.Rate, error)
}

// SniffResult is what a file looks like before it is imported.
type SniffResult struct {
	Format       string               `json:"format"`
	AccountGuess string               `json:"account_guess"`
	Accounts     []string             `json:"accounts"`
	Mapping      *importer.CSVMapping `json:"mapping,omitempty"`
	Headers      []string             `json:"headers,omitempty"`
	Rows         [][]string           `json:"rows,omitempty"`
	From         string               `json:"from"`
	To           string               `json:"to"`
	Count        int                  `json:"count"`
	Currency     string               `json:"currency"`
	Problem      string               `json:"problem,omitempty"`
}

// Sniff detects a file's format and account.
func (s *Service) Sniff(v Visitor, name string, data []byte) (SniffResult, error) {
	if err := v.canEdit(); err != nil {
		return SniffResult{}, err
	}
	d := s.store.Data()
	out := SniffResult{Format: importer.Detect(name, data)}
	switch out.Format {
	case "":
		return out, invalid("aefin does not recognise this file. Statements come as camt.053, Fio JSON, Wise CSV, ABO/GPC, MT940, OFX, CSV or PDF.")
	case fin.FormatPDF:
		out.Problem = "Claude reads PDF statements: ask Claude to import this file."
		return out, nil
	case fin.FormatISDOC:
		out.Problem = "This is an invoice. Upload it under Invoices."
		return out, nil
	case fin.FormatCSV:
		m, headers, rows, err := importer.Sniff(data)
		if err != nil {
			return out, invalid("%s", err.Error())
		}
		out.Mapping, out.Headers, out.Rows = &m, headers, rows
		st, err := importer.Parse(fin.FormatCSV, data, &m)
		if err == nil {
			out.From, out.To, out.Count, out.Currency = st.From, st.To, len(st.Rows), st.Currency
		} else {
			out.Problem = err.Error()
		}
	default:
		st, err := importer.Parse(out.Format, data, nil)
		if err != nil {
			return out, invalid("%s", err.Error())
		}
		out.From, out.To, out.Count, out.Currency = st.From, st.To, len(st.Rows), st.Currency
		out.Accounts = matchAccounts(&d, st)
		if len(out.Accounts) == 1 {
			out.AccountGuess = out.Accounts[0]
		}
	}
	if out.AccountGuess == "" {
		for _, a := range d.Accounts {
			if !a.Archived && (out.Currency == "" || a.Currency == out.Currency) {
				out.Accounts = append(out.Accounts, a.ID)
			}
		}
	}
	return out, nil
}

// matchAccounts finds the own accounts a statement names.
func matchAccounts(d *fin.Dataset, st importer.Statement) []string {
	var out []string
	norm := func(s string) string {
		return strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "-", ""))
	}
	for _, a := range d.Accounts {
		switch {
		case st.IBAN != "" && a.IBAN != "" && norm(a.IBAN) == norm(st.IBAN):
		case st.Number != "" && a.Number != "" && accountNumberMatch(a.Number, st.Number, st.BankCode):
		default:
			continue
		}
		if st.Currency != "" && a.Currency != st.Currency {
			continue
		}
		out = append(out, a.ID)
	}
	return out
}

func accountNumberMatch(ours, theirs, bank string) bool {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, " ", "")
		s = strings.TrimLeft(s, "0")
		return s
	}
	o, ob, _ := strings.Cut(clean(ours), "/")
	t, tb, _ := strings.Cut(clean(theirs), "/")
	if tb == "" {
		tb = bank
	}
	return strings.TrimLeft(o, "0") == strings.TrimLeft(t, "0") && (ob == "" || tb == "" || ob == tb)
}

// ImportResult is what an import did.
type ImportResult struct {
	Import     fin.Import `json:"import"`
	Added      []fin.Txn  `json:"added"`
	Duplicates int        `json:"duplicates"`
	Undo       string     `json:"undo"`
}

// ImportRequest is an uploaded statement.
type ImportRequest struct {
	FileName string
	Data     []byte
	Account  string
	Format   string
	Mapping  *importer.CSVMapping
}

// Import parses a statement file and adds its new lines.
func (s *Service) Import(ctx context.Context, v Visitor, r ImportRequest) (ImportResult, error) {
	if err := v.canEdit(); err != nil {
		return ImportResult{}, err
	}
	format := r.Format
	if format == "" {
		format = importer.Detect(r.FileName, r.Data)
	}
	switch format {
	case "":
		return ImportResult{}, invalid("aefin does not recognise this file. Statements come as camt.053, Fio JSON, Wise CSV, ABO/GPC, MT940, OFX, CSV or PDF.")
	case fin.FormatPDF:
		return ImportResult{}, fail(422, "needsClaude", "Claude reads PDF statements: ask Claude to import this file.")
	case fin.FormatISDOC:
		return ImportResult{}, fail(422, "isInvoice", "This is an invoice. Upload it under Invoices.")
	}
	st, err := importer.Parse(format, r.Data, r.Mapping)
	if err != nil {
		return ImportResult{}, invalid("%s", err.Error())
	}
	sha, _, err := s.blobs.Put(bytes.NewReader(r.Data), int64(len(r.Data))+1)
	if err != nil {
		return ImportResult{}, fail(500, "fileFailed", "The file could not be stored. Try again.")
	}
	doc := fin.Document{ID: NewID("d_"), Kind: fin.DocStatement, FileName: r.FileName, SHA: sha, Size: int64(len(r.Data)), Mime: mimeOf(r.FileName), By: v.Login, At: s.stamp()}
	return s.importStatement(ctx, v, st, r.Account, &doc)
}

// RowsRequest is a statement Claude read from a PDF.
type RowsRequest struct {
	Account  string         `json:"account"`
	FileDoc  string         `json:"file_doc"`
	FileName string         `json:"file_name"`
	From     string         `json:"from"`
	To       string         `json:"to"`
	Opening  fin.Dec        `json:"opening"`
	Closing  fin.Dec        `json:"closing"`
	Currency string         `json:"currency"`
	Rows     []importer.Row `json:"rows"`
}

// ImportRows imports rows read from a PDF; the balance check applies as
// to any statement.
func (s *Service) ImportRows(ctx context.Context, v Visitor, r RowsRequest) (ImportResult, error) {
	if err := v.canEdit(); err != nil {
		return ImportResult{}, err
	}
	st := importer.Statement{Format: fin.FormatPDF, Parser: "pdf-claude/1", Currency: r.Currency, From: r.From, To: r.To,
		HasBalances: true, Opening: r.Opening, Closing: r.Closing, Rows: r.Rows}
	var doc *fin.Document
	if r.FileDoc != "" {
		d := s.store.Data()
		for _, x := range d.Documents {
			if x.ID == r.FileDoc {
				c := x
				doc = &c
				break
			}
		}
		if doc == nil {
			return ImportResult{}, notFound("document", r.FileDoc)
		}
		doc.ID = "" // already stored
	}
	return s.importStatement(ctx, v, st, r.Account, doc)
}

func (s *Service) importStatement(ctx context.Context, v Visitor, st importer.Statement, accountID string, doc *fin.Document) (ImportResult, error) {
	d0 := s.store.Data()
	if accountID == "" {
		ids := matchAccounts(&d0, st)
		if len(ids) != 1 {
			e := fail(422, "pickAccount", "aefin cannot tell which account this statement is for. Pick the account.")
			e.Extra = map[string]any{"accounts": ids}
			return ImportResult{}, e
		}
		accountID = ids[0]
	}
	acc, ok := newIndex(&d0).Account(accountID)
	if !ok {
		return ImportResult{}, notFound("account", accountID)
	}
	if st.Currency == "" {
		st.Currency = acc.Currency
	}
	if st.Currency != acc.Currency {
		return ImportResult{}, invalid("The statement is in %s and the account %s is in %s. Pick the account in %s.", st.Currency, acc.Name, acc.Currency, st.Currency)
	}
	for i := range st.Rows {
		if st.Rows[i].Currency == "" {
			st.Rows[i].Currency = st.Currency
		}
	}
	if st.From == "" || st.To == "" {
		for _, r := range st.Rows {
			if st.From == "" || r.Date < st.From {
				st.From = r.Date
			}
			if r.Date > st.To {
				st.To = r.Date
			}
		}
	}
	imp := fin.Import{ID: NewID("i_"), AccountID: acc.ID, EntityID: acc.EntityID, Format: st.Format, Parser: st.Parser,
		From: st.From, To: st.To, Currency: st.Currency, HasBalances: st.HasBalances, Opening: st.Opening, Closing: st.Closing,
		Rows: len(st.Rows), By: v.Login, At: s.stamp()}
	for _, r := range st.Rows {
		imp.Movements += r.Amount
	}
	if doc != nil {
		imp.FileName, imp.FileSHA = doc.FileName, doc.SHA
		imp.DocID = doc.ID
	}
	if err := st.Validate(); err != nil {
		imp.Status, imp.Problem = fin.ImportRejected, err.Error()
		ws := []store.Write{{Path: store.ImportPath(imp), Value: imp}}
		if doc != nil && doc.ID != "" {
			doc.EntityID = acc.EntityID
			ws = append(ws, store.Write{Path: store.DocumentPath(*doc), Value: *doc})
		}
		_, _ = s.commit(v, "reject a statement of "+acc.Name, func(*fin.Dataset) ([]store.Write, error) { return ws, nil })
		e := fail(422, "balanceMismatch", "The statement does not add up: %s. Nothing was imported.", err.Error())
		e.Extra = map[string]any{"import": imp}
		return ImportResult{}, e
	}
	// Rates first: the conversion needs them for every day of the period.
	if err := s.ensureRates(ctx, &d0, acc, st.From, st.To); err != nil {
		s.log.Warn("fin: rates could not be fetched; lines without a rate are refused", "err", err)
	}
	var res ImportResult
	token, err := s.commit(v, fmt.Sprintf("import %s statement of %s, %s to %s", st.Format, acc.Name, st.From, st.To), func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		ent, _ := x.Entity(acc.EntityID)
		if fin.LockedFor(d.Closes, ent.ID, st.From) && fin.LockedFor(d.Closes, ent.ID, st.To) {
			return nil, fail(423, "monthClosed", "%s of %s is closed. Reopen it to import this statement again.", fin.Month(st.From), ent.Name)
		}
		key := accountKey(acc)
		cands := make([]fin.Candidate, len(st.Rows))
		for i, r := range st.Rows {
			cands[i] = fin.Candidate{BankID: r.BankID, Reference: r.Reference, Fingerprint: importer.Fingerprint(key, r), Date: r.Date, Amount: r.Amount, Currency: r.Currency}
		}
		verdicts := fin.DedupeBatch(d.Txns, acc.ID, cands)
		book := fin.NewRateBook(d.Rates)
		cps := newCounterpartyMatcher(d)
		var ws []store.Write
		var added []fin.Txn
		dups := 0
		for i, r := range st.Rows {
			if verdicts[i].DupOf != "" {
				dups++
				continue
			}
			if fin.LockedFor(d.Closes, ent.ID, r.Date) {
				return nil, fail(423, "monthClosed", "The statement has a new line on %s, in a closed month. Reopen %s first, or add the line as an adjustment.", r.Date, fin.Month(r.Date))
			}
			t := fin.Txn{ID: NewID("t_"), EntityID: acc.EntityID, AccountID: acc.ID, ImportID: imp.ID, Date: r.Date, ValueDate: r.ValueDate,
				Amount: r.Amount, Currency: r.Currency, OrigAmount: r.OrigAmount, OrigCurrency: r.OrigCurrency, BankID: r.BankID, Reference: r.Reference,
				Fingerprint: cands[i].Fingerprint, VS: r.VS, KS: r.KS, SS: r.SS, Counterparty: r.Counterparty, CounterpartyAccount: r.CounterpartyAccount,
				Description: r.Description, Raw: r.Raw, Status: fin.TxnNew}
			if acc.Kind == fin.AccountWallet && looksLikeHash(r.Reference) {
				t.TxHash = r.Reference
			}
			if err := fin.Convert(&t, ent, book, r.FXRate); err != nil {
				return nil, invalid("%s", err.Error())
			}
			cp, newCP := cps.match(t)
			if newCP != nil {
				ws = append(ws, store.Write{Path: store.CounterpartyPath(newCP.ID), Value: *newCP})
			}
			t.CounterpartyID = cp
			t.Splits = []fin.Split{{Amount: t.Amount}}
			added = append(added, t)
		}
		// Suggestions run over the dataset with the new lines in it, so
		// a counterparty created by this import is known to the rules.
		dd := *d
		dd.Counterparties = append(append([]fin.Counterparty{}, d.Counterparties...), cps.created...)
		ix := fin.NewSuggestIndex(&dd)
		for i := range added {
			sp, sg := fin.Suggest(added[i], &dd, ix)
			if sg != nil {
				added[i].Splits, added[i].Suggestion, added[i].Status = sp, sg, fin.TxnSuggested
			} else {
				added[i].Splits = normaliseSplits(d, added[i].Splits)
			}
			ws = append(ws, store.Write{Path: store.TxnPath(added[i]), Value: added[i]})
		}
		imp.Status, imp.Added, imp.Duplicates = fin.ImportAccepted, len(added), dups
		ws = append(ws, store.Write{Path: store.ImportPath(imp), Value: imp})
		// The first statement of an account, or one earlier than the
		// account's start, sets its opening balance: the month close
		// computes balances from it.
		if cur, ok := x.Account(acc.ID); ok && st.HasBalances && st.From != "" && (cur.OpeningDate == "" || st.From < cur.OpeningDate) {
			earlier := false
			for _, t := range d.Txns {
				if t.AccountID == acc.ID && t.Date < st.From {
					earlier = true
					break
				}
			}
			if !earlier {
				cur.Opening, cur.OpeningDate = st.Opening, st.From
				ws = append(ws, store.Write{Path: store.AccountPath(cur.ID), Value: cur})
			}
		}
		if doc != nil && doc.ID != "" {
			doc.EntityID = acc.EntityID
			ws = append(ws, store.Write{Path: store.DocumentPath(*doc), Value: *doc})
		}
		res = ImportResult{Import: imp, Added: added, Duplicates: dups}
		return ws, nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	res.Undo = token
	s.importEvent(v, res)
	return res, nil
}

// importEvent tells the alert rules about an accepted statement: its
// entity and account, the number of new lines and the money in and out
// in USD. A line is not announced alone, so a salary is never named.
func (s *Service) importEvent(v Visitor, res ImportResult) {
	if len(res.Added) == 0 {
		return
	}
	var in, out float64
	entity, account := res.Added[0].EntityID, res.Added[0].AccountID
	for _, t := range res.Added {
		if f := t.USDAmount.Float(); f > 0 {
			in += f
		} else {
			out -= f
		}
	}
	name := account
	d := s.store.Data()
	if a, ok := newIndex(&d).Account(account); ok && a.Name != "" {
		name = a.Name
	}
	q := url.Values{"entity": {entity}, "account": {account}, "status": {"unconfirmed"}}
	s.emit(Event{
		Kind:  "statement.imported",
		Title: fmt.Sprintf("%d new lines from %s", len(res.Added), name),
		Link:  "/txns?" + q.Encode(),
		Actor: v.Login,
		Fields: map[string]any{
			"entity": entity, "account": account, "lines": len(res.Added),
			"money_in_usd": math.Round(in*100) / 100, "money_out_usd": math.Round(out*100) / 100,
		},
	})
}

func looksLikeHash(s string) bool {
	s = strings.TrimPrefix(s, "0x")
	if len(s) < 40 {
		return false
	}
	for _, c := range strings.ToLower(s) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// accountKey is the account part of a fingerprint: the same for a
// statement of the account in any format.
func accountKey(a fin.Account) string {
	if a.IBAN != "" {
		return strings.ToUpper(strings.ReplaceAll(a.IBAN, " ", ""))
	}
	if a.Number != "" {
		return a.Number
	}
	return a.ID
}

func mimeOf(name string) string {
	switch strings.ToLower(name[strings.LastIndex(name, ".")+1:]) {
	case "pdf":
		return "application/pdf"
	case "xml", "isdoc":
		return "application/xml"
	case "json":
		return "application/json"
	case "csv":
		return "text/csv"
	case "zip", "isdocx":
		return "application/zip"
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	}
	return "application/octet-stream"
}

// counterpartyMatcher links bank names and accounts to counterparties and
// creates one for a name it has not seen.
type counterpartyMatcher struct {
	byAccount map[string]string
	byName    map[string]string
	created   []fin.Counterparty
}

func newCounterpartyMatcher(d *fin.Dataset) *counterpartyMatcher {
	m := &counterpartyMatcher{byAccount: map[string]string{}, byName: map[string]string{}}
	for _, c := range d.Counterparties {
		for _, a := range c.Accounts {
			m.byAccount[normAccount(a)] = c.ID
		}
		m.byName[nameKey(c.Name)] = c.ID
		for _, a := range c.Aliases {
			m.byName[nameKey(a)] = c.ID
		}
	}
	return m
}

func normAccount(s string) string {
	return strings.TrimLeft(strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "-", "")), "0")
}

func nameKey(s string) string {
	f := fin.Fold(s)
	var b strings.Builder
	for _, r := range f {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *counterpartyMatcher) match(t fin.Txn) (string, *fin.Counterparty) {
	if t.CounterpartyAccount != "" {
		if id, ok := m.byAccount[normAccount(t.CounterpartyAccount)]; ok {
			return id, nil
		}
	}
	key := nameKey(t.Counterparty)
	if key == "" {
		return "", nil
	}
	if id, ok := m.byName[key]; ok {
		return id, nil
	}
	c := fin.Counterparty{ID: NewID("c_"), Name: strings.TrimSpace(t.Counterparty)}
	if t.CounterpartyAccount != "" {
		c.Accounts = []string{t.CounterpartyAccount}
		m.byAccount[normAccount(t.CounterpartyAccount)] = c.ID
	}
	m.byName[key] = c.ID
	m.created = append(m.created, c)
	return c.ID, &c
}

// Imports lists imports.
func (s *Service) Imports(v Visitor, account, month string) []fin.Import {
	d := s.store.Data()
	var out []fin.Import
	for _, i := range d.Imports {
		if account != "" && i.AccountID != account || month != "" && fin.Month(i.To) != month && fin.Month(i.From) != month {
			continue
		}
		out = append(out, i)
	}
	return out
}

// DeleteImport removes an import's lines while none of them is confirmed,
// paired, chained, matched or in a closed month.
func (s *Service) DeleteImport(v Visitor, id string) (int, string, error) {
	if err := v.canEdit(); err != nil {
		return 0, "", err
	}
	removed := 0
	token, err := s.commit(v, "remove an import", func(d *fin.Dataset) ([]store.Write, error) {
		var imp *fin.Import
		for i := range d.Imports {
			if d.Imports[i].ID == id {
				imp = &d.Imports[i]
			}
		}
		if imp == nil {
			return nil, notFound("import", id)
		}
		alloc := map[string]bool{}
		for _, a := range d.Allocations {
			alloc[a.TxnID] = true
		}
		ws := []store.Write{{Path: store.ImportPath(*imp)}}
		removed = 0
		for _, t := range d.Txns {
			if t.ImportID != id {
				continue
			}
			switch {
			case t.Status == fin.TxnConfirmed:
				return nil, fail(409, "inUse", "A line of this import is confirmed (%s %s). Return it to review first.", t.Date, t.Counterparty)
			case t.PairID != "" || t.ChainID != "" || alloc[t.ID]:
				return nil, fail(409, "inUse", "A line of this import is paired, chained or matched to an invoice (%s %s). Undo that first.", t.Date, t.Counterparty)
			case locked(d, t):
				return nil, errLocked(t)
			}
			ws = append(ws, store.Write{Path: store.TxnPath(t)})
			removed++
		}
		return ws, nil
	})
	return removed, token, err
}

// ensureRates fetches the official rates an account's conversions need
// for the period when the repository lacks them.
func (s *Service) ensureRates(ctx context.Context, d *fin.Dataset, acc fin.Account, from, to string) error {
	if s.Rates == nil {
		return nil
	}
	ent, ok := newIndex(d).Entity(acc.EntityID)
	if !ok {
		return nil
	}
	need := map[string]bool{}
	if ent.RateSource == fin.RateCNB {
		need[fin.RateCNB] = true
	}
	if acc.Currency != "USD" || ent.Currency != "USD" {
		need[fin.RateECB] = true
	}
	if ent.RateSource == fin.RateCNB && (acc.Currency != "CZK" || true) {
		need[fin.RateCNB] = true
	}
	start := addDays(from, -10)
	var errs []error
	for _, src := range sortedKeys(need) {
		if haveRates(d.Rates, src, start, to) {
			continue
		}
		if _, _, err := s.FetchRates(ctx, Visitor{Login: "aefin", Edit: true}, src, start, to); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// haveRates says whether every weekday of the period has a rate of the
// source (holidays aside: one gap of up to four days is fine).
func haveRates(rs []fin.Rate, source, from, to string) bool {
	days := map[string]bool{}
	for _, r := range rs {
		if r.Source == source && r.Date >= from && r.Date <= to {
			days[r.Date] = true
		}
	}
	if len(days) == 0 {
		return false
	}
	keys := sortedKeys(days)
	return keys[len(keys)-1] >= addDays(to, -4) || to > nowDate()
}

func addDays(date string, n int) string {
	t, err := parseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// FetchRates downloads the source's rates for a period and stores the new
// ones; then every line converted with an older or missing rate in the
// period is converted again.
func (s *Service) FetchRates(ctx context.Context, v Visitor, source, from, to string) (int, string, error) {
	if err := v.canEdit(); err != nil {
		return 0, "", err
	}
	if s.Rates == nil {
		return 0, "", fail(503, "noRates", "Fetching rates is switched off on this server.")
	}
	rs, err := s.Rates.Fetch(ctx, source, from, to)
	if err != nil {
		return 0, "", fail(502, "ratesUnavailable", "%s could not be reached: %s. Try again later or enter the rate by hand.", strings.ToUpper(source), err.Error())
	}
	added := 0
	token, err := s.commit(v, fmt.Sprintf("fetch %s rates %s to %s", source, from, to), func(d *fin.Dataset) ([]store.Write, error) {
		byMonth := map[string][]fin.Rate{}
		have := map[string]bool{}
		for _, r := range d.Rates {
			if r.Source == source {
				byMonth[fin.Month(r.Date)] = append(byMonth[fin.Month(r.Date)], r)
				have[r.Date+r.Base+r.Quote] = true
			}
		}
		changed := map[string]bool{}
		added = 0
		for _, r := range rs {
			if have[r.Date+r.Base+r.Quote] {
				continue
			}
			byMonth[fin.Month(r.Date)] = append(byMonth[fin.Month(r.Date)], r)
			changed[fin.Month(r.Date)] = true
			added++
		}
		var ws []store.Write
		for _, m := range sortedKeys(changed) {
			list := byMonth[m]
			sort.Slice(list, func(i, j int) bool {
				if list[i].Date != list[j].Date {
					return list[i].Date < list[j].Date
				}
				return list[i].Base+list[i].Quote < list[j].Base+list[j].Quote
			})
			ws = append(ws, store.Write{Path: store.RatesPath(source, m), Value: list})
		}
		return ws, nil
	})
	if err != nil {
		return 0, "", err
	}
	return added, token, nil
}
