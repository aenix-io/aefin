package service

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/importer"
)

// InvoiceState is the derived status of an invoice.
type InvoiceState struct {
	Status      string  `json:"status"`
	Paid        fin.Dec `json:"paid"`
	Outstanding fin.Dec `json:"outstanding"`
	DaysOverdue int     `json:"days_overdue"`
	PaidDate    string  `json:"paid_date"`
	Bucket      string  `json:"bucket"`
}

// InvoiceRow is an invoice with its state.
type InvoiceRow struct {
	fin.Invoice
	State InvoiceState `json:"state"`
	// CustomerName is who the invoice is with, for lists: the
	// counterparty's name or the customer's (fin.InvoicePartyName).
	CustomerName string `json:"customer_name"`
}

func stateOf(inv fin.Invoice, allocs []fin.Allocation, today string) InvoiceState {
	st, paid, out, days, paidDate := fin.InvoiceState(inv, allocs, today)
	return InvoiceState{Status: st, Paid: paid, Outstanding: out, DaysOverdue: days, PaidDate: paidDate, Bucket: fin.AgingBucket(days)}
}

// InvoiceFilter selects invoices.
type InvoiceFilter struct {
	Entity, Direction, Status, Customer, Q string
}

// Invoices lists invoices with their states.
func (s *Service) Invoices(v Visitor, f InvoiceFilter) []InvoiceRow {
	d := s.store.Data()
	today := s.today()
	q := fin.Fold(f.Q)
	cps := make(map[string]fin.Counterparty, len(d.Counterparties))
	for _, c := range d.Counterparties {
		cps[c.ID] = c
	}
	out := []InvoiceRow{}
	for _, inv := range d.Invoices {
		if f.Entity != "" && inv.EntityID != f.Entity || f.Direction != "" && inv.Direction != f.Direction || f.Customer != "" && fin.InvoiceCustomer(inv, cps) != f.Customer {
			continue
		}
		st := stateOf(inv, d.Allocations, today)
		if f.Status != "" && st.Status != f.Status && !(f.Status == "unpaid" && st.Outstanding > 0) {
			continue
		}
		name := fin.InvoicePartyName(inv, cps, d.Dims)
		if q != "" && !strings.Contains(fin.Fold(inv.Number+" "+inv.VS+" "+inv.Note+" "+name), q) {
			continue
		}
		out = append(out, InvoiceRow{Invoice: inv, State: st, CustomerName: name})
	}
	return out
}

// InvoiceDetail is an invoice with its payments.
type InvoiceDetail struct {
	Invoice      fin.Invoice         `json:"invoice"`
	State        InvoiceState        `json:"state"`
	CustomerName string              `json:"customer_name"`
	Allocations  []fin.Allocation    `json:"allocations"`
	Txns         []fin.Txn           `json:"txns"`
	Document     *fin.Document       `json:"document"`
	Matches      []fin.MatchProposal `json:"matches"`
}

// Invoice answers one invoice.
func (s *Service) Invoice(v Visitor, id string) (InvoiceDetail, error) {
	d := s.store.Data()
	x := newIndex(&d)
	inv, ok := x.Invoice(id)
	if !ok {
		return InvoiceDetail{}, notFound("invoice", id)
	}
	cps := make(map[string]fin.Counterparty, len(d.Counterparties))
	for _, c := range d.Counterparties {
		cps[c.ID] = c
	}
	out := InvoiceDetail{Invoice: inv, State: stateOf(inv, d.Allocations, s.today()), CustomerName: fin.InvoicePartyName(inv, cps, d.Dims)}
	for _, a := range d.Allocations {
		if a.InvoiceID == id {
			out.Allocations = append(out.Allocations, a)
			if t, ok := x.Txn(a.TxnID); ok {
				out.Txns = append(out.Txns, t)
			}
		}
	}
	for _, doc := range d.Documents {
		if doc.ID == inv.DocID {
			c := doc
			out.Document = &c
		}
	}
	if out.State.Outstanding > 0 {
		for _, t := range d.Txns {
			if t.EntityID != inv.EntityID || (inv.Direction == fin.InvoiceIssued) != (t.Amount > 0) || t.Date < inv.IssueDate {
				continue
			}
			out.Matches = append(out.Matches, fin.ProposeMatches(t, []fin.Invoice{inv}, d.Allocations)...)
			if len(out.Matches) >= 10 {
				break
			}
		}
	}
	return out, nil
}

