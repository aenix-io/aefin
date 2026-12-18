package service

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func parseDate(s string) (time.Time, error) { return time.Parse("2006-01-02", s) }

func nowDate() string { return time.Now().UTC().Format("2006-01-02") }

func slug(s string) string {
	f := fin.Fold(s)
	var b strings.Builder
	dash := false
	for _, r := range f {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	return out
}

// ---------- entities and accounts ----------

var currencyRe = regexp.MustCompile(`^[A-Z0-9]{2,10}$`)

func validEntity(e fin.Entity) error {
	switch {
	case !slugRe.MatchString(e.ID):
		return invalid("The entity id %q must be lower-case letters, digits and dashes.", e.ID)
	case strings.TrimSpace(e.Name) == "":
		return invalid("The entity needs a name.")
	case !currencyRe.MatchString(e.Currency):
		return invalid("The entity's currency %q is not a currency code.", e.Currency)
	}
	switch e.Kind {
	case fin.EntityCorporation, fin.EntitySRO, fin.EntitySoleProprietor, fin.EntityOther:
	default:
		return invalid("The entity kind %q is not one of corporation, sro, sole_proprietor, other.", e.Kind)
	}
	switch e.RateSource {
	case fin.RateCNB, fin.RateECB, fin.RateBank:
	default:
		return invalid("The rate source %q is not one of cnb, ecb, bank.", e.RateSource)
	}
	if e.HistoryFrom != "" && len(e.HistoryFrom) != 7 {
		return invalid("The history start %q is not a month (YYYY-MM).", e.HistoryFrom)
	}
	return nil
}

// PutEntity creates or replaces an entity (admins).
func (s *Service) PutEntity(v Visitor, e fin.Entity, create bool) (fin.Entity, string, error) {
	if err := v.canAdmin(); err != nil {
		return e, "", err
	}
	if create && e.ID == "" {
		e.ID = slug(e.Name)
	}
	e.Currency = strings.ToUpper(e.Currency)
	if e.RateSource == "" {
		e.RateSource = fin.RateECB
		if e.Currency == "CZK" && e.Kind == fin.EntitySRO {
			e.RateSource = fin.RateCNB
		}
	}
	if err := validEntity(e); err != nil {
		return e, "", err
	}
	token, err := s.commit(v, "save entity "+e.ID, func(d *fin.Dataset) ([]store.Write, error) {
		_, exists := newIndex(d).Entity(e.ID)
		if create && exists {
			return nil, fail(409, "exists", "An entity with the id %q exists.", e.ID)
		}
		if !create && !exists {
			return nil, notFound("entity", e.ID)
		}
		if e.HistoryFrom == "" {
			e.HistoryFrom = d.Settings.HistoryFrom
		}
		ws := []store.Write{{Path: store.EntityPath(e.ID), Value: e}}
		if create && e.Chart != "" && len(d.Categories) > 0 {
			m := fin.DefaultAccountMap(e, d.Categories)
			ws = append(ws, store.Write{Path: store.MapPath(e.ID), Value: m})
		}
		return ws, nil
	})
	return e, token, err
}

// PutAccount creates or replaces an account (admins).
func (s *Service) PutAccount(v Visitor, a fin.Account, create bool) (fin.Account, string, error) {
	if err := v.canAdmin(); err != nil {
		return a, "", err
	}
	if create && a.ID == "" {
		a.ID = slug(a.EntityID + "-" + a.Name)
	}
	a.Currency = strings.ToUpper(a.Currency)
	a.IBAN = strings.ToUpper(strings.ReplaceAll(a.IBAN, " ", ""))
	switch {
	case !slugRe.MatchString(a.ID):
		return a, "", invalid("The account id %q must be lower-case letters, digits and dashes.", a.ID)
	case strings.TrimSpace(a.Name) == "":
		return a, "", invalid("The account needs a name.")
	case !currencyRe.MatchString(a.Currency):
		return a, "", invalid("The account's currency %q is not a currency code or token.", a.Currency)
	}
	switch a.Kind {
	case fin.AccountBank, fin.AccountCard, fin.AccountProcessor, fin.AccountWallet, fin.AccountCash:
	default:
		return a, "", invalid("The account kind %q is not one of bank, card, processor, wallet, cash.", a.Kind)
	}
	if a.Kind != fin.AccountWallet {
		a.Network, a.Address, a.Holdings = "", "", false
	}
	token, err := s.commit(v, "save account "+a.ID, func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		if _, ok := x.Entity(a.EntityID); !ok {
			return nil, notFound("entity", a.EntityID)
		}
		old, exists := x.Account(a.ID)
		if create && exists {
			return nil, fail(409, "exists", "An account with the id %q exists.", a.ID)
		}
		if !create && !exists {
			return nil, notFound("account", a.ID)
		}
		if exists && (old.Currency != a.Currency || old.EntityID != a.EntityID) {
			for _, t := range d.Txns {
				if t.AccountID == a.ID {
					return nil, invalid("The account has lines, so its entity and currency stay as they are.")
				}
			}
		}
		return []store.Write{{Path: store.AccountPath(a.ID), Value: a}}, nil
	})
	return a, token, err
}

