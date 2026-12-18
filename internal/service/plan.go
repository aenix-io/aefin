package service

import (
	"context"
	"encoding/csv"
	"fmt"
	"sort"
	"strings"

	"github.com/aenix-io/aefin/internal/store"
	"github.com/aenix-io/aefin/pkg/fin"
)

// ---------- budgets ----------

// Budget answers one budget.
func (s *Service) Budget(v Visitor, id string) (fin.Budget, error) {
	d := s.store.Data()
	for _, b := range d.Budgets {
		if b.ID == id {
			return b, nil
		}
	}
	return fin.Budget{}, notFound("budget", id)
}

// NewBudget creates a budget version, empty or copied from another.
func (s *Service) NewBudget(v Visitor, entity string, year int, name, copyFrom string) (fin.Budget, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Budget{}, "", err
	}
	if year < 2000 || year > 2100 {
		return fin.Budget{}, "", invalid("The year %d is out of range.", year)
	}
	if strings.TrimSpace(name) == "" {
		name = "approved"
	}
	b := fin.Budget{ID: fmt.Sprintf("%s-%d-%s", entity, year, slug(name)), EntityID: entity, Year: year, Name: name}
	token, err := s.commit(v, "create budget "+b.ID, func(d *fin.Dataset) ([]store.Write, error) {
		if _, ok := newIndex(d).Entity(entity); !ok {
			return nil, notFound("entity", entity)
		}
		active := false
		for _, x := range d.Budgets {
			if x.ID == b.ID {
				return nil, fail(409, "exists", "The budget %s %d %q exists.", entity, year, name)
			}
			if x.EntityID == entity && x.Year == year && x.Active {
				active = true
			}
			if x.ID == copyFrom {
				for _, l := range x.Lines {
					l.Month = fmt.Sprintf("%d%s", year, l.Month[4:])
					b.Lines = append(b.Lines, l)
				}
			}
		}
		b.Active = !active
		return []store.Write{{Path: store.BudgetPath(b.ID), Value: b}}, nil
	})
	return b, token, err
}

// PutBudgetLines replaces the lines of a budget (cells sent are set; a
// zero amount removes a cell).
func (s *Service) PutBudgetLines(v Visitor, id, version string, lines []fin.BudgetLine, replace bool) (fin.Budget, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Budget{}, "", err
	}
	var out fin.Budget
	token, err := s.commit(v, "edit budget "+id, func(d *fin.Dataset) ([]store.Write, error) {
		var b *fin.Budget
		for i := range d.Budgets {
			if d.Budgets[i].ID == id {
				c := d.Budgets[i]
				b = &c
			}
		}
		if b == nil {
			return nil, notFound("budget", id)
		}
		if version != "" && version != b.Version {
			return nil, conflict(*b)
		}
		cats := fin.Index(d.Categories, func(c fin.Category) string { return c.ID })
		cells := map[[2]string]fin.Dec{}
		if !replace {
			for _, l := range b.Lines {
				cells[[2]string{l.Category, l.Month}] = l.Amount
			}
		}
		for _, l := range lines {
			if _, ok := cats[l.Category]; !ok {
				return nil, invalid("There is no category %q.", l.Category)
			}
			if len(l.Month) != 7 || l.Month[:4] != fmt.Sprint(b.Year) {
				return nil, invalid("The month %q is not in %d.", l.Month, b.Year)
			}
			cells[[2]string{l.Category, l.Month}] = l.Amount
		}
		b.Lines = nil
		for k, a := range cells {
			if !a.IsZero() {
				b.Lines = append(b.Lines, fin.BudgetLine{Category: k[0], Month: k[1], Amount: a})
			}
		}
		sort.Slice(b.Lines, func(i, j int) bool {
			if b.Lines[i].Category != b.Lines[j].Category {
				return b.Lines[i].Category < b.Lines[j].Category
			}
			return b.Lines[i].Month < b.Lines[j].Month
		})
		b.Version = ""
		out = *b
		return []store.Write{{Path: store.BudgetPath(id), Value: *b}}, nil
	})
	out.Version = store.Version(out)
	return out, token, err
}

