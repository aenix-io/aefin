package service

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/access"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
	"github.com/aenix-io/aefin/pkg/report"
)

// ReportIDs are the reports the API serves.
var ReportIDs = []string{"home", "monthly", "planfact", "pnl", "cashflow", "forecast13w", "forecast12m", "runway", "people", "customers", "investor", "accountant", "intercompany"}

// ReportParams are a report's parameters.
type ReportParams struct {
	Entity, From, To, Basis, Version string
}

// Report computes a report; results are cached per data version.
func (s *Service) Report(v Visitor, id string, p ReportParams) (report.Report, error) {
	d, ver := s.store.DataVersion()
	o := report.Options{Entity: p.Entity, From: p.From, To: p.To, Basis: p.Basis, Today: s.today(), Admin: v.Admin, Version: p.Version}
	if o.Entity != "" {
		if _, ok := newIndex(&d).Entity(o.Entity); !ok {
			return report.Report{}, notFound("entity", o.Entity)
		}
	}
	if o.To == "" {
		o.To = fin.Month(o.Today)
	}
	if o.From == "" {
		o.From = o.To[:4] + "-01"
	}
	if o.From > o.To {
		return report.Report{}, invalid("The period starts after it ends.")
	}
	if o.Basis == "" {
		o.Basis = "cash"
	}
	key := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%v|%s", id, o.Entity, o.From, o.To, o.Basis, o.Version, o.Admin, o.Today)
	s.cacheMu.Lock()
	if s.cacheV != ver {
		s.cache, s.cacheV = map[string]cached{}, ver
	}
	if c, ok := s.cache[key]; ok {
		s.cacheMu.Unlock()
		return c.v.(report.Report), nil
	}
	s.cacheMu.Unlock()
	var r report.Report
	switch id {
	case "home":
		r = report.Home(&d, o)
	case "monthly":
		r = report.MonthlyPack(&d, o)
	case "planfact":
		r = report.PlanFact(&d, o)
	case "pnl":
		r = report.PnL(&d, o)
	case "cashflow":
		r = report.CashFlow(&d, o)
	case "forecast13w":
		r = report.Forecast13W(&d, o)
	case "forecast12m":
		r = report.Forecast12M(&d, o)
	case "runway":
		r = report.Runway(&d, o)
	case "people":
		r = report.People(&d, o)
	case "customers":
		r = report.Customers(&d, o)
	case "investor":
		r = report.Investor(&d, o)
	case "accountant":
		if !v.Edit {
			return report.Report{}, errReadOnly
		}
		r = report.AccountantExport(&d, o)
	case "intercompany":
		r = report.Intercompany(&d, o)
	default:
		return report.Report{}, notFound("report", id)
	}
	s.cacheMu.Lock()
	if s.cacheV == ver {
		s.cache[key] = cached{r}
	}
	s.cacheMu.Unlock()
	return r, nil
}

// ReportCSV exports one table of a report. Exports need edit access and
// are recorded in the audit log.
func (s *Service) ReportCSV(v Visitor, id, table string, p ReportParams, czech bool) ([]byte, string, error) {
	if err := v.canEdit(); err != nil {
		return nil, "", err
	}
	r, err := s.Report(v, id, p)
	if err != nil {
		return nil, "", err
	}
	for _, t := range r.Tables {
		if table == "" || t.ID == table {
			var out []byte
			if czech {
				out = report.CSVCzech(t, r.Currency)
			} else {
				out = report.CSV(t, r.Currency)
			}
			s.RecordAudit(v.Login, "export", id+"/"+t.ID, len(t.Rows), p.Entity+" "+p.From+".."+p.To)
			name := fmt.Sprintf("aefin-%s-%s-%s-%s.csv", id, t.ID, firstNonEmpty(p.Entity, "group"), strings.ReplaceAll(p.From+"_"+p.To, "-", ""))
			return out, name, nil
		}
	}
	return nil, "", notFound("table", table)
}

// InvestorUpdate drafts the monthly investor update.
func (s *Service) InvestorUpdate(v Visitor, month string) (string, error) {
	d := s.store.Data()
	if month == "" {
		month = fin.Month(s.today())
	}
	o := report.Options{From: month[:4] + "-01", To: month, Basis: "cash", Today: s.today(), Admin: v.Admin}
	return report.InvestorUpdate(&d, o), nil
}

// ---------- access, audit, history, status ----------