// ---------- categories and dimensions ----------

// PutCategories replaces the category tree. A category in use cannot be
// removed (archive it); parents must exist and form no cycle.
func (s *Service) PutCategories(v Visitor, cats []fin.Category) ([]fin.Category, string, error) {
	if err := v.canEdit(); err != nil {
		return nil, "", err
	}
	ids := map[string]bool{}
	for i, c := range cats {
		if c.ID == "" {
			c.ID = slug(c.Name)
			cats[i].ID = c.ID
		}
		if !slugRe.MatchString(c.ID) || strings.TrimSpace(c.Name) == "" {
			return nil, "", invalid("Each category needs a name and an id of lower-case letters, digits and dashes (%q).", c.ID)
		}
		if ids[c.ID] {
			return nil, "", invalid("Two categories have the id %q.", c.ID)
		}
		ids[c.ID] = true
	}
	for _, c := range cats {
		if c.Parent != "" && !ids[c.Parent] {
			return nil, "", invalid("The parent %q of %q does not exist.", c.Parent, c.Name)
		}
		seen := map[string]bool{c.ID: true}
		for p := c.Parent; p != ""; {
			if seen[p] {
				return nil, "", invalid("The categories form a loop at %q.", c.Name)
			}
			seen[p] = true
			for _, q := range cats {
				if q.ID == p {
					p = q.Parent
					break
				}
			}
		}
	}
	token, err := s.commit(v, "save the category tree", func(d *fin.Dataset) ([]store.Write, error) {
		used := usedCategories(d)
		for _, c := range d.Categories {
			if !ids[c.ID] && used[c.ID] {
				return nil, invalid("The category %q is in use; archive it instead of removing it.", c.Name)
			}
		}
		return []store.Write{{Path: store.CategoriesPath, Value: cats}}, nil
	})
	return cats, token, err
}

func usedCategories(d *fin.Dataset) map[string]bool {
	used := map[string]bool{}
	for _, t := range d.Txns {
		for _, sp := range t.Splits {
			used[sp.Category] = true
		}
	}
	for _, b := range d.Budgets {
		for _, l := range b.Lines {
			used[l.Category] = true
		}
	}
	for _, r := range d.Rules {
		used[r.Then.Category] = true
	}
	return used
}

