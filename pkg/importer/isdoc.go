package importer

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Invoice is a parsed invoice (ISDOC).
type Invoice struct {
	Number    string            `json:"number"`
	VS        string            `json:"vs"`
	IssueDate string            `json:"issue_date"`
	DueDate   string            `json:"due_date"`
	TaxDate   string            `json:"tax_date"` // DUZP, the date of the taxable supply
	Currency  string            `json:"currency"`
	Total     fin.Dec           `json:"total"`     // with VAT, in Currency
	VATTotal  fin.Dec           `json:"vat_total"` // in Currency
	Supplier  Party             `json:"supplier"`
	Customer  Party             `json:"customer"`
	Lines     []InvoiceLine     `json:"lines"`
	Raw       map[string]string `json:"raw"`
}

// Party is a supplier or a customer of an invoice.
type Party struct {
	Name    string `json:"name"`
	RegID   string `json:"reg_id"` // IČO
	VATID   string `json:"vat_id"` // DIČ
	Country string `json:"country"`
	IBAN    string `json:"iban"`
	Number  string `json:"number"` // local account "number/bankcode"
}

// InvoiceLine is one line of an invoice. Amount is without VAT; ISDOC 6
// carries no service period per line, so ServiceFrom and ServiceTo stay
// empty for ISDOC and are filled by other sources (Claude over MCP).
type InvoiceLine struct {
	Description string  `json:"description"`
	Amount      fin.Dec `json:"amount"`
	VATRate     fin.Dec `json:"vat_rate"` // percent, 21 for 21 %
	VAT         fin.Dec `json:"vat"`
	ServiceFrom string  `json:"service_from"`
	ServiceTo   string  `json:"service_to"`
}

// ErrNoISDOC is returned by ParseISDOC for a PDF that carries no embedded
// ISDOC file.
var ErrNoISDOC = errors.New("the PDF has no embedded ISDOC invoice")

type isdocInvoice struct {
	XMLName       xml.Name
	Version       string     `xml:"version,attr"`
	DocumentType  string     `xml:"DocumentType"`
	ID            string     `xml:"ID"`
	UUID          string     `xml:"UUID"`
	IssueDate     string     `xml:"IssueDate"`
	TaxPointDate  string     `xml:"TaxPointDate"`
	VATApplicable string     `xml:"VATApplicable"`
	Note          string     `xml:"Note"`
	LocalCcy      string     `xml:"LocalCurrencyCode"`
	ForeignCcy    string     `xml:"ForeignCurrencyCode"`
	CurrRate      string     `xml:"CurrRate"`
	Supplier      isdocParty `xml:"AccountingSupplierParty>Party"`
	Customer      isdocParty `xml:"AccountingCustomerParty>Party"`
	Lines         []struct {
		ID                string `xml:"ID"`
		Amount            string `xml:"LineExtensionAmount"`
		AmountCurr        string `xml:"LineExtensionAmountCurr"`
		AmountTaxIncl     string `xml:"LineExtensionAmountTaxInclusive"`
		AmountTaxInclCurr string `xml:"LineExtensionAmountTaxInclusiveCurr"`
		TaxAmount         string `xml:"LineExtensionTaxAmount"`
		Percent           string `xml:"ClassifiedTaxCategory>Percent"`
		Description       string `xml:"Item>Description"`
		Note              string `xml:"Note"`
	} `xml:"InvoiceLines>InvoiceLine"`
	TaxTotal struct {
		TaxAmount     string `xml:"TaxAmount"`
		TaxAmountCurr string `xml:"TaxAmountCurr"`
	} `xml:"TaxTotal"`
	Totals struct {
		TaxInclusive     string `xml:"TaxInclusiveAmount"`
		TaxInclusiveCurr string `xml:"TaxInclusiveAmountCurr"`
		Payable          string `xml:"PayableAmount"`
		PayableCurr      string `xml:"PayableAmountCurr"`
	} `xml:"LegalMonetaryTotal"`
	Payments []struct {
		Details struct {
			DueDate  string `xml:"PaymentDueDate"`
			ID       string `xml:"ID"`
			BankCode string `xml:"BankCode"`
			IBAN     string `xml:"IBAN"`
			BIC      string `xml:"BIC"`
			VS       string `xml:"VariableSymbol"`
			KS       string `xml:"ConstantSymbol"`
			SS       string `xml:"SpecificSymbol"`
		} `xml:"Payment>Details"`
	} `xml:"PaymentMeans"`
}

type isdocParty struct {
	ID        string `xml:"PartyIdentification>ID"`
	Name      string `xml:"PartyName>Name"`
	Country   string `xml:"PostalAddress>Country>IdentificationCode"`
	TaxScheme []struct {
		CompanyID string `xml:"CompanyID"`
		Scheme    string `xml:"TaxScheme"`
	} `xml:"PartyTaxScheme"`
}

func (p isdocParty) party() Party {
	out := Party{Name: strings.TrimSpace(p.Name), RegID: strings.TrimSpace(p.ID), Country: strings.TrimSpace(p.Country)}
	for _, t := range p.TaxScheme {
		if strings.EqualFold(strings.TrimSpace(t.Scheme), "VAT") || out.VATID == "" {
			out.VATID = strings.TrimSpace(t.CompanyID)
		}
	}
	return out
}

// ParseISDOC reads an ISDOC 6.0.x invoice: the XML, an .isdocx zip with
// the XML inside, or a PDF that carries the XML as an embedded file (as
// Czech invoicing tools such as Fakturoid attach it). It returns
// ErrNoISDOC for a PDF without one.
func ParseISDOC(data []byte) (Invoice, error) {
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		x, err := isdocFromZip(data)
		if err != nil {
			return Invoice{}, err
		}
		data = x
	case bytes.HasPrefix(bytes.TrimLeft(data, " \t\r\n"), []byte("%PDF")):
		x, err := isdocFromPDF(data)
		if err != nil {
			return Invoice{}, err
		}
		data = x
	}
	return parseISDOCXML(data)
}

