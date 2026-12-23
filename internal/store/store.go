// Package store keeps aefin's records in the finance data repository: one
// YAML file per record, one commit per write, an in-memory cache for
// reads. The git engine (clone, recovery, background push and fetch,
// packing) is aemarket's platform package gitdb; this package holds only
// aefin's layout and cache.
package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing/object"
	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aeman/pkg/gitstore"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/gitdb"

	"github.com/aenix-io/aefin/pkg/fin"
)

// The repository layout. Dated records live in month folders so that a
// year of statements is a few hundred small folders, not one huge one.
const (
	SettingsPath   = "settings.yaml"
	CategoriesPath = "categories.yaml"
	PolicyPath     = "access/policy.yaml"
)

// Paths of the records.
func EntityPath(id string) string       { return "entities/" + id + ".yaml" }
func AccountPath(id string) string      { return "accounts/" + id + ".yaml" }
func ImportPath(i fin.Import) string    { return "imports/" + monthDir(i.To) + "/" + i.ID + ".yaml" }
func TxnPath(t fin.Txn) string          { return "txns/" + monthDir(t.Date) + "/" + t.ID + ".yaml" }
func CounterpartyPath(id string) string { return "counterparties/" + id + ".yaml" }
func InvoicePath(i fin.Invoice) string {
	return "invoices/" + yearDir(i.IssueDate) + "/" + i.ID + ".yaml"
}
func AllocationPath(id string) string { return "allocations/" + id + ".yaml" }
func PairPath(id string) string       { return "pairs/" + id + ".yaml" }
func ChainPath(id string) string      { return "chains/" + id + ".yaml" }
func RulePath(id string) string       { return "rules/" + id + ".yaml" }
func TemplatePath(id string) string   { return "templates/" + id + ".yaml" }
func DimPath(kind string) string      { return "dims/" + kind + ".yaml" }
func MapPath(entity string) string    { return "maps/" + entity + ".yaml" }
func BudgetPath(id string) string     { return "budgets/" + id + ".yaml" }
func RatesPath(source, month string) string {
	return "rates/" + source + "/" + month + ".yaml"
}
func DocumentPath(d fin.Document) string { return "documents/" + monthDir(d.At) + "/" + d.ID + ".yaml" }
func ContractPath(id string) string      { return "contracts/" + id + ".yaml" }
func RecurringPath(id string) string     { return "recurring/" + id + ".yaml" }
func ClosePath(entity, month string) string {
	return "closes/" + entity + "/" + month + ".yaml"
}
func LotPath(id string) string       { return "lots/" + id + ".yaml" }
func ValuationPath(id string) string { return "valuations/" + id + ".yaml" }
func AuditPath(e AuditEvent) string  { return "audit/" + monthDir(e.At) + "/" + e.ID + ".yaml" }

func monthDir(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return "undated"
}

func yearDir(date string) string {
	if len(date) >= 4 {
		return date[:4]
	}
	return "undated"
}

// AuditEvent is a sign-in, sign-out, MCP token grant or export.
type AuditEvent struct {
	ID     string `yaml:"id" json:"id"`
	Kind   string `yaml:"kind" json:"kind"`
	Actor  string `yaml:"actor" json:"actor"`
	At     string `yaml:"at" json:"at"`
	What   string `yaml:"what,omitempty" json:"what"`
	Count  int    `yaml:"count,omitempty" json:"count"`
	Detail string `yaml:"detail,omitempty" json:"detail"`
}

// Write is one file of a commit: Value is a record (or a slice of rates)
// to marshal at Path; nil deletes the file.
type Write struct {
	Path  string
	Value any
}

// BrokenFile is a file of the repository that did not decode: its record
// is missing from the screens and writes to it are refused.
type BrokenFile struct {
	Path string `json:"path"`
	Err  string `json:"error"`
}

// ErrBroken refuses a write to a file that did not decode.
var ErrBroken = errors.New("this record's file in the data repository is damaged; fix it in the repository first")