func validInvoice(d *fin.Dataset, inv *fin.Invoice) error {
	x := newIndex(d)
	if _, ok := x.Entity(inv.EntityID); !ok {
		return notFound("entity", inv.EntityID)
	}
	if inv.Direction != fin.InvoiceIssued && inv.Direction != fin.InvoiceReceived {
		return invalid("An invoice is issued or received.")
	}
	if strings.TrimSpace(inv.Number) == "" {
		return invalid("The invoice needs a number.")
	}
	if !validDate(inv.IssueDate) {
		return invalid("The issue date %q is not a date (YYYY-MM-DD).", inv.IssueDate)
	}
	if inv.DueDate == "" {
		inv.DueDate = addDays(inv.IssueDate, 14)
	}
	if !validDate(inv.DueDate) {
		return invalid("The due date %q is not a date.", inv.DueDate)
	}
	inv.Currency = strings.ToUpper(inv.Currency)
	if !currencyRe.MatchString(inv.Currency) {
		return invalid("The invoice's currency %q is not a currency code.", inv.Currency)
	}
	var lines, vat fin.Dec
	for _, l := range inv.Lines {
		lines += l.Amount
		vat += l.VAT
		if l.ServiceFrom != "" && !validDate(l.ServiceFrom) || l.ServiceTo != "" && !validDate(l.ServiceTo) || l.ServiceFrom > l.ServiceTo && l.ServiceTo != "" {
			return invalid("The service period of %q is not a valid range of dates.", l.Description)
		}
	}
	if inv.Total.IsZero() {
		inv.Total = lines + vat
	}
	if inv.VATTotal.IsZero() {
		inv.VATTotal = vat
	}
	if len(inv.Lines) > 0 && (lines+vat-inv.Total).Abs() > fin.MustDec("0.05") {
		return invalid("The lines add up to %s %s with VAT, the invoice says %s %s.", (lines + vat).Fixed(2), inv.Currency, inv.Total.Fixed(2), inv.Currency)
	}
	if inv.Status == "" {
		inv.Status = fin.StatusOpen
	}
	if inv.CounterpartyID != "" {
		if _, ok := x.Counterparty(inv.CounterpartyID); !ok {
			return notFound("counterparty", inv.CounterpartyID)
		}
	}
	if inv.Direction == fin.InvoiceIssued && inv.CounterpartyID == "" && inv.CustomerID == "" {
		return invalid("Name the customer of invoice %s: pick the counterparty or the customer, or type the counterparty's name.", inv.Number)
	}
	for _, other := range d.Invoices {
		if other.ID != inv.ID && other.EntityID == inv.EntityID && other.Direction == inv.Direction && other.Number == inv.Number && other.CounterpartyID == inv.CounterpartyID {
			return fail(409, "exists", "The invoice %s is already in aefin.", inv.Number)
		}
	}
	return nil
}