// ImportBudgetCSV reads a budget from CSV: either "category,month,amount"
// rows or a category column followed by twelve month columns (Jan..Dec or
// YYYY-MM headers). Categories are matched by id or name; unknown ones are
// reported and skipped. Expenses may be written positive: a category of
// kind expense, cogs or tax gets a negative plan.
func (s *Service) ImportBudgetCSV(v Visitor, id, text string) (fin.Budget, []string, string, error) {
	b, err := s.Budget(v, id)
	if err != nil {
		return fin.Budget{}, nil, "", err
	}
	d := s.store.Data()
	lines, unknown, err := ParseBudgetCSV(text, b.Year, d.Categories)
	if err != nil {
		return fin.Budget{}, nil, "", invalid("%s", err.Error())
	}
	out, token, err := s.PutBudgetLines(v, id, "", lines, true)
	return out, unknown, token, err
}

// ParseBudgetCSV is the parser of ImportBudgetCSV.
func ParseBudgetCSV(text string, year int, cats []fin.Category) ([]fin.BudgetLine, []string, error) {
	delim := ','
	if strings.Count(firstLine(text), ";") > strings.Count(firstLine(text), ",") {
		delim = ';'
	} else if strings.Contains(firstLine(text), "\t") {
		delim = '\t'
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	r.Comma = delim
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("the CSV does not read: %w", err)
	}
	if len(recs) < 2 {
		return nil, nil, fmt.Errorf("the CSV has no rows under its header")
	}
	decimal := '.'
	if delim == ';' {
		decimal = ','
	}
	byName := map[string]fin.Category{}
	for _, c := range cats {
		byName[c.ID] = c
		byName[fin.Fold(c.Name)] = c
	}
	find := func(s string) (fin.Category, bool) {
		if c, ok := byName[strings.TrimSpace(s)]; ok {
			return c, true
		}
		c, ok := byName[fin.Fold(s)]
		return c, ok
	}
	sign := func(c fin.Category, a fin.Dec) fin.Dec {
		k := fin.CategoryKind(cats, c.ID)
		if (k == fin.KindExpense || k == fin.KindCOGS || k == fin.KindTax) && a > 0 {
			return -a
		}
		return a
	}
	head := recs[0]
	var out []fin.BudgetLine
	unknown := map[string]bool{}
	if len(head) == 3 && strings.EqualFold(strings.TrimSpace(head[1]), "month") {
		for _, rec := range recs[1:] {
			if len(rec) < 3 || strings.TrimSpace(rec[0]) == "" {
				continue
			}
			c, ok := find(rec[0])
			if !ok {
				unknown[rec[0]] = true
				continue
			}
			a, err := fin.ParseLocaleDec(rec[2], decimal)
			if err != nil {
				return nil, nil, fmt.Errorf("%q is not an amount", rec[2])
			}
			out = append(out, fin.BudgetLine{Category: c.ID, Month: strings.TrimSpace(rec[1]), Amount: sign(c, a)})
		}
	} else {
		months := make([]string, len(head))
		for i, h := range head[1:] {
			months[i+1] = monthOf(strings.TrimSpace(h), year)
		}
		for _, rec := range recs[1:] {
			if len(rec) == 0 || strings.TrimSpace(rec[0]) == "" {
				continue
			}
			c, ok := find(rec[0])
			if !ok {
				unknown[rec[0]] = true
				continue
			}
			for i := 1; i < len(rec) && i < len(months); i++ {
				if months[i] == "" || strings.TrimSpace(rec[i]) == "" {
					continue
				}
				a, err := fin.ParseLocaleDec(rec[i], decimal)
				if err != nil {
					return nil, nil, fmt.Errorf("%q in %s is not an amount", rec[i], rec[0])
				}
				out = append(out, fin.BudgetLine{Category: c.ID, Month: months[i], Amount: sign(c, a)})
			}
		}
	}
	return out, sortedKeys(unknown), nil
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

var monthNames = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}

func monthOf(h string, year int) string {
	if len(h) == 7 && h[4] == '-' {
		return h
	}
	l := strings.ToLower(h)
	for i, m := range monthNames {
		if strings.HasPrefix(l, m) {
			return fmt.Sprintf("%d-%02d", year, i+1)
		}
	}
	var n int
	if _, err := fmt.Sscanf(h, "%d", &n); err == nil && n >= 1 && n <= 12 {
		return fmt.Sprintf("%d-%02d", year, n)
	}
	return ""
}