// Store is the cache over the data repository.
type Store struct {
	db  *gitdb.DB
	log *slog.Logger

	mu      sync.RWMutex
	files   map[string]any // path → decoded record (value, not pointer)
	data    fin.Dataset
	policy  access.Policy
	audit   []AuditEvent
	broken  map[string]string
	version uint64
}

// Options configures Open.
type Options struct {
	Dir    string
	Remote gitstore.Remote
	Git    gitstore.Options
	Log    *slog.Logger
	// Init are the files of the first commit of an empty repository
	// (default categories, dimensions, settings).
	Init []Write
}

// Open opens or clones the data repository and loads it.
func Open(ctx context.Context, o Options) (*Store, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	s := &Store{log: o.Log, files: map[string]any{}, broken: map[string]string{}}
	init, err := encode(o.Init)
	if err != nil {
		return nil, err
	}
	db, err := gitdb.Open(ctx, gitdb.Options{
		Dir: o.Dir, Remote: o.Remote, Git: o.Git, Log: o.Log, Name: "fin",
		Init: init,
		Load: s.load,
	})
	if err != nil {
		return nil, err
	}
	s.db = db
	return s, nil
}

// Run pushes and fetches in the background until ctx ends.
func (s *Store) Run(ctx context.Context) { s.db.Run(ctx, 0) }

// Sync pushes and fetches once.
func (s *Store) Sync(ctx context.Context) error { return s.db.Sync(ctx) }

// Err is the last sync failure.
func (s *Store) Err() error { return s.db.Err() }

// DB is the data repository, for the assistant's per-user spaces under
// assistant/ (the store skips that folder when it loads).
func (s *Store) DB() *gitdb.DB { return s.db }

// Head is the repository's head commit.
func (s *Store) Head() string { return s.db.Head().String() }

func encode(ws []Write) ([]gitstore.FileWrite, error) {
	out := make([]gitstore.FileWrite, 0, len(ws))
	for _, w := range ws {
		if w.Value == nil {
			out = append(out, gitstore.FileWrite{Path: w.Path})
			continue
		}
		raw, err := yaml.Marshal(w.Value)
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", w.Path, err)
		}
		out = append(out, gitstore.FileWrite{Path: w.Path, Data: raw})
	}
	return out, nil
}

