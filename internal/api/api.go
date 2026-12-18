// Package api is aefin's REST API (docs/api.md) over the service.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/problem"

	"github.com/aenix-io/aefin/internal/service"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/importer"
)

// MaxUpload bounds an uploaded file.
const MaxUpload = 32 << 20

// Handler serves /api/.
type Handler struct {
	svc     *service.Service
	visitor func(*http.Request) (service.Visitor, error)
	// LastBackup reports the last backup's status for /api/status.
	LastBackup func() map[string]any
}

// New builds the handler; visitor resolves the request's visitor.
func New(svc *service.Service, visitor func(*http.Request) (service.Visitor, error)) *Handler {
	return &Handler{svc: svc, visitor: visitor}
}

type route struct {
	pattern string
	fn      func(http.ResponseWriter, *http.Request, service.Visitor) (any, error)
}

// Register mounts every route.
func (h *Handler) Register(mux *http.ServeMux) {
	for _, r := range h.routes() {
		fn := r.fn
		mux.HandleFunc(r.pattern, func(w http.ResponseWriter, req *http.Request) {
			v, err := h.visitor(req)
			if err != nil {
				problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "Sign in to aefin.")
				return
			}
			out, err := fn(w, req, v)
			if err != nil {
				writeErr(w, err)
				return
			}
			if out == nil {
				return // the handler wrote the answer itself
			}
			status := http.StatusOK
			if req.Method == http.MethodPost && strings.HasSuffix(r.pattern, "s") {
				status = http.StatusOK
			}
			problem.JSON(w, status, out)
		})
	}
}

func writeErr(w http.ResponseWriter, err error) {
	var e *service.Error
	if errors.As(err, &e) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(e.Status)
		body := map[string]any{"type": "about:blank", "title": http.StatusText(e.Status), "status": e.Status, "code": e.Code, "detail": e.Detail}
		if len(e.Problems) > 0 {
			body["problems"] = e.Problems
		}
		if e.Current != nil {
			body["current"] = e.Current
		}
		for k, v := range e.Extra {
			body[k] = v
		}
		_ = json.NewEncoder(w).Encode(body)
		return
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		problem.Write(w, http.StatusRequestEntityTooLarge, "tooLarge", "The file is larger than aefin accepts (32 MB).")
		return
	}
	problem.Write(w, http.StatusInternalServerError, "internal", "Something went wrong on the server. Try again; if it keeps happening, tell an administrator.")
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	if err := dec.Decode(v); err != nil {
		return &service.Error{Status: 400, Code: "badRequest", Detail: "The request body is not valid JSON for this action: " + err.Error()}
	}
	return nil
}

func q(r *http.Request, k string) string { return strings.TrimSpace(r.URL.Query().Get(k)) }

func qint(r *http.Request, k string) int {
	n, _ := strconv.Atoi(q(r, k))
	return n
}

func qdec(r *http.Request, k string) *fin.Dec {
	s := q(r, k)
	if s == "" {
		return nil
	}
	d, err := fin.ParseDec(s)
	if err != nil {
		return nil
	}
	return &d
}

// withUndo merges a record and an undo token into one answer.
func withUndo(key string, v any, undo string) map[string]any {
	return map[string]any{key: v, "undo": undo}
}

// file reads a multipart upload.
func file(w http.ResponseWriter, r *http.Request) (string, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return "", nil, err
		}
		return "", nil, &service.Error{Status: 400, Code: "badRequest", Detail: "Send the file as multipart/form-data in the field \"file\"."}
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return "", nil, &service.Error{Status: 400, Code: "badRequest", Detail: "Send the file in the field \"file\"."}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxUpload+1))
	if err != nil {
		return "", nil, err
	}
	if len(data) > MaxUpload {
		return "", nil, &service.Error{Status: 413, Code: "tooLarge", Detail: "The file is larger than aefin accepts (32 MB)."}
	}
	return hdr.Filename, data, nil
}

