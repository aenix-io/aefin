// Package report builds aefin's reports from the dataset: pure functions
// from fin.Dataset and options to Report values that the API serves as
// JSON and the UI renders; every table exports to CSV.
package report

import "github.com/aenix-io/aefin/pkg/fin"

// Report is one computed report.
type Report struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Params   map[string]string `json:"params"`
	Currency string            `json:"currency"`
	KPIs     []KPI             `json:"kpis"`
	Tables   []Table           `json:"tables"`
	Series   []Series          `json:"series"`
	Notes    []string          `json:"notes"`
}

// KPI units.
const (
	UnitMoney  = "money" // in the report's Currency
	UnitMonths = "months"
	UnitPct    = "pct" // 0.25 = 25%
	UnitCount  = "count"
	UnitDays   = "days"
	UnitRatio  = "ratio"
)

// KPI is a headline number. Tone colours it: good, bad, warn or "".
type KPI struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Value fin.Dec `json:"value"`
	Unit  string  `json:"unit"`
	// Currency overrides the report's currency for a money KPI (the USD
	// figure next to an entity's own).
	Currency string   `json:"currency,omitempty"`
	Hint     string   `json:"hint"`
	Tone     string   `json:"tone"`
	Delta    *fin.Dec `json:"delta,omitempty"` // change from the previous period, same unit
	// Drill is the transactions query behind the number, if any.
	Drill string `json:"drill,omitempty"`
	// Missing says the value could not be computed and why.
	Missing string `json:"missing,omitempty"`
}

// Column kinds.
const (
	ColText   = "text"
	ColMoney  = "money"
	ColPct    = "pct"
	ColInt    = "int"
	ColDate   = "date"
	ColMonths = "months"
)

// Table is a table of a report.
type Table struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Columns []Column `json:"columns"`
	Rows    []Row    `json:"rows"`
}

// Column is a column of a table; Currency overrides the report's for money.
type Column struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Currency string `json:"currency,omitempty"`
}

// Row kinds.
const (
	RowSubtotal = "subtotal"
	RowTotal    = "total"
)

// Row is a row of a table. Level indents it (a category tree); Drill is
// the query string of /api/txns behind it ("entity=sro&month=2026-03&
// category=hosting"), or of another screen when it starts with a path.
type Row struct {
	Key   string          `json:"key"`
	Level int             `json:"level,omitempty"`
	Kind  string          `json:"kind,omitempty"`
	Cells map[string]Cell `json:"cells"`
	Drill string          `json:"drill,omitempty"`
}

// Cell holds text or a number.
type Cell struct {
	T string   `json:"t,omitempty"`
	N *fin.Dec `json:"n,omitempty"`
	// Drill is the transactions query behind this one number, when it
	// differs from the row's (a fact cell of plan and fact).
	Drill string `json:"drill,omitempty"`
}

// Series is a chart series over X labels (months, weeks).
type Series struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Kind   string  `json:"kind"` // line | bar | area
	Points []Point `json:"points"`
}

// Point is one point of a series.
type Point struct {
	X string  `json:"x"`
	Y fin.Dec `json:"y"`
}

// Text makes a text cell.
func Text(s string) Cell { return Cell{T: s} }

// Num makes a number cell.
func Num(d fin.Dec) Cell { return Cell{N: &d} }