// PutDim replaces a dimension and its values.
func (s *Service) PutDim(v Visitor, k fin.DimKind) (fin.DimKind, string, error) {
	if err := v.canEdit(); err != nil {
		return k, "", err
	}
	if !slugRe.MatchString(k.ID) || strings.TrimSpace(k.Name) == "" {
		return k, "", invalid("A dimension needs a name and an id of lower-case letters, digits and dashes.")
	}
	seen := map[string]bool{}
	for i, val := range k.Values {
		if val.ID == "" {
			k.Values[i].ID = slug(val.Name)
		}
		if strings.TrimSpace(val.Name) == "" || seen[k.Values[i].ID] {
			return k, "", invalid("Each value of %s needs a name, and ids must differ (%q).", k.Name, k.Values[i].ID)
		}
		seen[k.Values[i].ID] = true
	}
	token, err := s.commit(v, "save dimension "+k.ID, func(*fin.Dataset) ([]store.Write, error) {
		return []store.Write{{Path: store.DimPath(k.ID), Value: k}}, nil
	})
	return k, token, err
}

// AddDimValue adds a value to a dimension on the fly (from a picker).
func (s *Service) AddDimValue(v Visitor, kind string, val fin.DimValue) (fin.DimValue, string, error) {
	if err := v.canEdit(); err != nil {
		return val, "", err
	}
	if strings.TrimSpace(val.Name) == "" {
		return val, "", invalid("The value needs a name.")
	}
	if val.ID == "" {
		val.ID = slug(val.Name)
	}
	token, err := s.commit(v, "add "+kind+" "+val.Name, func(d *fin.Dataset) ([]store.Write, error) {
		var k *fin.DimKind
		for i := range d.Dims {
			if d.Dims[i].ID == kind {
				c := d.Dims[i]
				c.Values = append([]fin.DimValue{}, c.Values...)
				k = &c
			}
		}
		if k == nil {
			return nil, notFound("dimension", kind)
		}
		for _, x := range k.Values {
			if x.ID == val.ID {
				return nil, fail(409, "exists", "%s already has %q.", k.Name, x.Name)
			}
		}
		k.Values = append(k.Values, val)
		return []store.Write{{Path: store.DimPath(kind), Value: *k}}, nil
	})
	return val, token, err
}

// ---------- counterparties ----------

// CounterpartyStats is how much a counterparty moved.
type CounterpartyStats struct {
	Count    int     `json:"count"`
	TotalUSD fin.Dec `json:"total_usd"`
	Last     string  `json:"last"`
}

// CounterpartyRow is a counterparty with its stats.
type CounterpartyRow struct {
	fin.Counterparty
	Stats CounterpartyStats `json:"stats"`
}

// Counterparties lists counterparties, optionally matching q.
func (s *Service) Counterparties(v Visitor, q string) []CounterpartyRow {
	d := s.store.Data()
	stats := map[string]*CounterpartyStats{}
	for _, t := range d.Txns {
		if t.CounterpartyID == "" {
			continue
		}
		st := stats[t.CounterpartyID]
		if st == nil {
			st = &CounterpartyStats{}
			stats[t.CounterpartyID] = st
		}
		st.Count++
		st.TotalUSD += t.USDAmount
		if t.Date > st.Last {
			st.Last = t.Date
		}
	}
	q = fin.Fold(q)
	out := []CounterpartyRow{}
	for _, c := range d.Counterparties {
		if q != "" && !strings.Contains(fin.Fold(c.Name+" "+strings.Join(c.Aliases, " ")+" "+c.RegID+" "+strings.Join(c.Accounts, " ")), q) {
			continue
		}
		row := CounterpartyRow{Counterparty: c}
		if st := stats[c.ID]; st != nil {
			row.Stats = *st
		}
		out = append(out, row)
	}
	return out
}