// load reads every file at the head into the cache; gitdb calls it on open
// and after a replay that brought others' commits.
func (s *Store) load(repo *gitstore.Repo) error {
	files := map[string]any{}
	broken := map[string]string{}
	head := repo.Head()
	if !head.IsZero() {
		c, err := repo.CommitObject(head)
		if err != nil {
			return err
		}
		tree, err := c.Tree()
		if err != nil {
			return err
		}
		err = gitdb.WalkFiles(tree, func(f *object.File) error {
			if !strings.HasSuffix(f.Name, ".yaml") {
				return nil
			}
			rd, err := f.Reader()
			if err != nil {
				return err
			}
			raw, err := io.ReadAll(rd)
			_ = rd.Close()
			if err != nil {
				return err
			}
			v, err := decode(f.Name, raw)
			switch {
			case errors.Is(err, errUnknown):
				return nil
			case err != nil:
				s.log.Warn("fin: a file of the data repository does not decode; it is skipped", "path", f.Name, "err", err)
				broken[f.Name] = err.Error()
				return nil
			}
			files[f.Name] = v
			return nil
		})
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files, s.broken = files, broken
	s.rebuild(nil)
	s.version++
	return nil
}

var errUnknown = errors.New("not a record path")

// decode reads a file by its path.
func decode(p string, raw []byte) (any, error) {
	top := strings.SplitN(p, "/", 2)[0]
	switch {
	case p == SettingsPath:
		return dec[fin.Settings](raw)
	case p == CategoriesPath:
		return dec[[]fin.Category](raw)
	case p == PolicyPath:
		return dec[access.Policy](raw)
	}
	switch top {
	case "entities":
		return dec[fin.Entity](raw)
	case "accounts":
		return dec[fin.Account](raw)
	case "imports":
		return dec[fin.Import](raw)
	case "txns":
		return dec[fin.Txn](raw)
	case "counterparties":
		return dec[fin.Counterparty](raw)
	case "invoices":
		return dec[fin.Invoice](raw)
	case "allocations":
		return dec[fin.Allocation](raw)
	case "pairs":
		return dec[fin.Pair](raw)
	case "chains":
		return dec[fin.Chain](raw)
	case "rules":
		return dec[fin.Rule](raw)
	case "templates":
		return dec[fin.Template](raw)
	case "dims":
		return dec[fin.DimKind](raw)
	case "maps":
		return dec[fin.AccountMap](raw)
	case "budgets":
		return dec[fin.Budget](raw)
	case "rates":
		return dec[[]fin.Rate](raw)
	case "documents":
		return dec[fin.Document](raw)
	case "contracts":
		return dec[fin.Contract](raw)
	case "recurring":
		return dec[fin.Recurring](raw)
	case "closes":
		return dec[fin.Close](raw)
	case "lots":
		return dec[fin.Lot](raw)
	case "valuations":
		return dec[fin.Valuation](raw)
	case "audit":
		return dec[AuditEvent](raw)
	}
	return nil, errUnknown
}

func dec[T any](raw []byte) (any, error) {
	var v T
	if err := yaml.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

// Version is a record's version: the hash of the YAML the store writes.
func Version(v any) string { return gitdb.Version(v) }

// rebuild derives the dataset from the files. tops limits it to the
// changed top folders (nil: all). The caller holds mu.
func (s *Store) rebuild(tops map[string]bool) {
	all := tops == nil
	want := func(t string) bool { return all || tops[t] }
	d := &s.data
	if want(SettingsPath) {
		d.Settings = fin.Settings{ReportingCurrency: "USD", HistoryFrom: "2026-01", RunwayMonths: 3, Large: fin.D(5000)}
		if v, ok := s.files[SettingsPath].(fin.Settings); ok {
			d.Settings = v
		}
	}
	if want(CategoriesPath) {
		d.Categories = nil
		if v, ok := s.files[CategoriesPath].([]fin.Category); ok {
			d.Categories = v
		}
	}
	if want(PolicyPath) || want("access") {
		s.policy = access.Policy{}
		if v, ok := s.files[PolicyPath].(access.Policy); ok {
			s.policy = v
		}
	}
	collect := func(top string) []any {
		var out []any
		for p, v := range s.files {
			if strings.HasPrefix(p, top+"/") {
				out = append(out, v)
			}
		}
		return out
	}
	if want("entities") {
		d.Entities = typed[fin.Entity](collect("entities"))
		sort.Slice(d.Entities, func(i, j int) bool { return d.Entities[i].ID < d.Entities[j].ID })
	}
	if want("accounts") {
		d.Accounts = typed[fin.Account](collect("accounts"))
		sort.Slice(d.Accounts, func(i, j int) bool {
			a, b := d.Accounts[i], d.Accounts[j]
			if a.EntityID != b.EntityID {
				return a.EntityID < b.EntityID
			}
			return a.Name < b.Name
		})
	}
	if want("imports") {
		d.Imports = typed[fin.Import](collect("imports"))
		sort.Slice(d.Imports, func(i, j int) bool { return d.Imports[i].At > d.Imports[j].At })
	}
	if want("txns") {
		ts := typed[fin.Txn](collect("txns"))
		for i := range ts {
			ts[i].Version = Version(ts[i])
		}
		sort.Slice(ts, func(i, j int) bool {
			if ts[i].Date != ts[j].Date {
				return ts[i].Date > ts[j].Date
			}
			return ts[i].ID > ts[j].ID
		})
		d.Txns = ts
	}
	if want("counterparties") {
		cs := typed[fin.Counterparty](collect("counterparties"))
		for i := range cs {
			cs[i].Version = Version(cs[i])
		}
		sort.Slice(cs, func(i, j int) bool { return strings.ToLower(cs[i].Name) < strings.ToLower(cs[j].Name) })
		d.Counterparties = cs
	}
	if want("invoices") {
		is := typed[fin.Invoice](collect("invoices"))
		for i := range is {
			is[i].Version = Version(is[i])
		}
		sort.Slice(is, func(i, j int) bool { return is[i].IssueDate > is[j].IssueDate })
		d.Invoices = is
	}
	if want("allocations") {
		d.Allocations = typed[fin.Allocation](collect("allocations"))
		sort.Slice(d.Allocations, func(i, j int) bool { return d.Allocations[i].ID < d.Allocations[j].ID })
	}
	if want("pairs") {
		d.Pairs = typed[fin.Pair](collect("pairs"))
		sort.Slice(d.Pairs, func(i, j int) bool { return d.Pairs[i].ID < d.Pairs[j].ID })
	}
	if want("chains") {
		cs := typed[fin.Chain](collect("chains"))
		for i := range cs {
			cs[i].Version = Version(cs[i])
		}
		sort.Slice(cs, func(i, j int) bool { return cs[i].ID < cs[j].ID })
		d.Chains = cs
	}
	if want("rules") {
		rs := typed[fin.Rule](collect("rules"))
		for i := range rs {
			rs[i].Version = Version(rs[i])
		}
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].Priority != rs[j].Priority {
				return rs[i].Priority < rs[j].Priority
			}
			return rs[i].ID < rs[j].ID
		})
		d.Rules = rs
	}
	if want("templates") {
		ts := typed[fin.Template](collect("templates"))
		for i := range ts {
			ts[i].Version = Version(ts[i])
		}
		sort.Slice(ts, func(i, j int) bool { return ts[i].Name < ts[j].Name })
		d.Templates = ts
	}
	if want("dims") {
		d.Dims = typed[fin.DimKind](collect("dims"))
		sort.Slice(d.Dims, func(i, j int) bool { return d.Dims[i].ID < d.Dims[j].ID })
	}
	if want("maps") {
		ms := typed[fin.AccountMap](collect("maps"))
		for i := range ms {
			ms[i].Version = Version(ms[i])
		}
		sort.Slice(ms, func(i, j int) bool { return ms[i].EntityID < ms[j].EntityID })
		d.AccountMaps = ms
	}
	if want("budgets") {
		bs := typed[fin.Budget](collect("budgets"))
		for i := range bs {
			bs[i].Version = Version(bs[i])
		}
		sort.Slice(bs, func(i, j int) bool { return bs[i].ID < bs[j].ID })
		d.Budgets = bs
	}
	if want("rates") {
		var rs []fin.Rate
		for _, v := range collect("rates") {
			rs = append(rs, v.([]fin.Rate)...)
		}
		sort.Slice(rs, func(i, j int) bool {
			if rs[i].Date != rs[j].Date {
				return rs[i].Date < rs[j].Date
			}
			return rs[i].Base+rs[i].Quote+rs[i].Source < rs[j].Base+rs[j].Quote+rs[j].Source
		})
		d.Rates = rs
	}
	if want("documents") {
		d.Documents = typed[fin.Document](collect("documents"))
		sort.Slice(d.Documents, func(i, j int) bool { return d.Documents[i].At > d.Documents[j].At })
	}
	if want("contracts") {
		cs := typed[fin.Contract](collect("contracts"))
		for i := range cs {
			cs[i].Version = Version(cs[i])
		}
		sort.Slice(cs, func(i, j int) bool { return cs[i].Start < cs[j].Start })
		d.Contracts = cs
	}
	if want("recurring") {
		rs := typed[fin.Recurring](collect("recurring"))
		for i := range rs {
			rs[i].Version = Version(rs[i])
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
		d.Recurring = rs
	}
	if want("closes") {
		d.Closes = typed[fin.Close](collect("closes"))
		sort.Slice(d.Closes, func(i, j int) bool {
			if d.Closes[i].EntityID != d.Closes[j].EntityID {
				return d.Closes[i].EntityID < d.Closes[j].EntityID
			}
			return d.Closes[i].Month < d.Closes[j].Month
		})
	}
	if want("lots") {
		d.Lots = typed[fin.Lot](collect("lots"))
		sort.Slice(d.Lots, func(i, j int) bool { return d.Lots[i].Acquired+d.Lots[i].ID < d.Lots[j].Acquired+d.Lots[j].ID })
	}
	if want("valuations") {
		d.Valuations = typed[fin.Valuation](collect("valuations"))
		sort.Slice(d.Valuations, func(i, j int) bool {
			return d.Valuations[i].Date+d.Valuations[i].ID < d.Valuations[j].Date+d.Valuations[j].ID
		})
	}
	if want("audit") {
		s.audit = typed[AuditEvent](collect("audit"))
		sort.Slice(s.audit, func(i, j int) bool { return s.audit[i].At > s.audit[j].At })
	}
}