// PutInvoice creates or edits an invoice.
func (s *Service) PutInvoice(v Visitor, inv fin.Invoice, create bool) (fin.Invoice, string, error) {
	if err := v.canEdit(); err != nil {
		return inv, "", err
	}
	if create {
		inv.ID = NewID("inv_")
		inv.By, inv.At = v.Login, s.stamp()
		if inv.Source == "" {
			inv.Source = "manual"
			if v.MCP {
				inv.Source = "pdf"
			}
		}
	}
	token, err := s.commit(v, "save invoice "+inv.Number, func(d *fin.Dataset) ([]store.Write, error) {
		var ws []store.Write
		if !create {
			old, ok := newIndex(d).Invoice(inv.ID)
			if !ok {
				return nil, notFound("invoice", inv.ID)
			}
			if inv.Version != "" && inv.Version != old.Version {
				return nil, conflict(old)
			}
			if store.InvoicePath(old) != store.InvoicePath(inv) {
				ws = append(ws, store.Write{Path: store.InvoicePath(old)})
			}
		}
		if inv.Recurring {
			for i := range inv.Lines {
				inv.Lines[i].Recurring = true
			}
			inv.Recurring = false
		}
		if inv.CounterpartyID == "" && strings.TrimSpace(inv.CounterpartyName) != "" {
			id, created := newCounterpartyMatcher(d).match(fin.Txn{Counterparty: strings.TrimSpace(inv.CounterpartyName)})
			if created != nil {
				ws = append(ws, store.Write{Path: store.CounterpartyPath(created.ID), Value: *created})
				d.Counterparties = append(append([]fin.Counterparty{}, d.Counterparties...), *created)
			}
			inv.CounterpartyID = id
		}
		inv.CounterpartyName = ""
		if err := validInvoice(d, &inv); err != nil {
			return nil, err
		}
		inv.Version = ""
		return append(ws, store.Write{Path: store.InvoicePath(inv), Value: inv}), nil
	})
	inv.Version = store.Version(inv)
	return inv, token, err
}

// DeleteInvoice removes an invoice without payments.
func (s *Service) DeleteInvoice(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove invoice", func(d *fin.Dataset) ([]store.Write, error) {
		inv, ok := newIndex(d).Invoice(id)
		if !ok {
			return nil, notFound("invoice", id)
		}
		for _, a := range d.Allocations {
			if a.InvoiceID == id {
				return nil, fail(409, "inUse", "Payments are matched to this invoice. Unmatch them first.")
			}
		}
		return []store.Write{{Path: store.InvoicePath(inv)}}, nil
	})
}