// ActivateBudget makes a version the active plan of its entity and year.
func (s *Service) ActivateBudget(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "activate budget "+id, func(d *fin.Dataset) ([]store.Write, error) {
		var target *fin.Budget
		for i := range d.Budgets {
			if d.Budgets[i].ID == id {
				target = &d.Budgets[i]
			}
		}
		if target == nil {
			return nil, notFound("budget", id)
		}
		var ws []store.Write
		for _, b := range d.Budgets {
			if b.EntityID != target.EntityID || b.Year != target.Year {
				continue
			}
			want := b.ID == id
			if b.Active != want {
				b.Active = want
				b.Version = ""
				ws = append(ws, store.Write{Path: store.BudgetPath(b.ID), Value: b})
			}
		}
		return ws, nil
	})
}

// ---------- contracts and recurring items ----------

// Contracts lists contracts.
func (s *Service) Contracts(v Visitor) []fin.Contract { return s.store.Data().Contracts }

// PutContract creates or edits a contract.
func (s *Service) PutContract(v Visitor, c fin.Contract, create bool) (fin.Contract, string, error) {
	if err := v.canEdit(); err != nil {
		return c, "", err
	}
	if create {
		c.ID = NewID("k_")
	}
	if c.Billing == "" {
		c.Billing = "monthly"
	}
	if c.Probability.IsZero() {
		c.Probability = fin.One
	}
	c.Currency = strings.ToUpper(c.Currency)
	if !validDate(c.Start) || c.End != "" && !validDate(c.End) {
		return c, "", invalid("A contract needs a start date and, when it ends, an end date (YYYY-MM-DD).")
	}
	token, err := s.commit(v, "save contract "+c.Name, func(d *fin.Dataset) ([]store.Write, error) {
		if _, ok := newIndex(d).Entity(c.EntityID); !ok {
			return nil, notFound("entity", c.EntityID)
		}
		c.Version = ""
		return []store.Write{{Path: store.ContractPath(c.ID), Value: c}}, nil
	})
	return c, token, err
}

// DeleteContract removes a contract.
func (s *Service) DeleteContract(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove contract", func(*fin.Dataset) ([]store.Write, error) {
		return []store.Write{{Path: store.ContractPath(id)}}, nil
	})
}

// CRMDeal is a won (or likely) deal read from aemarket by the browser.
type CRMDeal struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	CompanyID        string  `json:"company_id"`
	CompanyName      string  `json:"company_name"`
	Value            fin.Dec `json:"value"`
	Currency         string  `json:"currency"`
	WonAt            string  `json:"won_at"`
	ExpectedClose    string  `json:"expected_close"`
	Probability      fin.Dec `json:"probability"`
	RecurringMonthly fin.Dec `json:"recurring_monthly"`
	Entity           string  `json:"entity"`
}