func typed[T any](xs []any) []T {
	out := make([]T, 0, len(xs))
	for _, x := range xs {
		out = append(out, x.(T))
	}
	return out
}

// Data is the current dataset. Its slices are shared: read them, never
// change them; build Writes instead.
func (s *Store) Data() fin.Dataset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data
}

// DataVersion is the dataset with the cache's version, which changes with
// every write and reload.
func (s *Store) DataVersion() (fin.Dataset, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data, s.version
}

// File is the decoded record at a path, if any.
func (s *Store) File(p string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.files[p]
	return v, ok
}

// Policy is the access policy.
func (s *Store) Policy() access.Policy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.policy
}

// Audit is the audit log, newest first.
func (s *Store) Audit() []AuditEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.audit
}

// BrokenFiles lists the files that did not decode.
func (s *Store) BrokenFiles() []BrokenFile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]BrokenFile, 0, len(s.broken))
	for p, e := range s.broken {
		out = append(out, BrokenFile{p, e})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Apply writes files as one commit by actor and mirrors them in the cache.
func (s *Store) Apply(actor, summary string, ws []Write) error {
	return s.db.Locked(func() error { return s.applyHeld(actor, summary, ws) })
}

// Update runs build on the current dataset and files with the write lock
// held from the read to the commit, so no other write lands in between.
// An error from build is returned as is and nothing is written.
func (s *Store) Update(actor, summary string, build func(d *fin.Dataset, file func(string) (any, bool)) ([]Write, error)) error {
	return s.db.Locked(func() error {
		s.mu.RLock()
		d := s.data
		s.mu.RUnlock()
		ws, err := build(&d, s.File)
		if err != nil {
			return err
		}
		return s.applyHeld(actor, summary, ws)
	})
}

func (s *Store) applyHeld(actor, summary string, ws []Write) error {
	if len(ws) == 0 {
		return nil
	}
	s.mu.RLock()
	for _, w := range ws {
		if _, bad := s.broken[w.Path]; bad {
			s.mu.RUnlock()
			return fmt.Errorf("%s: %w", w.Path, ErrBroken)
		}
	}
	s.mu.RUnlock()
	files, err := encode(ws)
	if err != nil {
		return err
	}
	// Round-trip each value through YAML so the cache holds exactly what
	// the repository does (versions hash the same bytes).
	decoded := make([]any, len(files))
	for i, f := range files {
		if f.Data == nil {
			continue
		}
		v, err := decode(f.Path, f.Data)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		decoded[i] = v
	}
	return s.db.CommitHeld(actor, summary, files, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		tops := map[string]bool{}
		for i, f := range files {
			if f.Data == nil {
				delete(s.files, f.Path)
			} else {
				s.files[f.Path] = decoded[i]
			}
			top := strings.SplitN(f.Path, "/", 2)[0]
			if top == path.Base(f.Path) {
				top = f.Path
			}
			tops[top] = true
		}
		s.rebuild(tops)
		s.version++
	})
}
