package fin

import (
	"sort"
	"strings"
)

// AR aging buckets.
const (
	AgingCurrent = "current"
	Aging1to30   = "1-30"
	Aging31to60  = "31-60"
	Aging61to90  = "61-90"
	AgingOver90  = "90+"
)

// AgingBuckets lists the buckets in order.
var AgingBuckets = []string{AgingCurrent, Aging1to30, Aging31to60, Aging61to90, AgingOver90}

// AgingBucket puts an invoice into its aging bucket by the days past due:
// not yet due (0 or less) is current.
func AgingBucket(daysOverdue int) string {
	switch {
	case daysOverdue <= 0:
		return AgingCurrent
	case daysOverdue <= 30:
		return Aging1to30
	case daysOverdue <= 60:
		return Aging31to60
	case daysOverdue <= 90:
		return Aging61to90
	}
	return AgingOver90
}

// allocDate is the payment date of an allocation: Date, or the day of At.
func allocDate(a Allocation) string {
	if a.Date != "" {
		return a.Date
	}
	if len(a.At) >= 10 {
		return a.At[:10]
	}
	return ""
}

// InvoiceState derives an invoice's status as of today ("YYYY-MM-DD")
// from its allocations: paid is what the allocations settled (in the
// invoice currency, allocations dated after today are not counted yet),
// outstanding what is left, daysOverdue the days past the due date while
// something is left, and paidDate the day the last part needed arrived.
// Draft and written-off invoices keep their status; a written-off invoice
// has nothing outstanding. Allocations of other invoices are ignored, so
// the caller may pass all of them.
func InvoiceState(inv Invoice, allocs []Allocation, today string) (status string, paid, outstanding Dec, daysOverdue int, paidDate string) {
	var mine []Allocation
	for _, a := range allocs {
		if a.InvoiceID != inv.ID {
			continue
		}
		if d := allocDate(a); today != "" && d != "" && d > today {
			continue
		}
		mine = append(mine, a)
	}
	sort.SliceStable(mine, func(i, j int) bool { return allocDate(mine[i]) < allocDate(mine[j]) })
	total := inv.Total.Abs()
	for _, a := range mine {
		paid += a.Amount.Abs()
		if paidDate == "" && paid >= total && total > 0 {
			paidDate = allocDate(a)
		}
	}
	outstanding = total - paid
	if outstanding < 0 {
		outstanding = 0
	}
	switch inv.Status {
	case StatusDraft:
		return StatusDraft, paid, outstanding, 0, paidDate
	case StatusWrittenOff:
		return StatusWrittenOff, paid, 0, 0, paidDate
	}
	if outstanding == 0 && total > 0 {
		return StatusPaid, paid, 0, 0, paidDate
	}
	if inv.DueDate != "" && today > inv.DueDate {
		return StatusOverdue, paid, outstanding, DayDiff(inv.DueDate, today), ""
	}
	if paid > 0 {
		return StatusPartial, paid, outstanding, 0, ""
	}
	return StatusOpen, paid, outstanding, 0, ""
}

// InvoiceCustomer is the customer dimension value of an invoice: its own
// CustomerID, else the customer its counterparty is linked to.
func InvoiceCustomer(inv Invoice, cps map[string]Counterparty) string {
	if inv.CustomerID != "" {
		return inv.CustomerID
	}
	if cp, ok := cps[inv.CounterpartyID]; ok {
		return cp.Dims[DimCustomer]
	}
	return ""
}

// InvoicePartyName is the name a list shows for the other side of an
// invoice: the counterparty's name, else the name of the customer the
// invoice carries (a customer value is named after its CRM company), else
// the customer id. It is "" only when the invoice names neither.
func InvoicePartyName(inv Invoice, cps map[string]Counterparty, dims []DimKind) string {
	if cp, ok := cps[inv.CounterpartyID]; ok && strings.TrimSpace(cp.Name) != "" {
		return cp.Name
	}
	cu := InvoiceCustomer(inv, cps)
	if cu == "" {
		return inv.CounterpartyID
	}
	for _, k := range dims {
		if k.ID != DimCustomer {
			continue
		}
		for _, v := range k.Values {
			if v.ID == cu && strings.TrimSpace(v.Name) != "" {
				return v.Name
			}
		}
	}
	return cu
}

// InvoicesByCustomer groups the invoices of one direction (issued or
// received; "" for both) by customer (InvoiceCustomer); invoices with no
// customer are under "". Each group keeps the input order.
func InvoicesByCustomer(invs []Invoice, cps []Counterparty, direction string) map[string][]Invoice {
	byID := make(map[string]Counterparty, len(cps))
	for _, c := range cps {
		byID[c.ID] = c
	}
	out := map[string][]Invoice{}
	for _, inv := range invs {
		if direction != "" && inv.Direction != direction {
			continue
		}
		c := InvoiceCustomer(inv, byID)
		out[c] = append(out[c], inv)
	}
	return out
}