// Access is the visitor's own access, for the shell.
type Access struct {
	Login    string `json:"login"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	CanWrite bool   `json:"can_write"`
	CanAdmin bool   `json:"can_admin"`
	Links    []Link `json:"links"`
}

// AccessOf answers GET /api/access.
func (s *Service) AccessOf(v Visitor) Access {
	role := ""
	switch {
	case v.Admin:
		role = "admin"
	case v.Edit:
		role = "editor"
	case v.View:
		role = "viewer"
	}
	name := v.Name
	if name == "" {
		name = s.store.Policy().DisplayNames()[v.Login]
	}
	links := s.Products
	if links == nil {
		links = []Link{}
	}
	return Access{Login: v.Login, Name: name, Role: role, CanWrite: v.Edit, CanAdmin: v.Admin, Links: links}
}

// AccessPolicy is the current policy (the platform's sign-in reads it).
func (s *Service) AccessPolicy() (access.Policy, error) { return s.store.Policy(), nil }

// SetAccessPolicy saves the policy as one commit.
func (s *Service) SetAccessPolicy(actor string, p access.Policy) error {
	return s.store.Apply(actor, "save the access policy", []store.Write{{Path: store.PolicyPath, Value: p}})
}

// RecordAudit writes an audit event; failures are logged, not returned.
func (s *Service) RecordAudit(actor, kind, what string, count int, detail string) {
	e := store.AuditEvent{ID: NewID("ev_"), Kind: kind, Actor: actor, At: s.stamp(), What: what, Count: count, Detail: detail}
	if err := s.store.Apply(actor, "audit: "+kind, []store.Write{{Path: store.AuditPath(e), Value: e}}); err != nil {
		s.log.Warn("fin: the audit record could not be written", "kind", kind, "actor", actor, "err", err)
	}
}

// AuditLog answers the audit log (admins).
func (s *Service) AuditLog(v Visitor, month string) ([]store.AuditEvent, error) {
	if err := v.canAdmin(); err != nil {
		return nil, err
	}
	out := []store.AuditEvent{}
	for _, e := range s.store.Audit() {
		if month == "" || strings.HasPrefix(e.At, month) {
			out = append(out, e)
		}
		if len(out) == 1000 {
			break
		}
	}
	return out, nil
}

// history lists who changed a record's file, newest first.
func (s *Service) history(path string) []HistoryEntry {
	hs, err := s.store.RecordHistory(path, 50)
	if err != nil {
		s.log.Warn("fin: the history could not be read", "path", path, "err", err)
		return nil
	}
	out := make([]HistoryEntry, len(hs))
	for i, h := range hs {
		out[i] = HistoryEntry{Actor: h.Actor, At: h.At, Summary: h.Summary}
	}
	return out
}

// Status is the operations status.
type Status struct {
	Sync        string             `json:"sync"`
	Head        string             `json:"head"`
	BrokenFiles []store.BrokenFile `json:"broken_files"`
	LastBackup  map[string]any     `json:"last_backup"`
	Counts      map[string]int     `json:"counts"`
	// Repository says what is wrong with the objects of the git
	// repositories: a clone repaired after damage, holes in the history.
	Repository RepositoryStatus `json:"repository"`
}

// RepositoryStatus is the state of the git repositories: "ok" or "damaged"
// with a sentence for each problem. CheckedAt is when the whole history was
// last read, empty before the first time since the start.
type RepositoryStatus struct {
	State     string   `json:"state"`
	Problems  []string `json:"problems"`
	CheckedAt string   `json:"checked_at"`
}

// RepositoryStatus is the state of the git repositories.
func (s *Service) RepositoryStatus() RepositoryStatus {
	h := s.store.DB().Health()
	st := RepositoryStatus{State: "ok", Problems: []string{}}
	if h.Degraded() {
		st.State, st.Problems = "damaged", h.Problems()
	}
	if !h.CheckedAt.IsZero() {
		st.CheckedAt = h.CheckedAt.UTC().Format(time.RFC3339)
	}
	return st
}

// StatusOf answers GET /api/status.
func (s *Service) StatusOf(lastBackup map[string]any) Status {
	d := s.store.Data()
	st := Status{Sync: "ok", Head: s.store.Head(), BrokenFiles: s.store.BrokenFiles(), LastBackup: lastBackup,
		Counts: map[string]int{"entities": len(d.Entities), "accounts": len(d.Accounts), "txns": len(d.Txns), "invoices": len(d.Invoices), "rules": len(d.Rules)}}
	if err := s.store.Err(); err != nil {
		st.Sync = "pending: " + err.Error()
	}
	st.Repository = s.RepositoryStatus()
	return st
}

var _ = strconv.Itoa