func (h *Handler) routes() []route {
	s := h.svc
	return []route{
		// session and reference data
		{"GET /api/access", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) {
			return s.AccessOf(v), nil
		}},
		{"GET /api/meta", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) { return s.Meta(v) }},
		{"GET /api/status", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) {
			var lb map[string]any
			if h.LastBackup != nil {
				lb = h.LastBackup()
			}
			return s.StatusOf(lb), nil
		}},
		{"GET /api/search", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Search(v, q(r, "q")), nil
		}},
		{"POST /api/undo", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ Token string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			redo, err := s.Undo(v, in.Token)
			return map[string]any{"undo": redo}, err
		}},
		{"GET /api/audit", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.AuditLog(v, q(r, "month"))
		}},
		{"PUT /api/settings", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.Settings
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			st, undo, err := s.PutSettings(v, in)
			return withUndo("settings", st, undo), err
		}},

		// setup
		{"POST /api/entities", h.putEntity(true)},
		{"PUT /api/entities/{id}", h.putEntity(false)},
		{"POST /api/accounts", h.putAccount(true)},
		{"PUT /api/accounts/{id}", h.putAccount(false)},
		{"PUT /api/categories", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Categories []fin.Category `json:"categories"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			cs, undo, err := s.PutCategories(v, in.Categories)
			return withUndo("categories", cs, undo), err
		}},
		{"PUT /api/dims/{kind}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.DimKind
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			in.ID = r.PathValue("kind")
			k, undo, err := s.PutDim(v, in)
			return withUndo("dim", k, undo), err
		}},
		{"POST /api/dims/{kind}/values", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.DimValue
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			val, undo, err := s.AddDimValue(v, r.PathValue("kind"), in)
			return withUndo("value", val, undo), err
		}},
		{"GET /api/counterparties", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Counterparties(v, q(r, "q")), nil
		}},
		{"POST /api/counterparties", h.putCounterparty(true)},
		{"PUT /api/counterparties/{id}", h.putCounterparty(false)},
		{"POST /api/counterparties/{id}/merge", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ Into string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			c, moved, undo, err := s.MergeCounterparty(v, r.PathValue("id"), in.Into)
			return map[string]any{"counterparty": c, "moved": moved, "undo": undo}, err
		}},
		{"PUT /api/account-maps/{entity}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.AccountMap
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			in.EntityID = r.PathValue("entity")
			m, undo, err := s.PutAccountMap(v, in)
			return withUndo("map", m, undo), err
		}},
		{"POST /api/templates", h.putTemplate(true)},
		{"PUT /api/templates/{id}", h.putTemplate(false)},
		{"DELETE /api/templates/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteTemplate(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},

		// transactions and review
		{"GET /api/txns", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			f := service.TxnFilter{Entity: q(r, "entity"), Account: q(r, "account"), Month: q(r, "month"), From: q(r, "from"), To: q(r, "to"),
				Category: q(r, "category"), Counterparty: q(r, "counterparty"), Q: q(r, "q"), Pair: q(r, "pair"), Chain: q(r, "chain"),
				Min: qdec(r, "min"), Max: qdec(r, "max"), Source: q(r, "source"), Sort: q(r, "sort"), Limit: qint(r, "limit"), Offset: qint(r, "offset")}
			if st := q(r, "status"); st != "" {
				f.Status = strings.Split(st, ",")
			}
			if ids := q(r, "ids"); ids != "" {
				f.IDs = strings.Split(ids, ",")
			}
			for k, vals := range r.URL.Query() {
				if strings.HasPrefix(k, "dim.") && len(vals) > 0 && vals[0] != "" {
					if f.Dims == nil {
						f.Dims = map[string]string{}
					}
					f.Dims[strings.TrimPrefix(k, "dim.")] = vals[0]
				}
			}
			return s.Txns(v, f)
		}},
		{"GET /api/txns/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Txn(v, r.PathValue("id"))
		}},
		{"PUT /api/txns/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in service.TxnEdit
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			t, undo, err := s.EditTxn(v, r.PathValue("id"), in)
			return withUndo("txn", t, undo), err
		}},
		{"POST /api/txns/{id}/template", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Version  string `json:"version"`
				Template string `json:"template"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			t, undo, err := s.EditTxn(v, r.PathValue("id"), service.TxnEdit{Version: in.Version, Template: in.Template})
			return withUndo("txn", t, undo), err
		}},
		{"POST /api/txns", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in service.ManualTxn
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			t, undo, err := s.AddTxn(v, in)
			return withUndo("txn", t, undo), err
		}},
		{"GET /api/review", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Review(v, q(r, "entity"), q(r, "month"))
		}},
		{"POST /api/review/confirm", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Items []service.ConfirmItem `json:"items"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.Confirm(v, in.Items)
		}},
		{"POST /api/review/unconfirm", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ IDs []string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			ts, undo, err := s.Unconfirm(v, in.IDs)
			return withUndo("txns", ts, undo), err
		}},
		{"POST /api/review/suggest", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ IDs []string }
			_ = decode(r, &in)
			n, undo, err := s.Resuggest(v, in.IDs)
			return map[string]any{"changed": n, "undo": undo}, err
		}},
		{"POST /api/review/propose", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Items []service.Proposal `json:"items"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			ts, undo, err := s.Propose(v, in.Items)
			return withUndo("txns", ts, undo), err
		}},

		// rules
		{"POST /api/rules", h.putRule(true)},
		{"PUT /api/rules/{id}", h.putRule(false)},
		{"DELETE /api/rules/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteRule(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},
		{"POST /api/rules/from-txn", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ Txn, Name string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.RuleFromTxn(v, in.Txn, in.Name)
		}},
		{"POST /api/rules/reorder", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				ID       string `json:"id"`
				Priority int    `json:"priority"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			rs, undo, err := s.ReorderRule(v, in.ID, in.Priority)
			return withUndo("rules", rs, undo), err
		}},
		{"POST /api/rules/test", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.Rule
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			ts, n, err := s.TestRule(v, in)
			return map[string]any{"matches": ts, "total": n}, err
		}},

		// pairs and chains
		{"GET /api/pairs", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Pairs(v, q(r, "entity"), q(r, "month")), nil
		}},
		{"POST /api/pairs", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in service.PairRequest
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			p, undo, err := s.MakePair(v, in)
			return withUndo("pair", p, undo), err
		}},
		{"DELETE /api/pairs/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.Unpair(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},
		{"GET /api/chains", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) { return s.Chains(v), nil }},
		{"GET /api/chains/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Chain(v, r.PathValue("id"))
		}},
		{"POST /api/chains", h.putChain(true)},
		{"PUT /api/chains/{id}", h.putChain(false)},
		{"DELETE /api/chains/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteChain(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},

		// statements and documents
		{"POST /api/imports/sniff", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			name, data, err := file(w, r)
			if err != nil {
				return nil, err
			}
			return s.Sniff(v, name, data)
		}},
		{"POST /api/imports", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			name, data, err := file(w, r)
			if err != nil {
				return nil, err
			}
			req := service.ImportRequest{FileName: name, Data: data, Account: r.FormValue("account"), Format: r.FormValue("format")}
			if m := r.FormValue("mapping"); m != "" {
				var mp importer.CSVMapping
				if err := json.Unmarshal([]byte(m), &mp); err != nil {
					return nil, &service.Error{Status: 400, Code: "badRequest", Detail: "The column mapping is not valid JSON."}
				}
				req.Mapping = &mp
			}
			return s.Import(r.Context(), v, req)
		}},
		{"POST /api/imports/rows", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in service.RowsRequest
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.ImportRows(r.Context(), v, in)
		}},
		{"GET /api/imports", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Imports(v, q(r, "account"), q(r, "month")), nil
		}},
		{"DELETE /api/imports/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			n, undo, err := s.DeleteImport(v, r.PathValue("id"))
			return map[string]any{"removed": n, "undo": undo}, err
		}},
		{"POST /api/documents", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			name, data, err := file(w, r)
			if err != nil {
				return nil, err
			}
			doc, undo, err := s.UploadDocument(v, name, r.FormValue("kind"), r.FormValue("entity"), r.FormValue("link_txn"), r.FormValue("link_invoice"), data)
			return withUndo("document", doc, undo), err
		}},
		{"GET /api/documents/{id}/file", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			doc, f, err := s.DocumentFile(v, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			w.Header().Set("Content-Type", doc.Mime)
			w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": doc.FileName}))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
			_, _ = io.Copy(w, f)
			return nil, nil
		}},

		// invoices
		{"GET /api/invoices", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Invoices(v, service.InvoiceFilter{Entity: q(r, "entity"), Direction: q(r, "direction"), Status: q(r, "status"), Customer: q(r, "customer"), Q: q(r, "q")}), nil
		}},
		{"GET /api/invoices/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Invoice(v, r.PathValue("id"))
		}},
		{"GET /api/invoices/{id}/matches", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			d, err := s.Invoice(v, r.PathValue("id"))
			return d.Matches, err
		}},
		{"POST /api/invoices", h.putInvoice(true)},
		{"PUT /api/invoices/{id}", h.putInvoice(false)},
		{"DELETE /api/invoices/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteInvoice(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},
		{"POST /api/invoices/upload", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			name, data, err := file(w, r)
			if err != nil {
				return nil, err
			}
			inv, undo, err := s.UploadInvoice(v, name, data, r.FormValue("direction"), r.FormValue("entity"))
			return withUndo("invoice", inv, undo), err
		}},
		{"POST /api/allocations", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in service.AllocateRequest
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			a, undo, err := s.Allocate(v, in)
			return withUndo("allocation", a, undo), err
		}},
		{"DELETE /api/allocations/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.Unallocate(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},

		// plan, contracts, recurring
		{"GET /api/budgets/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Budget(v, r.PathValue("id"))
		}},
		{"POST /api/budgets", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Entity   string `json:"entity"`
				Year     int    `json:"year"`
				Name     string `json:"name"`
				CopyFrom string `json:"copy_from"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			b, undo, err := s.NewBudget(v, in.Entity, in.Year, in.Name, in.CopyFrom)
			return withUndo("budget", b, undo), err
		}},
		{"PUT /api/budgets/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Version string           `json:"version"`
				Lines   []fin.BudgetLine `json:"lines"`
				Replace bool             `json:"replace"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			b, undo, err := s.PutBudgetLines(v, r.PathValue("id"), in.Version, in.Lines, in.Replace)
			return withUndo("budget", b, undo), err
		}},
		{"POST /api/budgets/{id}/import", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ CSV string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			b, unknown, undo, err := s.ImportBudgetCSV(v, r.PathValue("id"), in.CSV)
			return map[string]any{"budget": b, "unknown": unknown, "undo": undo}, err
		}},
		{"POST /api/budgets/{id}/activate", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.ActivateBudget(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},
		{"GET /api/contracts", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) {
			return s.Contracts(v), nil
		}},
		{"POST /api/contracts", h.putContract(true)},
		{"PUT /api/contracts/{id}", h.putContract(false)},
		{"DELETE /api/contracts/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteContract(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},
		{"POST /api/contracts/crm-sync", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Entity string            `json:"entity"`
				Deals  []service.CRMDeal `json:"deals"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			c, u, undo, err := s.SyncCRM(v, in.Entity, in.Deals)
			return map[string]any{"created": c, "updated": u, "undo": undo}, err
		}},
		{"GET /api/recurring", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) {
			return s.RecurringItems(v), nil
		}},
		{"POST /api/recurring/detect", func(_ http.ResponseWriter, _ *http.Request, v service.Visitor) (any, error) {
			return s.DetectRecurring(v), nil
		}},
		{"POST /api/recurring", h.putRecurring(true)},
		{"PUT /api/recurring/{id}", h.putRecurring(false)},
		{"DELETE /api/recurring/{id}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			undo, err := s.DeleteRecurring(v, r.PathValue("id"))
			return map[string]any{"undo": undo}, err
		}},

		// month close
		{"GET /api/closes", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.Closes(v, q(r, "entity")), nil
		}},
		{"GET /api/closes/{entity}/{month}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.CloseStatus(v, r.PathValue("entity"), r.PathValue("month"), nil)
		}},
		{"POST /api/closes/{entity}/{month}", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				StatementBalances map[string]fin.Dec `json:"statement_balances"`
			}
			_ = decode(r, &in)
			c, undo, err := s.Close(v, r.PathValue("entity"), r.PathValue("month"), in.StatementBalances)
			return withUndo("close", c, undo), err
		}},
		{"POST /api/closes/{entity}/{month}/reopen", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ Reason string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			c, undo, err := s.Reopen(v, r.PathValue("entity"), r.PathValue("month"), in.Reason)
			return withUndo("close", c, undo), err
		}},

		// rates and crypto
		{"GET /api/rates", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.RatesList(v, strings.ToUpper(q(r, "base")), strings.ToUpper(q(r, "quote")), q(r, "from"), q(r, "to")), nil
		}},
		{"POST /api/rates", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in fin.Rate
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			rate, n, undo, err := s.AddRate(v, in)
			return map[string]any{"rate": rate, "reconverted": n, "undo": undo}, err
		}},
		{"POST /api/rates/fetch", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct{ Source, From, To string }
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			n, undo, err := s.FetchRates(r.Context(), v, in.Source, in.From, in.To)
			return map[string]any{"added": n, "undo": undo}, err
		}},
		{"GET /api/lots", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.LotsList(v, q(r, "account")), nil
		}},
		{"GET /api/valuations", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			return s.ValuationsList(v, q(r, "account")), nil
		}},
		{"POST /api/valuations", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			var in struct {
				Account  string  `json:"account"`
				Token    string  `json:"token"`
				Date     string  `json:"date"`
				PriceUSD fin.Dec `json:"price_usd"`
				Source   string  `json:"source"`
			}
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			val, undo, err := s.Remeasure(v, in.Account, in.Token, in.Date, in.PriceUSD, in.Source)
			return withUndo("valuation", val, undo), err
		}},

		// reports
		{"GET /api/reports/investor-update", func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			md, err := s.InvestorUpdate(v, q(r, "month"))
			return map[string]any{"markdown": md}, err
		}},
		{"GET /api/reports/{id}", func(w http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
			id := r.PathValue("id")
			p := service.ReportParams{Entity: q(r, "entity"), From: q(r, "from"), To: q(r, "to"), Basis: q(r, "basis"), Version: q(r, "version")}
			if strings.HasSuffix(id, ".csv") {
				data, name, err := s.ReportCSV(v, strings.TrimSuffix(id, ".csv"), q(r, "table"), p, q(r, "dialect") == "cz")
				if err != nil {
					return nil, err
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(data)
				return nil, nil
			}
			return s.Report(v, id, p)
		}},
	}
}

