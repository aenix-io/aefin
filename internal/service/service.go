// Package service is aefin's business layer: every read and write the REST
// API and the MCP tools offer, with the access checks, the closed-month
// lock, validation, conversion and undo. It never talks HTTP.
package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

// Visitor is who asks: the user id and their rights. MCP marks a request
// that came over MCP: confirming categorisation and closing months are
// refused there.
type Visitor struct {
	Login string
	Name  string
	View  bool
	Edit  bool
	Admin bool
	MCP   bool
}

// Error is a failure the caller shows to people: an HTTP status, a code
// and a sentence. Problems name fields; Current carries the record a 409
// conflict found.
type Error struct {
	Status   int
	Code     string
	Detail   string
	Problems []FieldProblem
	Current  any
	Extra    map[string]any
}

// FieldProblem names a field of a request that is wrong.
type FieldProblem struct {
	Path   string `json:"path"`
	Detail string `json:"detail"`
}

func (e *Error) Error() string { return e.Detail }

func fail(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Detail: fmt.Sprintf(format, args...)}
}

func invalid(format string, args ...any) *Error {
	return fail(422, "invalid", format, args...)
}

func notFound(what, id string) *Error {
	return fail(404, "notFound", "There is no %s %q.", what, id)
}

func conflict(current any) *Error {
	return &Error{Status: 409, Code: "conflict", Detail: "Someone changed this record after you opened it. Look at the current version and apply your change again.", Current: current}
}

var (
	errReadOnly = fail(403, "readOnly", "You can only read in aefin. Ask the owner for editor access.")
	errAdmin    = fail(403, "adminRequired", "Only the owner can do this.")
	errMCP      = fail(403, "notOverMCP", "This is confirmed by the owner in the aefin interface, not over MCP.")
)

func (v Visitor) canEdit() error {
	if !v.Edit {
		return errReadOnly
	}
	return nil
}

func (v Visitor) canAdmin() error {
	if !v.Admin {
		return errAdmin
	}
	return nil
}

// ownerOnly is for confirming categorisation and closing or reopening a
// month: admins only, and never over MCP.
func (v Visitor) ownerOnly() error {
	if v.MCP {
		return errMCP
	}
	return v.canAdmin()
}

// Service is aefin's business layer.
type Service struct {
	store *store.Store
	blobs *blobstore.Store
	log   *slog.Logger
	now   func() time.Time
	// Rates fetches official rates (ČNB, ECB); nil disables fetching.
	Rates RateFetcher
	// Products are the sibling products' sections for the shared sidebar.
	Products []Link
	// Event, when set, hears what happened (a statement imported), for
	// the users' alert rules.
	Event func(e Event)

	undoMu sync.Mutex
	undo   map[string]undoEntry
	order  []string

	cacheMu sync.Mutex
	cache   map[string]cached
	cacheV  uint64
}

// Event is something that happened in the data: Kind names it, Fields
// carry what alert rules match on, Link opens it.
type Event struct {
	Kind, Title, Link, Actor string
	Fields                   map[string]any
}

func (s *Service) emit(e Event) {
	if s.Event != nil {
		s.Event(e)
	}
}

// Link is a sibling product's section in the shared sidebar.
type Link struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	URL    string `json:"url"`
	Icon   string `json:"icon"`
	Access string `json:"access"`
}

type cached struct {
	v any
}

// New builds the service over the store and the blob store.
func New(st *store.Store, blobs *blobstore.Store, log *slog.Logger, now func() time.Time) *Service {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, blobs: blobs, log: log, now: now, undo: map[string]undoEntry{}, cache: map[string]cached{}}
}

// Store is the underlying store (the server's health check reads it).
func (s *Service) Store() *store.Store { return s.store }

// Blobs is the file store.
func (s *Service) Blobs() *blobstore.Store { return s.blobs }

func (s *Service) today() string { return s.now().UTC().Format("2006-01-02") }
func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339) }

// NewID makes a short random id with a prefix ("t_3f9a…").
func NewID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// ---------- writes with undo ----------

// undoEntry is what undoing a write puts back: each path's value before
// the write, and the value the write left (to see whether anything changed
// it since).
type undoEntry struct {
	Actor   string
	Summary string
	Before  []store.Write
	After   []store.Write
	At      time.Time
}

const maxUndo = 2000

// commit writes ws as one commit, after checking that none of them touches
// a closed month (unless allowClosed), and returns the undo token.
func (s *Service) commit(v Visitor, summary string, build func(d *fin.Dataset) ([]store.Write, error)) (string, error) {
	var token string
	err := s.store.Update(v.Login, summary, func(d *fin.Dataset, file func(string) (any, bool)) ([]store.Write, error) {
		ws, err := build(d)
		if err != nil {
			return nil, err
		}
		if len(ws) == 0 {
			return nil, nil
		}
		before := make([]store.Write, 0, len(ws))
		for _, w := range ws {
			old, ok := file(w.Path)
			if !ok {
				old = nil
			}
			before = append(before, store.Write{Path: w.Path, Value: old})
		}
		token = s.remember(undoEntry{Actor: v.Login, Summary: summary, Before: before, After: ws, At: s.now()})
		return ws, nil
	})
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return "", e
		}
		if errors.Is(err, store.ErrBroken) {
			return "", fail(409, "brokenFile", "%s", err.Error())
		}
		s.log.Warn("fin: a write failed", "summary", summary, "actor", v.Login, "err", err)
		return "", fail(500, "writeFailed", "The change could not be saved. Try again; if it keeps failing, tell an administrator.")
	}
	return token, nil
}