// UploadInvoice reads an ISDOC (or a PDF carrying one) and stores the
// invoice with its file. direction is issued or received; empty guesses
// it from which side is one of our entities.
func (s *Service) UploadInvoice(v Visitor, name string, data []byte, direction, entity string) (fin.Invoice, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Invoice{}, "", err
	}
	parsed, err := importer.ParseISDOC(data)
	if errors.Is(err, importer.ErrNoISDOC) {
		return fin.Invoice{}, "", fail(422, "needsClaude", "This PDF carries no ISDOC data. Ask Claude to read it and import the invoice.")
	}
	if err != nil {
		return fin.Invoice{}, "", invalid("%s", err.Error())
	}
	sha, _, err := s.blobs.Put(bytes.NewReader(data), int64(len(data))+1)
	if err != nil {
		return fin.Invoice{}, "", fail(500, "fileFailed", "The file could not be stored. Try again.")
	}
	d := s.store.Data()
	inv := fin.Invoice{Number: parsed.Number, VS: parsed.VS, IssueDate: parsed.IssueDate, DueDate: parsed.DueDate, TaxDate: parsed.TaxDate,
		Currency: parsed.Currency, Total: parsed.Total, VATTotal: parsed.VATTotal, Source: "isdoc"}
	for _, l := range parsed.Lines {
		inv.Lines = append(inv.Lines, fin.InvoiceLine{Description: l.Description, Amount: l.Amount, VATRate: l.VATRate, VAT: l.VAT, ServiceFrom: l.ServiceFrom, ServiceTo: l.ServiceTo})
	}
	ours := func(p importer.Party) string {
		for _, e := range d.Entities {
			if p.RegID != "" && e.RegID == p.RegID || p.VATID != "" && strings.EqualFold(e.VATID, p.VATID) {
				return e.ID
			}
		}
		return ""
	}
	other := parsed.Customer
	switch {
	case direction == fin.InvoiceIssued || direction == "" && ours(parsed.Supplier) != "":
		inv.Direction, inv.EntityID, other = fin.InvoiceIssued, ours(parsed.Supplier), parsed.Customer
	case direction == fin.InvoiceReceived || direction == "" && ours(parsed.Customer) != "":
		inv.Direction, inv.EntityID, other = fin.InvoiceReceived, ours(parsed.Customer), parsed.Supplier
	default:
		return fin.Invoice{}, "", invalid("Neither side of the invoice is one of our entities (by IČO or DIČ). Pick the direction and the entity.")
	}
	if entity != "" {
		inv.EntityID = entity
	}
	if inv.EntityID == "" {
		return fin.Invoice{}, "", invalid("Pick the entity this invoice belongs to.")
	}
	doc := fin.Document{ID: NewID("d_"), Kind: fin.DocInvoice, FileName: name, SHA: sha, Size: int64(len(data)), Mime: mimeOf(name), EntityID: inv.EntityID, By: v.Login, At: s.stamp()}
	inv.DocID = doc.ID
	inv.ID = NewID("inv_")
	inv.By, inv.At = v.Login, s.stamp()
	token, err := s.commit(v, "upload invoice "+inv.Number, func(d *fin.Dataset) ([]store.Write, error) {
		var ws []store.Write
		cps := newCounterpartyMatcher(d)
		for _, c := range d.Counterparties {
			if other.RegID != "" && c.RegID == other.RegID || other.VATID != "" && strings.EqualFold(c.VATID, other.VATID) {
				inv.CounterpartyID = c.ID
			}
		}
		if inv.CounterpartyID == "" && other.Name != "" {
			id, created := cps.match(fin.Txn{Counterparty: other.Name, CounterpartyAccount: firstNonEmpty(other.IBAN, other.Number)})
			if created != nil {
				created.RegID, created.VATID, created.Country = other.RegID, other.VATID, other.Country
				ws = append(ws, store.Write{Path: store.CounterpartyPath(created.ID), Value: *created})
				d.Counterparties = append(append([]fin.Counterparty{}, d.Counterparties...), *created)
			}
			inv.CounterpartyID = id
		}
		if err := validInvoice(d, &inv); err != nil {
			return nil, err
		}
		return append(ws, store.Write{Path: store.DocumentPath(doc), Value: doc}, store.Write{Path: store.InvoicePath(inv), Value: inv}), nil
	})
	return inv, token, err
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// AllocateRequest matches a payment to an invoice.
type AllocateRequest struct {
	Txn     string   `json:"txn"`
	Invoice string   `json:"invoice"`
	Amount  *fin.Dec `json:"amount"`
}

// Allocate matches (part of) a payment to an invoice.
func (s *Service) Allocate(v Visitor, r AllocateRequest) (fin.Allocation, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Allocation{}, "", err
	}
	var out fin.Allocation
	token, err := s.commit(v, "match a payment to an invoice", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		t, ok := x.Txn(r.Txn)
		if !ok {
			return nil, notFound("transaction", r.Txn)
		}
		inv, ok := x.Invoice(r.Invoice)
		if !ok {
			return nil, notFound("invoice", r.Invoice)
		}
		if t.EntityID != inv.EntityID {
			return nil, invalid("The payment and the invoice belong to different entities.")
		}
		if (inv.Direction == fin.InvoiceIssued) != (t.Amount > 0) {
			return nil, invalid("An issued invoice is paid by money coming in, a received one by money going out.")
		}
		st := stateOf(inv, d.Allocations, s.today())
		amount := st.Outstanding
		if r.Amount != nil {
			amount = *r.Amount
		}
		if amount <= 0 {
			return nil, invalid("The invoice is already paid.")
		}
		if amount > st.Outstanding {
			return nil, invalid("%s %s is more than the %s %s still open on the invoice.", amount.Fixed(2), inv.Currency, st.Outstanding.Fixed(2), inv.Currency)
		}
		ent, _ := x.Entity(t.EntityID)
		a := fin.Allocate(t, inv, amount, ent, fin.NewRateBook(d.Rates))
		a.ID, a.By, a.At = NewID("a_"), v.Login, s.stamp()
		out = a
		ws := []store.Write{{Path: store.AllocationPath(a.ID), Value: a}}
		// An unconfirmed payment takes the invoice's categories.
		if t.Status != fin.TxnConfirmed && !locked(d, t) && len(inv.Lines) > 0 && inv.Lines[0].Category != "" {
			t.Splits = invoiceSplits(t, inv)
			t.Status = fin.TxnSuggested
			t.Suggestion = &fin.Suggestion{Source: fin.SourceInvoice, Confidence: 0.9, By: v.Login, Why: "Like invoice " + inv.Number}
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
		}
		return ws, nil
	})
	return out, token, err
}