// SyncCRM turns CRM deals into contracts (by deal id) and customers into
// customer dimension values linked to their CRM company.
func (s *Service) SyncCRM(v Visitor, entity string, deals []CRMDeal) (int, int, string, error) {
	if err := v.canEdit(); err != nil {
		return 0, 0, "", err
	}
	created, updated := 0, 0
	token, err := s.commit(v, "sync deals from the CRM", func(d *fin.Dataset) ([]store.Write, error) {
		byDeal := map[string]fin.Contract{}
		for _, c := range d.Contracts {
			if c.CRMDealID != "" {
				byDeal[c.CRMDealID] = c
			}
		}
		var customers *fin.DimKind
		for i := range d.Dims {
			if d.Dims[i].ID == fin.DimCustomer {
				c := d.Dims[i]
				c.Values = append([]fin.DimValue{}, c.Values...)
				customers = &c
			}
		}
		if customers == nil {
			customers = &fin.DimKind{ID: fin.DimCustomer, Name: "Customer"}
		}
		custByCRM := map[string]string{}
		for _, val := range customers.Values {
			if val.CRMCompanyID != "" {
				custByCRM[val.CRMCompanyID] = val.ID
			}
		}
		dimsChanged := false
		var ws []store.Write
		created, updated = 0, 0
		for _, deal := range deals {
			ent := deal.Entity
			if ent == "" {
				ent = entity
			}
			if _, ok := newIndex(d).Entity(ent); !ok {
				return nil, invalid("Pick the entity that bills the CRM deals.")
			}
			cust := custByCRM[deal.CompanyID]
			if cust == "" && deal.CompanyName != "" {
				cust = slug(deal.CompanyName)
				customers.Values = append(customers.Values, fin.DimValue{ID: cust, Name: deal.CompanyName, CRMCompanyID: deal.CompanyID})
				custByCRM[deal.CompanyID] = cust
				dimsChanged = true
			}
			start := firstNonEmpty(deal.WonAt, deal.ExpectedClose)
			if len(start) > 10 {
				start = start[:10]
			}
			if !validDate(start) {
				continue
			}
			c, exists := byDeal[deal.ID]
			if !exists {
				c = fin.Contract{ID: NewID("k_"), CRMDealID: deal.ID, Billing: "monthly", PaymentDays: 14}
			}
			c.EntityID, c.CustomerID, c.Name, c.CRMCompanyID = ent, cust, deal.Title, deal.CompanyID
			c.Currency, c.Start = strings.ToUpper(deal.Currency), start
			c.MonthlyValue = deal.RecurringMonthly
			if c.MonthlyValue.IsZero() {
				c.OneTime = deal.Value
			}
			c.Probability = deal.Probability
			if deal.WonAt != "" || c.Probability.IsZero() {
				c.Probability = fin.One
			}
			c.Version = ""
			ws = append(ws, store.Write{Path: store.ContractPath(c.ID), Value: c})
			if exists {
				updated++
			} else {
				created++
			}
		}
		if dimsChanged {
			ws = append(ws, store.Write{Path: store.DimPath(fin.DimCustomer), Value: *customers})
		}
		return ws, nil
	})
	return created, updated, token, err
}

// Recurring lists recurring items.
func (s *Service) RecurringItems(v Visitor) []fin.Recurring { return s.store.Data().Recurring }

// PutRecurring creates or edits a recurring item.
func (s *Service) PutRecurring(v Visitor, r fin.Recurring, create bool) (fin.Recurring, string, error) {
	if err := v.canEdit(); err != nil {
		return r, "", err
	}
	if create {
		r.ID = NewID("rc_")
	}
	switch r.Every {
	case "week", "month", "quarter", "year":
	case "":
		r.Every = "month"
	default:
		return r, "", invalid("A recurring item repeats every week, month, quarter or year.")
	}
	if !validDate(r.Start) || r.Amount.IsZero() || strings.TrimSpace(r.Name) == "" {
		return r, "", invalid("A recurring item needs a name, a non-zero amount and a start date.")
	}
	r.Currency = strings.ToUpper(r.Currency)
	token, err := s.commit(v, "save recurring item "+r.Name, func(d *fin.Dataset) ([]store.Write, error) {
		if _, ok := newIndex(d).Entity(r.EntityID); !ok {
			return nil, notFound("entity", r.EntityID)
		}
		r.Version = ""
		return []store.Write{{Path: store.RecurringPath(r.ID), Value: r}}, nil
	})
	return r, token, err
}

// DeleteRecurring removes a recurring item.
func (s *Service) DeleteRecurring(v Visitor, id string) (string, error) {
	if err := v.canEdit(); err != nil {
		return "", err
	}
	return s.commit(v, "remove recurring item", func(*fin.Dataset) ([]store.Write, error) {
		return []store.Write{{Path: store.RecurringPath(id)}}, nil
	})
}