// PutCounterparty creates or edits a counterparty.
func (s *Service) PutCounterparty(v Visitor, c fin.Counterparty, create bool) (fin.Counterparty, string, error) {
	if err := v.canEdit(); err != nil {
		return c, "", err
	}
	if strings.TrimSpace(c.Name) == "" {
		return c, "", invalid("The counterparty needs a name.")
	}
	if create {
		c.ID = NewID("c_")
	}
	token, err := s.commit(v, "save counterparty "+c.Name, func(d *fin.Dataset) ([]store.Write, error) {
		old, ok := newIndex(d).Counterparty(c.ID)
		if !create {
			if !ok {
				return nil, notFound("counterparty", c.ID)
			}
			if c.Version != "" && c.Version != old.Version {
				return nil, conflict(old)
			}
		}
		c.Version = ""
		return []store.Write{{Path: store.CounterpartyPath(c.ID), Value: c}}, nil
	})
	c.Version = store.Version(c)
	return c, token, err
}

// MergeCounterparty moves every line, invoice and rule of one counterparty
// to another and keeps the names and accounts as aliases.
func (s *Service) MergeCounterparty(v Visitor, id, into string) (fin.Counterparty, int, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Counterparty{}, 0, "", err
	}
	if id == into {
		return fin.Counterparty{}, 0, "", invalid("A counterparty cannot be merged into itself.")
	}
	var out fin.Counterparty
	moved := 0
	token, err := s.commit(v, "merge counterparties", func(d *fin.Dataset) ([]store.Write, error) {
		x := newIndex(d)
		from, ok := x.Counterparty(id)
		if !ok {
			return nil, notFound("counterparty", id)
		}
		dst, ok := x.Counterparty(into)
		if !ok {
			return nil, notFound("counterparty", into)
		}
		dst.Aliases = uniq(append(append(dst.Aliases, from.Aliases...), from.Name))
		dst.Accounts = uniq(append(dst.Accounts, from.Accounts...))
		if dst.RegID == "" {
			dst.RegID = from.RegID
		}
		if dst.VATID == "" {
			dst.VATID = from.VATID
		}
		ws := []store.Write{{Path: store.CounterpartyPath(id)}, {Path: store.CounterpartyPath(into), Value: dst}}
		moved = 0
		for _, t := range d.Txns {
			if t.CounterpartyID == id {
				if locked(d, t) {
					// a closed month keeps its lines; the link is fixed on read
					continue
				}
				t.CounterpartyID = into
				ws = append(ws, store.Write{Path: store.TxnPath(t), Value: t})
				moved++
			}
		}
		for _, inv := range d.Invoices {
			if inv.CounterpartyID == id {
				inv.CounterpartyID = into
				ws = append(ws, store.Write{Path: store.InvoicePath(inv), Value: inv})
			}
		}
		for _, r := range d.Rules {
			if r.When.CounterpartyID == id || r.Then.CounterpartyID == id {
				if r.When.CounterpartyID == id {
					r.When.CounterpartyID = into
				}
				if r.Then.CounterpartyID == id {
					r.Then.CounterpartyID = into
				}
				ws = append(ws, store.Write{Path: store.RulePath(r.ID), Value: r})
			}
		}
		out = dst
		return ws, nil
	})
	return out, moved, token, err
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// ---------- account maps, templates, rules ----------

// PutAccountMap saves an entity's category → account mapping.
func (s *Service) PutAccountMap(v Visitor, m fin.AccountMap) (fin.AccountMap, string, error) {
	if err := v.canEdit(); err != nil {
		return m, "", err
	}
	token, err := s.commit(v, "save the account map of "+m.EntityID, func(d *fin.Dataset) ([]store.Write, error) {
		if _, ok := newIndex(d).Entity(m.EntityID); !ok {
			return nil, notFound("entity", m.EntityID)
		}
		codes := map[string]bool{}
		for _, a := range m.Accounts {
			codes[a.Code] = true
		}
		for cat, code := range m.Map {
			if !codes[code] {
				return nil, invalid("The category %q maps to %q, which is not in the chart.", cat, code)
			}
		}
		m.Version = ""
		return []store.Write{{Path: store.MapPath(m.EntityID), Value: m}}, nil
	})
	return m, token, err
}

