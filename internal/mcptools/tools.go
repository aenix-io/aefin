// Package mcptools is aefin's MCP tool set (fin_*). Claude can bring
// statements and invoices in, read the review queue and propose
// categories, read reports and draft the investor update. It cannot
// confirm a categorisation or close a month: those stay with the owner in
// the browser, and the service refuses them for an MCP caller.
package mcptools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aefin/internal/service"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/importer"
)

// Who resolves the caller.
type Who func(ctx context.Context) (service.Visitor, error)

type tools struct {
	svc *service.Service
	who Who
}

// AddTools adds the finance tools to a server.
func AddTools(s *mcp.Server, svc *service.Service, who Who) {
	t := &tools{svc: svc, who: who}
	mcp.AddTool(s, &mcp.Tool{Name: "fin_meta", Description: "The entities, accounts (id, entity, currency, kind, IBAN or wallet address), categories, dimensions and their values, templates and settings. Read it first: the other tools take these ids."}, t.meta)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_upload_statement", Description: "Import a bank, card, processor or wallet statement file in a format aefin parses itself: camt.053 XML, Fio JSON, Wise CSV, ABO/GPC, MT940, OFX or CSV (CSV needs mapping when its columns are not recognised; fin_sniff_statement shows them). Send the file as base64 with its name; account is the account id when the file does not name it. The opening balance plus the lines must equal the closing balance, else the statement is rejected and nothing is added. Lines already in aefin are skipped. A PDF statement is not parsed here: read it yourself and send the rows with fin_submit_statement_rows."}, t.uploadStatement)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_sniff_statement", Description: "Detect a statement file's format and account without importing it; for a CSV, the recognised column mapping, the headers and the first rows."}, t.sniff)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_submit_statement_rows", Description: "Import a statement you read from a PDF: account id, period (from, to as YYYY-MM-DD), currency, opening and closing balances as printed, and every row (date, amount signed: negative is money out, counterparty, counterparty_account, description, reference, bank_id when printed, vs/ks/ss for Czech symbols, orig_amount and orig_currency for a card payment in another currency). Upload the PDF first with fin_upload_document (kind statement) and pass its id as file_doc. The balances must add up exactly; if they do not, re-read the PDF rather than adjusting a row."}, t.submitRows)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_upload_document", Description: "Store a file (base64) as a document: a PDF statement, a receipt, a contract. kind is statement, receipt, contract or other; link_txn attaches it to a line."}, t.uploadDocument)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_upload_invoice", Description: "Import an invoice file that carries ISDOC data (an .isdoc file or a PDF with ISDOC embedded). For a PDF without ISDOC the answer is needsClaude: read the PDF and send it with fin_submit_invoice."}, t.uploadInvoice)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_submit_invoice", Description: "Record an invoice you read from a PDF: entity, direction (issued by us or received by us), number, variable symbol, counterparty (id from fin_find_counterparty, or its name in counterparty_name when it is not there yet), issue, due and tax dates, currency, total, VAT total, lines with description, amount without VAT, VAT rate and VAT, service period (service_from, service_to) and, when clear, category and dims, and recurring on each line that repeats (a subscription or support plan; recurring on the invoice marks every line). Upload the PDF first with fin_upload_document and pass its id as doc_id."}, t.submitInvoice)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_review_queue", Description: "The lines waiting for the owner's review for an entity and month (or all): each with its amount in the account currency and USD, counterparty, description, the current suggestion and why. Use it to propose categories."}, t.review)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_propose_categories", Description: "Propose splits for review lines: for each line its id and splits (amount signed like the line, category id, dims such as project, customer, person, deal; amounts must add up to the line), with a one-sentence why. The owner sees the proposal marked as Claude's and confirms it in the browser; this tool never confirms."}, t.propose)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_find_txns", Description: "Search lines by text, entity, account, month, category, status (new, suggested, confirmed, unconfirmed) and amount range. At most 200 come back."}, t.findTxns)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_find_counterparty", Description: "Find counterparties by name, alias, registration number or account."}, t.findCounterparty)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_report", Description: "A report as JSON: home, monthly, planfact, pnl, cashflow, forecast13w, forecast12m, runway, people, customers, investor, intercompany. Parameters: entity (empty for the group in USD), from and to months (YYYY-MM), basis cash or accrual."}, t.report)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_investor_update", Description: "A Markdown draft of the monthly investor update for a month (YYYY-MM): cash, burn, runway, MRR and ARR, revenue and the main movements, from confirmed data. Edit the prose before it goes out."}, t.investorUpdate)
	mcp.AddTool(s, &mcp.Tool{Name: "fin_close_status", Description: "Whether a month of an entity can be closed and what blocks it (unconfirmed lines, balances that do not match the statements, missing statements). Closing itself is done by the owner in the browser."}, t.closeStatus)
}

func (t *tools) visitor(ctx context.Context, write bool) (service.Visitor, error) {
	v, err := t.who(ctx)
	switch {
	case err != nil:
		return v, err
	case !v.View:
		return v, errors.New("this account has no access to the finances")
	case write && !v.Edit:
		return v, errors.New("this account can read the finances but not change them")
	}
	v.MCP = true
	return v, nil
}

type empty struct{}

func (t *tools) meta(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.Meta(v)
	return nil, out, err
}

type fileIn struct {
	FileName string `json:"file_name" jsonschema:"the file's name with its extension"`
	Base64   string `json:"base64" jsonschema:"the file's bytes, base64"`
}