// DetectRecurring proposes recurring items from history: a counterparty
// paid in at least three of the last four months with amounts within 15%
// of their median, not yet covered by an item. Nothing is saved.
func (s *Service) DetectRecurring(v Visitor) []fin.Recurring {
	d := s.store.Data()
	today := s.today()
	horizon := addDays(today, -125)
	type key struct{ entity, cp, cat, cur string }
	months := map[key]map[string]fin.Dec{}
	days := map[key][]int{}
	for _, t := range d.Txns {
		if t.Date < horizon || t.Amount >= 0 || t.CounterpartyID == "" || t.PairID != "" || len(t.Splits) == 0 {
			continue
		}
		k := key{t.EntityID, t.CounterpartyID, t.Splits[0].Category, t.Currency}
		if months[k] == nil {
			months[k] = map[string]fin.Dec{}
		}
		months[k][fin.Month(t.Date)] += t.Amount
		var day int
		_, _ = fmt.Sscanf(t.Date[8:], "%d", &day)
		days[k] = append(days[k], day)
	}
	covered := map[string]bool{}
	for _, r := range d.Recurring {
		covered[r.EntityID+"|"+r.Name] = true
	}
	x := newIndex(&d)
	var out []fin.Recurring
	for k, ms := range months {
		if len(ms) < 3 {
			continue
		}
		var amts []fin.Dec
		for _, a := range ms {
			amts = append(amts, a)
		}
		sort.Slice(amts, func(i, j int) bool { return amts[i] < amts[j] })
		med := amts[len(amts)/2]
		ok := true
		for _, a := range amts {
			if (a - med).Abs() > med.Abs().MulRat(15, 100) {
				ok = false
			}
		}
		cp, _ := x.Counterparty(k.cp)
		if !ok || covered[k.entity+"|"+cp.Name] {
			continue
		}
		ds := days[k]
		sort.Ints(ds)
		out = append(out, fin.Recurring{EntityID: k.entity, Name: cp.Name, Category: k.cat, Amount: med, Currency: k.cur, Every: "month", Day: ds[len(ds)/2], Start: fin.Month(today) + "-01"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Amount < out[j].Amount })
	return out
}

// ---------- month close ----------

// CloseMonth is a month's close status.
type CloseMonth struct {
	Entity string          `json:"entity"`
	Month  string          `json:"month"`
	Closed bool            `json:"closed"`
	Status fin.CloseStatus `json:"status"`
}

// Closes lists every month of history for an entity (or all) with its
// status.
func (s *Service) Closes(v Visitor, entity string) []CloseMonth {
	d := s.store.Data()
	today := s.today()
	var out []CloseMonth
	for _, e := range d.Entities {
		if entity != "" && e.ID != entity || e.Archived {
			continue
		}
		start := firstNonEmpty(e.HistoryFrom, d.Settings.HistoryFrom)
		for m := start; m <= fin.Month(today); m = nextMonth(m) {
			out = append(out, CloseMonth{Entity: e.ID, Month: m, Closed: fin.IsClosed(d.Closes, e.ID, m), Status: fin.CloseCheck(e, m, &d, nil)})
		}
	}
	return out
}

func nextMonth(m string) string {
	var y, mo int
	_, _ = fmt.Sscanf(m, "%d-%d", &y, &mo)
	mo++
	if mo > 12 {
		y, mo = y+1, 1
	}
	return fmt.Sprintf("%04d-%02d", y, mo)
}

// CloseStatus answers one month.
func (s *Service) CloseStatus(v Visitor, entity, month string, balances map[string]fin.Dec) (fin.CloseStatus, error) {
	d := s.store.Data()
	e, ok := newIndex(&d).Entity(entity)
	if !ok {
		return fin.CloseStatus{}, notFound("entity", entity)
	}
	return fin.CloseCheck(e, month, &d, balances), nil
}

// Close closes a month when it is ready. Owner only, never over MCP.
func (s *Service) Close(v Visitor, entity, month string, balances map[string]fin.Dec) (fin.Close, string, error) {
	if err := v.ownerOnly(); err != nil {
		return fin.Close{}, "", err
	}
	var out fin.Close
	token, err := s.commit(v, "close "+month+" of "+entity, func(d *fin.Dataset) ([]store.Write, error) {
		e, ok := newIndex(d).Entity(entity)
		if !ok {
			return nil, notFound("entity", entity)
		}
		if fin.IsClosed(d.Closes, entity, month) {
			return nil, fail(409, "closed", "%s is already closed.", month)
		}
		st := fin.CloseCheck(e, month, d, balances)
		if !st.Ready {
			er := fail(409, "notReady", "%s of %s cannot be closed yet: %s", month, e.Name, closeBlockers(st))
			er.Extra = map[string]any{"status": st}
			return nil, er
		}
		c := fin.Close{EntityID: entity, Month: month, By: v.Login, At: s.stamp(), Balances: st.Balances}
		for _, old := range d.Closes {
			if old.EntityID == entity && old.Month == month {
				c.Reopened = old.Reopened
			}
		}
		out = c
		return []store.Write{{Path: store.ClosePath(entity, month), Value: c}}, nil
	})
	return out, token, err
}

func closeBlockers(st fin.CloseStatus) string {
	var parts []string
	for _, p := range st.Problems {
		if p.Blocking {
			parts = append(parts, p.Detail)
		}
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, "; ") + "."
}

// Reopen reopens a closed month with a reason. Owner only.
func (s *Service) Reopen(v Visitor, entity, month, reason string) (fin.Close, string, error) {
	if err := v.ownerOnly(); err != nil {
		return fin.Close{}, "", err
	}
	if strings.TrimSpace(reason) == "" {
		return fin.Close{}, "", invalid("Say why the month is reopened.")
	}
	var out fin.Close
	token, err := s.commit(v, "reopen "+month+" of "+entity, func(d *fin.Dataset) ([]store.Write, error) {
		for _, c := range d.Closes {
			if c.EntityID == entity && c.Month == month && !c.Open {
				// a later closed month must be reopened first
				for _, later := range d.Closes {
					if later.EntityID == entity && later.Month > month && !later.Open {
						return nil, invalid("%s is closed too. Reopen the later months first.", later.Month)
					}
				}
				c.Open = true
				c.Reopened = append(append([]fin.Reopen{}, c.Reopened...), fin.Reopen{By: v.Login, At: s.stamp(), Reason: strings.TrimSpace(reason)})
				out = c
				return []store.Write{{Path: store.ClosePath(entity, month), Value: c}}, nil
			}
		}
		return nil, invalid("%s of %s is not closed.", month, entity)
	})
	return out, token, err
}

// ---------- rates ----------

// Rates lists rates.
func (s *Service) RatesList(v Visitor, base, quote, from, to string) []fin.Rate {
	d := s.store.Data()
	out := []fin.Rate{}
	for _, r := range d.Rates {
		if base != "" && r.Base != base || quote != "" && r.Quote != quote || from != "" && r.Date < from || to != "" && r.Date > to {
			continue
		}
		out = append(out, r)
	}
	if len(out) > 5000 {
		out = out[len(out)-5000:]
	}
	return out
}

// AddRate stores a manual rate and converts again the unconfirmed or open
// lines of that day that use the pair.
func (s *Service) AddRate(v Visitor, r fin.Rate) (fin.Rate, int, string, error) {
	if err := v.canEdit(); err != nil {
		return r, 0, "", err
	}
	r.Base, r.Quote = strings.ToUpper(r.Base), strings.ToUpper(r.Quote)
	if r.Source == "" {
		r.Source = fin.RateManual
	}
	if !validDate(r.Date) || r.Rate <= 0 || !currencyRe.MatchString(r.Base) || !currencyRe.MatchString(r.Quote) {
		return r, 0, "", invalid("A rate needs a date, two currencies and a positive value.")
	}
	n := 0
	token, err := s.commit(v, "add a rate "+r.Base+"/"+r.Quote+" "+r.Date, func(d *fin.Dataset) ([]store.Write, error) {
		month := fin.Month(r.Date)
		var list []fin.Rate
		for _, x := range d.Rates {
			if x.Source == r.Source && fin.Month(x.Date) == month && !(x.Date == r.Date && x.Base == r.Base && x.Quote == r.Quote) {
				list = append(list, x)
			}
		}
		list = append(list, r)
		sort.Slice(list, func(i, j int) bool {
			return list[i].Date+list[i].Base+list[i].Quote < list[j].Date+list[j].Base+list[j].Quote
		})
		ws := []store.Write{{Path: store.RatesPath(r.Source, month), Value: list}}
		rates := append(append([]fin.Rate{}, d.Rates...), r)
		book := fin.NewRateBook(rates)
		x := newIndex(d)
		n = 0
		for _, t := range d.Txns {
			if t.Date != r.Date || locked(d, t) || t.Currency != r.Base && t.Currency != r.Quote {
				continue
			}
			ent, _ := x.Entity(t.EntityID)
			c := t
			if err := fin.Convert(&c, ent, book, 0); err != nil {
				continue
			}
			if c.EntityAmount != t.EntityAmount || c.USDAmount != t.USDAmount {
				ws = append(ws, store.Write{Path: store.TxnPath(c), Value: c})
				n++
			}
		}
		return ws, nil
	})
	return r, n, token, err
}

// ---------- crypto ----------

// Lots lists lots of a wallet (or all).
func (s *Service) LotsList(v Visitor, account string) []fin.Lot {
	d := s.store.Data()
	out := []fin.Lot{}
	for _, l := range d.Lots {
		if account == "" || l.AccountID == account {
			out = append(out, l)
		}
	}
	return out
}

// Valuations lists remeasurements.
func (s *Service) ValuationsList(v Visitor, account string) []fin.Valuation {
	d := s.store.Data()
	out := []fin.Valuation{}
	for _, x := range d.Valuations {
		if account == "" || x.AccountID == account {
			out = append(out, x)
		}
	}
	return out
}

// Remeasure records a period-end fair value of a holdings wallet's token.
func (s *Service) Remeasure(v Visitor, account, token, date string, price fin.Dec, source string) (fin.Valuation, string, error) {
	if err := v.canEdit(); err != nil {
		return fin.Valuation{}, "", err
	}
	if !validDate(date) || price <= 0 {
		return fin.Valuation{}, "", invalid("A valuation needs a period-end date and a positive price in USD.")
	}
	var out fin.Valuation
	tok, err := s.commit(v, "remeasure "+token+" at "+date, func(d *fin.Dataset) ([]store.Write, error) {
		acc, ok := newIndex(d).Account(account)
		if !ok {
			return nil, notFound("account", account)
		}
		if acc.Kind != fin.AccountWallet || !acc.Holdings {
			return nil, invalid("Only a wallet that holds crypto on the balance sheet is remeasured.")
		}
		if token == "" {
			token = acc.Currency
		}
		val := fin.Remeasure(d.Lots, account, token, date, price, d.Valuations)
		val.ID, val.PriceSource, val.By, val.At = NewID("vl_"), firstNonEmpty(source, "manual"), v.Login, s.stamp()
		out = val
		return []store.Write{{Path: store.ValuationPath(val.ID), Value: val}}, nil
	})
	return out, tok, err
}

// lotWrites applies a confirmed wallet line to the lots of a holdings
// wallet: an inflow opens a lot, an outflow disposes first in, first out.
func lotWrites(d *fin.Dataset, t fin.Txn) ([]store.Write, error) {
	acc, ok := newIndex(d).Account(t.AccountID)
	if !ok || acc.Kind != fin.AccountWallet || !acc.Holdings || t.Amount.IsZero() {
		return nil, nil
	}
	for _, l := range d.Lots {
		if l.SourceTxn == t.ID {
			return nil, nil
		}
		for _, x := range l.Disposals {
			if x.TxnID == t.ID {
				return nil, nil
			}
		}
	}
	price := t.USDAmount.Abs().Div(t.Amount.Abs())
	var mine []fin.Lot
	for _, l := range d.Lots {
		if l.AccountID == acc.ID {
			mine = append(mine, l)
		}
	}
	after, err := fin.ApplyLots(mine, t, price)
	if err != nil {
		return nil, invalid("%s", err.Error())
	}
	before := map[string]string{}
	for _, l := range mine {
		before[l.ID] = store.Version(l)
	}
	var ws []store.Write
	for _, l := range after {
		if l.ID == "" {
			l.ID = NewID("lot_")
		}
		if before[l.ID] != store.Version(l) {
			ws = append(ws, store.Write{Path: store.LotPath(l.ID), Value: l})
		}
	}
	return ws, nil
}

// mergeLots puts the written lots into a copy of the list.
func mergeLots(lots []fin.Lot, ws []store.Write) []fin.Lot {
	out := append([]fin.Lot{}, lots...)
	for _, w := range ws {
		l, ok := w.Value.(fin.Lot)
		if !ok {
			continue
		}
		found := false
		for i := range out {
			if out[i].ID == l.ID {
				out[i], found = l, true
			}
		}
		if !found {
			out = append(out, l)
		}
	}
	return out
}

var _ = context.Background