// PutTemplate creates or replaces a split template.
func (s *Service) PutTemplate(v Visitor, t fin.Template, create bool) (fin.Template, string, error) {
	if err := v.canEdit(); err != nil {
		return t, "", err
	}
	if create {
		t.ID = NewID("tp_")
	}
	if strings.TrimSpace(t.Name) == "" || len(t.Parts) == 0 {
		return t, "", invalid("A template needs a name and at least one part.")
	}
	var shares fin.Dec
	hasShare := false
	for _, p := range t.Parts {
		if p.Category == "" {
			return t, "", invalid("Each part of a template needs a category.")
		}
		if p.Amount == nil {
			shares += p.Share
			hasShare = true
		}
	}
	if hasShare && shares != fin.One {
		return t, "", invalid("The shares of the template add up to %s%%, not 100%%.", shares.Mul(fin.D(100)).Fixed(2))
	}
	token, err := s.commit(v, "save template "+t.Name, func(d *fin.Dataset) ([]store.Write, error) {
		if !create {
			if _, ok := findTemplate(d, t.ID); !ok {
				return nil, notFound("template", t.ID)
			}
		}
		t.Version = ""
		return []store.Write{{Path: store.TemplatePath(t.ID), Value: t}}, nil
	})
	return t, token, err
}

// DeleteTemplate removes a template no rule uses.
func (s *Service) DeleteTemplate(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove template", func(d *fin.Dataset) ([]store.Write, error) {
		for _, r := range d.Rules {
			if r.Then.TemplateID == id {
				return nil, invalid("The rule %q uses this template.", r.Name)
			}
		}
		return []store.Write{{Path: store.TemplatePath(id)}}, nil
	})
}

// PutRule creates or replaces a rule; a new rule without a priority goes
// last.
func (s *Service) PutRule(v Visitor, r fin.Rule, tpl *fin.Template, create bool) (fin.Rule, string, error) {
	if err := v.canEdit(); err != nil {
		return r, "", err
	}
	if create {
		r.ID = NewID("r_")
		r.By, r.At = v.Login, s.stamp()
	}
	if tpl != nil {
		if tpl.ID == "" {
			tpl.ID = NewID("tp_")
		}
		r.Then.TemplateID = tpl.ID
	}
	if err := fin.ValidateRule(r); err != nil {
		return r, "", invalid("%s", err.Error())
	}
	token, err := s.commit(v, "save rule "+r.Name, func(d *fin.Dataset) ([]store.Write, error) {
		var ws []store.Write
		if tpl != nil {
			ws = append(ws, store.Write{Path: store.TemplatePath(tpl.ID), Value: *tpl})
		}
		rules := append([]fin.Rule{}, d.Rules...)
		found := false
		for i := range rules {
			if rules[i].ID == r.ID {
				if !create && r.Version != "" && r.Version != rules[i].Version {
					return nil, conflict(rules[i])
				}
				rules[i] = r
				found = true
			}
		}
		if !create && !found {
			return nil, notFound("rule", r.ID)
		}
		if create {
			if r.Priority <= 0 {
				r.Priority = len(rules) + 1
			}
			rules = append(rules, r)
		}
		// keep priorities 1..n with r at its place
		rules = fin.ReorderRules(rules, r.ID, r.Priority)
		for _, x := range rules {
			x.Version = ""
			ws = append(ws, store.Write{Path: store.RulePath(x.ID), Value: x})
			if x.ID == r.ID {
				r = x
			}
		}
		return changedRules(d.Rules, ws), nil
	})
	return r, token, err
}

// changedRules drops the rule writes that do not change a rule.
func changedRules(old []fin.Rule, ws []store.Write) []store.Write {
	prev := map[string]string{}
	for _, r := range old {
		r.Version = ""
		prev[store.RulePath(r.ID)] = store.Version(r)
	}
	var out []store.Write
	for _, w := range ws {
		if p, ok := prev[w.Path]; ok && p == store.Version(w.Value) {
			continue
		}
		out = append(out, w)
	}
	return out
}