func (f fileIn) bytes() ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(f.Base64)
	if err != nil {
		return nil, fmt.Errorf("base64 does not decode: %w", err)
	}
	if len(b) == 0 {
		return nil, errors.New("the file is empty")
	}
	return b, nil
}

type statementIn struct {
	fileIn
	Account string               `json:"account,omitempty"`
	Format  string               `json:"format,omitempty"`
	Mapping *importer.CSVMapping `json:"mapping,omitempty"`
}

func (t *tools) uploadStatement(ctx context.Context, _ *mcp.CallToolRequest, in statementIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	data, err := in.bytes()
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.Import(ctx, v, service.ImportRequest{FileName: in.FileName, Data: data, Account: in.Account, Format: in.Format, Mapping: in.Mapping})
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"import": res.Import, "added": len(res.Added), "duplicates": res.Duplicates}, nil
}

func (t *tools) sniff(ctx context.Context, _ *mcp.CallToolRequest, in fileIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	data, err := in.bytes()
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.Sniff(v, in.FileName, data)
	return nil, out, err
}

func (t *tools) submitRows(ctx context.Context, _ *mcp.CallToolRequest, in service.RowsRequest) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	res, err := t.svc.ImportRows(ctx, v, in)
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"import": res.Import, "added": len(res.Added), "duplicates": res.Duplicates}, nil
}

type documentIn struct {
	fileIn
	Kind    string `json:"kind,omitempty"`
	Entity  string `json:"entity,omitempty"`
	LinkTxn string `json:"link_txn,omitempty"`
}

func (t *tools) uploadDocument(ctx context.Context, _ *mcp.CallToolRequest, in documentIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	data, err := in.bytes()
	if err != nil {
		return nil, nil, err
	}
	doc, _, err := t.svc.UploadDocument(v, in.FileName, in.Kind, in.Entity, in.LinkTxn, "", data)
	return nil, doc, err
}

type invoiceFileIn struct {
	fileIn
	Direction string `json:"direction,omitempty"`
	Entity    string `json:"entity,omitempty"`
}

func (t *tools) uploadInvoice(ctx context.Context, _ *mcp.CallToolRequest, in invoiceFileIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	data, err := in.bytes()
	if err != nil {
		return nil, nil, err
	}
	inv, _, err := t.svc.UploadInvoice(v, in.FileName, data, in.Direction, in.Entity)
	return nil, inv, err
}

func (t *tools) submitInvoice(ctx context.Context, _ *mcp.CallToolRequest, in fin.Invoice) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	in.Source = "pdf"
	inv, _, err := t.svc.PutInvoice(v, in, true)
	return nil, inv, err
}

type reviewIn struct {
	Entity string `json:"entity,omitempty"`
	Month  string `json:"month,omitempty" jsonschema:"YYYY-MM"`
}

func (t *tools) review(ctx context.Context, _ *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.Review(v, in.Entity, in.Month)
	return nil, out, err
}

type proposeIn struct {
	Items []service.Proposal `json:"items"`
}

func (t *tools) propose(ctx context.Context, _ *mcp.CallToolRequest, in proposeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	ts, _, err := t.svc.Propose(v, in.Items)
	if err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"proposed": len(ts), "note": "The owner confirms these in the review queue."}, nil
}

type findTxnsIn struct {
	Q        string   `json:"q,omitempty"`
	Entity   string   `json:"entity,omitempty"`
	Account  string   `json:"account,omitempty"`
	Month    string   `json:"month,omitempty"`
	Category string   `json:"category,omitempty"`
	Status   []string `json:"status,omitempty"`
	Min      *fin.Dec `json:"min,omitempty"`
	Max      *fin.Dec `json:"max,omitempty"`
}

func (t *tools) findTxns(ctx context.Context, _ *mcp.CallToolRequest, in findTxnsIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.Txns(v, service.TxnFilter{Q: in.Q, Entity: in.Entity, Account: in.Account, Month: in.Month, Category: in.Category, Status: in.Status, Min: in.Min, Max: in.Max, Limit: 200})
	return nil, out, err
}

type findIn struct {
	Query string `json:"query"`
}

func (t *tools) findCounterparty(ctx context.Context, _ *mcp.CallToolRequest, in findIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	out := t.svc.Counterparties(v, in.Query)
	if len(out) > 50 {
		out = out[:50]
	}
	return nil, map[string]any{"counterparties": out}, nil
}

type reportIn struct {
	ID     string `json:"id"`
	Entity string `json:"entity,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Basis  string `json:"basis,omitempty"`
}

func (t *tools) report(ctx context.Context, _ *mcp.CallToolRequest, in reportIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	if in.ID == "accountant" {
		return nil, nil, errors.New("the accountant export is downloaded from the browser")
	}
	out, err := t.svc.Report(v, in.ID, service.ReportParams{Entity: in.Entity, From: in.From, To: in.To, Basis: in.Basis})
	return nil, out, err
}

type monthIn struct {
	Month string `json:"month,omitempty" jsonschema:"YYYY-MM"`
}

func (t *tools) investorUpdate(ctx context.Context, _ *mcp.CallToolRequest, in monthIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	md, err := t.svc.InvestorUpdate(v, in.Month)
	return nil, map[string]string{"markdown": md}, err
}

type closeIn struct {
	Entity string `json:"entity"`
	Month  string `json:"month" jsonschema:"YYYY-MM"`
}

func (t *tools) closeStatus(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, any, error) {
	v, err := t.visitor(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.svc.CloseStatus(v, in.Entity, in.Month, nil)
	return nil, out, err
}