// invoiceSplits splits a payment like the invoice's lines.
func invoiceSplits(t fin.Txn, inv fin.Invoice) []fin.Split {
	var total fin.Dec
	for _, l := range inv.Lines {
		total += l.Amount + l.VAT
	}
	shares := make([]fin.Dec, len(inv.Lines))
	for i, l := range inv.Lines {
		shares[i] = (l.Amount + l.VAT).Div(total)
	}
	amounts := fin.SplitByShares(t.Amount, shares)
	out := make([]fin.Split, len(inv.Lines))
	for i, l := range inv.Lines {
		out[i] = fin.Split{Amount: amounts[i], Category: l.Category, Dims: l.Dims, ServiceFrom: l.ServiceFrom, ServiceTo: l.ServiceTo, Memo: l.Description}
		if inv.CustomerID != "" {
			if out[i].Dims == nil {
				out[i].Dims = map[string]string{}
			}
			out[i].Dims[fin.DimCustomer] = inv.CustomerID
		}
	}
	return out
}

// Unallocate removes a match.
func (s *Service) Unallocate(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "unmatch a payment", func(d *fin.Dataset) ([]store.Write, error) {
		for _, a := range d.Allocations {
			if a.ID == id {
				return []store.Write{{Path: store.AllocationPath(id)}}, nil
			}
		}
		return nil, notFound("match", id)
	})
}

// ---------- documents ----------

// UploadDocument stores a file and links it to a line or an invoice.
func (s *Service) UploadDocument(v Visitor, name, kind, entity, linkTxn, linkInvoice string, data []byte) (fin.Document, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Document{}, "", err
	}
	if kind == "" {
		kind = fin.DocReceipt
	}
	sha, size, err := s.blobs.Put(bytes.NewReader(data), int64(len(data))+1)
	if err != nil {
		return fin.Document{}, "", fail(500, "fileFailed", "The file could not be stored. Try again.")
	}
	doc := fin.Document{ID: NewID("d_"), Kind: kind, FileName: name, SHA: sha, Size: size, Mime: mimeOf(name), EntityID: entity, By: v.Login, At: s.stamp()}
	token, err := s.commit(v, "upload "+name, func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		ws := []store.Write{{Path: store.DocumentPath(doc), Value: doc}}
		if linkTxn != "" {
			t, ok := x.Txn(linkTxn)
			if !ok {
				return nil, notFound("transaction", linkTxn)
			}
			// a document may be attached to a line of a closed month: it
			// changes no amount
			t.DocIDs = append(append([]string{}, t.DocIDs...), doc.ID)
			ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
		}
		if linkInvoice != "" {
			inv, ok := x.Invoice(linkInvoice)
			if !ok {
				return nil, notFound("invoice", linkInvoice)
			}
			inv.DocID = doc.ID
			ws = append(ws, store.Write{Path: store.InvoicePath(inv), Value: inv})
		}
		return ws, nil
	})
	return doc, token, err
}

// DocumentFile opens a document's bytes.
func (s *Service) DocumentFile(v Visitor, id string) (fin.Document, io.ReadCloser, error) {
	d := s.store.Data()
	for _, doc := range d.Documents {
		if doc.ID == id {
			f, err := s.blobs.Open(doc.SHA)
			if errors.Is(err, os.ErrNotExist) {
				return doc, nil, fail(404, "fileMissing", "The file of this document is missing from the file store.")
			}
			if err != nil {
				return doc, nil, err
			}
			return doc, f, nil
		}
	}
	return fin.Document{}, nil, notFound("document", id)
}