// ReorderRule moves a rule to a priority.
func (s *Service) ReorderRule(v Visitor, id string, priority int) ([]fin.Rule, string, error) {
	if err := v.canEdit(); err != nil {
		return nil, "", err
	}
	var out []fin.Rule
	token, err := s.commit(v, "reorder rules", func(d *fin.Dataset) ([]store.Write, error) {
		rules := fin.ReorderRules(append([]fin.Rule{}, d.Rules...), id, priority)
		var ws []store.Write
		for _, x := range rules {
			x.Version = ""
			ws = append(ws, store.Write{Path: store.RulePath(x.ID), Value: x})
		}
		out = rules
		return changedRules(d.Rules, ws), nil
	})
	return out, token, err
}

// DeleteRule removes a rule.
func (s *Service) DeleteRule(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove rule", func(d *fin.Dataset) ([]store.Write, error) {
		for _, r := range d.Rules {
			if r.ID == id {
				return []store.Write{{Path: store.RulePath(id)}}, nil
			}
		}
		return nil, notFound("rule", id)
	})
}

// RuleDraft is a rule proposed from a line, not saved.
type RuleDraft struct {
	Rule       fin.Rule      `json:"rule"`
	Template   *fin.Template `json:"template"`
	WouldApply int           `json:"would_apply"`
}

// RuleFromTxn drafts a rule from a line's current splits.
func (s *Service) RuleFromTxn(v Visitor, id, name string) (RuleDraft, error) {
	d := s.store.Data()
	t, ok := newIndex(&d).Txn(id)
	if !ok {
		return RuleDraft{}, notFound("transaction", id)
	}
	if name == "" {
		name = ruleName(t)
	}
	r, tpl := fin.RuleFromCorrection(t, t.Splits, name)
	return RuleDraft{Rule: r, Template: tpl, WouldApply: wouldApply(&d, r, id)}, nil
}

// TestRule lists the lines a rule matches.
func (s *Service) TestRule(v Visitor, r fin.Rule) ([]fin.Txn, int, error) {
	if err := fin.ValidateRule(r); err != nil {
		return nil, 0, invalid("%s", err.Error())
	}
	d := s.store.Data()
	var out []fin.Txn
	n := 0
	for _, t := range d.Txns {
		if r.Matches(t) {
			n++
			if len(out) < 50 {
				out = append(out, t)
			}
		}
	}
	return s.maskTxns(v, &d, out), n, nil
}

// PutSettings saves the group settings (admins).
func (s *Service) PutSettings(v Visitor, st fin.Settings) (fin.Settings, string, error) {
	if err := v.canAdmin(); err != nil {
		return st, "", err
	}
	if st.ReportingCurrency == "" {
		st.ReportingCurrency = "USD"
	}
	if len(st.HistoryFrom) != 7 {
		return st, "", invalid("The history start must be a month (YYYY-MM).")
	}
	if st.RunwayMonths <= 0 {
		st.RunwayMonths = 3
	}
	token, err := s.commit(v, "save settings", func(*fin.Dataset) ([]store.Write, error) {
		return []store.Write{{Path: store.SettingsPath, Value: st}}, nil
	})
	return st, token, err
}

// Initial is the content of a new finance repository.
func Initial() []store.Write {
	ws := []store.Write{
		{Path: store.SettingsPath, Value: fin.Settings{ReportingCurrency: "USD", HistoryFrom: "2026-01", RunwayMonths: 3, Large: fin.D(5000)}},
		{Path: store.CategoriesPath, Value: fin.DefaultCategories()},
	}
	dims := fin.DefaultDims()
	sort.Slice(dims, func(i, j int) bool { return dims[i].ID < dims[j].ID })
	for _, k := range dims {
		ws = append(ws, store.Write{Path: store.DimPath(k.ID), Value: k})
	}
	return ws
}