func (s *Service) remember(e undoEntry) string {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	token := NewID("u_")
	s.undo[token] = e
	s.order = append(s.order, token)
	for len(s.order) > maxUndo {
		delete(s.undo, s.order[0])
		s.order = s.order[1:]
	}
	return token
}

// Undo reverts the write the token names as a new commit. It is refused
// when the records changed since or when it would change a closed month.
func (s *Service) Undo(v Visitor, token string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	s.undoMu.Lock()
	e, ok := s.undo[token]
	s.undoMu.Unlock()
	if !ok {
		return "", fail(410, "undoExpired", "This change can no longer be undone from here. Its history stays in the record.")
	}
	if e.Actor != v.Login && !v.Admin {
		return "", fail(403, "notYours", "Only the person who made this change, or the owner, can undo it.")
	}
	redo, err := s.commit(v, "undo: "+e.Summary, func(d *fin.Dataset) ([]store.Write, error) {
		for _, w := range e.After {
			cur, _ := s.store.File(w.Path)
			if !sameValue(cur, w.Value) {
				return nil, fail(409, "changedSince", "These records changed after this change was made, so it cannot be undone automatically.")
			}
		}
		for _, w := range append(append([]store.Write{}, e.Before...), e.After...) {
			if t, ok := w.Value.(fin.Txn); ok && fin.LockedFor(d.Closes, t.EntityID, t.Date) && !t.Adjustment {
				return nil, fail(423, "monthClosed", "The month of these lines was closed since, so the change cannot be undone. Add an adjustment instead.")
			}
		}
		return e.Before, nil
	})
	if err != nil {
		return "", err
	}
	s.undoMu.Lock()
	delete(s.undo, token)
	s.undoMu.Unlock()
	return redo, nil
}

func sameValue(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return store.Version(a) == store.Version(b) && reflect.TypeOf(a) == reflect.TypeOf(b)
}

// ---------- shared lookups ----------

type index struct {
	d        *fin.Dataset
	txn      map[string]int
	entity   map[string]int
	account  map[string]int
	cp       map[string]int
	invoice  map[string]int
	category map[string]int
	chain    map[string]int
	pair     map[string]int
}

func newIndex(d *fin.Dataset) *index {
	return &index{
		d:        d,
		txn:      fin.Index(d.Txns, func(t fin.Txn) string { return t.ID }),
		entity:   fin.Index(d.Entities, func(e fin.Entity) string { return e.ID }),
		account:  fin.Index(d.Accounts, func(a fin.Account) string { return a.ID }),
		cp:       fin.Index(d.Counterparties, func(c fin.Counterparty) string { return c.ID }),
		invoice:  fin.Index(d.Invoices, func(i fin.Invoice) string { return i.ID }),
		category: fin.Index(d.Categories, func(c fin.Category) string { return c.ID }),
		chain:    fin.Index(d.Chains, func(c fin.Chain) string { return c.ID }),
		pair:     fin.Index(d.Pairs, func(p fin.Pair) string { return p.ID }),
	}
}

func (x *index) Txn(id string) (fin.Txn, bool) {
	i, ok := x.txn[id]
	if !ok {
		return fin.Txn{}, false
	}
	return x.d.Txns[i], true
}

func (x *index) Entity(id string) (fin.Entity, bool) {
	i, ok := x.entity[id]
	if !ok {
		return fin.Entity{}, false
	}
	return x.d.Entities[i], true
}

func (x *index) Account(id string) (fin.Account, bool) {
	i, ok := x.account[id]
	if !ok {
		return fin.Account{}, false
	}
	return x.d.Accounts[i], true
}

func (x *index) Counterparty(id string) (fin.Counterparty, bool) {
	i, ok := x.cp[id]
	if !ok {
		return fin.Counterparty{}, false
	}
	return x.d.Counterparties[i], true
}

func (x *index) Invoice(id string) (fin.Invoice, bool) {
	i, ok := x.invoice[id]
	if !ok {
		return fin.Invoice{}, false
	}
	return x.d.Invoices[i], true
}

func (x *index) Chain(id string) (fin.Chain, bool) {
	i, ok := x.chain[id]
	if !ok {
		return fin.Chain{}, false
	}
	return x.d.Chains[i], true
}

func (x *index) Pair(id string) (fin.Pair, bool) {
	i, ok := x.pair[id]
	if !ok {
		return fin.Pair{}, false
	}
	return x.d.Pairs[i], true
}

// locked reports whether a txn's month is closed for the txn's entity.
func locked(d *fin.Dataset, t fin.Txn) bool {
	return fin.LockedFor(d.Closes, t.EntityID, t.Date)
}

func errLocked(t fin.Txn) *Error {
	return fail(423, "monthClosed", "%s of %s is closed. Add an adjustment with a reason instead of changing this line.", fin.Month(t.Date), t.EntityID)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