func parseISDOCXML(data []byte) (Invoice, error) {
	var doc isdocInvoice
	dec := xml.NewDecoder(bytes.NewReader(trimBOM(data)))
	dec.CharsetReader = charsetReader
	if err := dec.Decode(&doc); err != nil {
		return Invoice{}, xmlError(data, err)
	}
	if doc.XMLName.Local != "Invoice" {
		return Invoice{}, fmt.Errorf("the root element is <%s>, an ISDOC invoice starts with <Invoice>", doc.XMLName.Local)
	}
	if strings.TrimSpace(doc.ID) == "" {
		return Invoice{}, errors.New("the invoice has no number (<ID> under <Invoice>)")
	}
	foreign := strings.TrimSpace(doc.ForeignCcy) != ""
	pick := func(local, curr string) (fin.Dec, error) {
		v := local
		if foreign && strings.TrimSpace(curr) != "" {
			v = curr
		}
		if strings.TrimSpace(v) == "" {
			return 0, nil
		}
		return fin.ParseDec(v)
	}
	inv := Invoice{
		Number:    strings.TrimSpace(doc.ID),
		IssueDate: strings.TrimSpace(doc.IssueDate),
		TaxDate:   strings.TrimSpace(doc.TaxPointDate),
		Currency:  strings.TrimSpace(firstNonEmpty(doc.ForeignCcy, doc.LocalCcy)),
		Supplier:  doc.Supplier.party(),
		Customer:  doc.Customer.party(),
		Raw: compact(map[string]string{
			"version": doc.Version, "uuid": doc.UUID, "document_type": doc.DocumentType,
			"local_currency": doc.LocalCcy, "foreign_currency": doc.ForeignCcy, "rate": doc.CurrRate,
			"vat_applicable": doc.VATApplicable, "note": doc.Note,
		}),
	}
	var err error
	if inv.Total, err = pick(firstNonEmpty(doc.Totals.TaxInclusive, doc.Totals.Payable), firstNonEmpty(doc.Totals.TaxInclusiveCurr, doc.Totals.PayableCurr)); err != nil {
		return Invoice{}, fmt.Errorf("invoice %s: the total (LegalMonetaryTotal/TaxInclusiveAmount) is not a number", inv.Number)
	}
	if inv.VATTotal, err = pick(doc.TaxTotal.TaxAmount, doc.TaxTotal.TaxAmountCurr); err != nil {
		return Invoice{}, fmt.Errorf("invoice %s: the VAT total (TaxTotal/TaxAmount) is not a number", inv.Number)
	}
	for _, pm := range doc.Payments {
		d := pm.Details
		if inv.DueDate == "" {
			inv.DueDate = strings.TrimSpace(d.DueDate)
		}
		if inv.VS == "" {
			inv.VS = normSymbol(d.VS)
		}
		if inv.Supplier.IBAN == "" {
			inv.Supplier.IBAN = strings.ReplaceAll(strings.TrimSpace(d.IBAN), " ", "")
		}
		if inv.Supplier.Number == "" && strings.TrimSpace(d.ID) != "" {
			inv.Supplier.Number = strings.TrimSpace(d.ID)
			if b := strings.TrimSpace(d.BankCode); b != "" && !strings.Contains(inv.Supplier.Number, "/") {
				inv.Supplier.Number += "/" + b
			}
		}
		if d.KS != "" {
			inv.Raw["ks"] = d.KS
		}
		if d.SS != "" {
			inv.Raw["ss"] = d.SS
		}
	}
	for i, l := range doc.Lines {
		amt, err := pick(l.Amount, l.AmountCurr)
		if err != nil {
			return Invoice{}, fmt.Errorf("invoice %s, line %d: the amount (LineExtensionAmount) is not a number", inv.Number, i+1)
		}
		line := InvoiceLine{Description: joinText(firstNonEmpty(l.Description, l.Note)), Amount: amt}
		if p := strings.TrimSpace(l.Percent); p != "" {
			if line.VATRate, err = fin.ParseDec(p); err != nil {
				return Invoice{}, fmt.Errorf("invoice %s, line %d: the VAT rate %q is not a number", inv.Number, i+1, p)
			}
		}
		if foreign && l.AmountTaxInclCurr != "" && l.AmountCurr != "" {
			incl, err := fin.ParseDec(l.AmountTaxInclCurr)
			if err == nil {
				line.VAT = incl - amt
			}
		} else if l.TaxAmount != "" {
			if line.VAT, err = fin.ParseDec(l.TaxAmount); err != nil {
				return Invoice{}, fmt.Errorf("invoice %s, line %d: the VAT (LineExtensionTaxAmount) is not a number", inv.Number, i+1)
			}
		}
		inv.Lines = append(inv.Lines, line)
	}
	return inv, nil
}

// isdocFromZip returns the .isdoc file inside an .isdocx archive.
func isdocFromZip(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("the .isdocx archive cannot be opened: %w", err)
	}
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".isdoc") {
			continue
		}
		if f.UncompressedSize64 > 64<<20 {
			return nil, fmt.Errorf("%s in the archive is larger than 64 MiB", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s in the archive cannot be read: %w", f.Name, err)
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, 64<<20))
		if err != nil {
			return nil, fmt.Errorf("%s in the archive cannot be read: %w", f.Name, err)
		}
		return b, nil
	}
	return nil, errors.New("the archive has no .isdoc file: it is not an .isdocx invoice")
}