func (h *Handler) putEntity(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Entity
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		e, undo, err := h.svc.PutEntity(v, in, create)
		return withUndo("entity", e, undo), err
	}
}

func (h *Handler) putAccount(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Account
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		a, undo, err := h.svc.PutAccount(v, in, create)
		return withUndo("account", a, undo), err
	}
}

func (h *Handler) putCounterparty(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Counterparty
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		c, undo, err := h.svc.PutCounterparty(v, in, create)
		return withUndo("counterparty", c, undo), err
	}
}

func (h *Handler) putTemplate(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Template
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		t, undo, err := h.svc.PutTemplate(v, in, create)
		return withUndo("template", t, undo), err
	}
}

func (h *Handler) putRule(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in struct {
			fin.Rule
			Template *fin.Template `json:"template_new"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		rule, undo, err := h.svc.PutRule(v, in.Rule, in.Template, create)
		return withUndo("rule", rule, undo), err
	}
}

func (h *Handler) putChain(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Chain
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		c, undo, err := h.svc.PutChain(v, in, create)
		return withUndo("chain", c, undo), err
	}
}

func (h *Handler) putInvoice(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Invoice
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		inv, undo, err := h.svc.PutInvoice(v, in, create)
		return withUndo("invoice", inv, undo), err
	}
}

func (h *Handler) putContract(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Contract
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		c, undo, err := h.svc.PutContract(v, in, create)
		return withUndo("contract", c, undo), err
	}
}

func (h *Handler) putRecurring(create bool) func(http.ResponseWriter, *http.Request, service.Visitor) (any, error) {
	return func(_ http.ResponseWriter, r *http.Request, v service.Visitor) (any, error) {
		var in fin.Recurring
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if !create {
			in.ID = r.PathValue("id")
		}
		rc, undo, err := h.svc.PutRecurring(v, in, create)
		return withUndo("recurring", rc, undo), err
	}
}
