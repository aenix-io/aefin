package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aefin/pkg/fin"
)

// nulls lists the paths of the JSON nulls in v.
func nulls(path string, v any, out *[]string) {
	switch x := v.(type) {
	case nil:
		*out = append(*out, path)
	case map[string]any:
		for k, e := range x {
			nulls(path+"."+k, e, out)
		}
	case []any:
		for i, e := range x {
			if i > 2 {
				break
			}
			nulls(path+"[]", e, out)
		}
	}
}

// singleNulls are the fields that hold one record or nothing: a null
// there means "none", not an empty list.
var singleNulls = regexp.MustCompile(`\.(document|suggestion|pair|chain|account|counterparty|template|mapping|rule_offer|current|delta|value|n|last_backup|vat|pair_txn)$`)

func TestNoListIsNull(t *testing.T) {
	for _, seeded := range []bool{false, true} {
		srv, h := newTestServer(t)
		c := &client{t: t, base: srv.URL, hc: &http.Client{Timeout: time.Minute}}
		params := map[string][]string{"entity": {"e2e-sro"}, "month": {"2026-11"}, "kind": {"customer"}}
		if seeded {
			f := runFirstMonth(t, c)
			var b struct {
				Budget fin.Budget `json:"budget"`
			}
			c.call(http.MethodPost, "/api/budgets", map[string]any{"entity": "e2e-sro", "year": 2026, "name": "approved"}, &b)
			params["txns"] = []string{f.txn("Sent money to Office Share Ltd").ID}
			params["chains"] = []string{f.chain}
			params["invoices"] = []string{f.invoices["INV-101"], f.invoices["INV-102"]}
			params["budgets"] = []string{b.Budget.ID}
		}
		params["reports"] = reportIDs
		var paths []string
		for _, r := range h.routes() {
			method, pattern, _ := strings.Cut(r.pattern, " ")
			if method != http.MethodGet || strings.HasSuffix(pattern, "/file") {
				continue
			}
			paths = append(paths, expand(t, pattern, params, seeded)...)
		}
		sort.Strings(paths)
		for _, p := range paths {
			for _, q := range []string{"", "entity=e2e-sro&from=2026-11&to=2026-11"} {
				u := p
				if q != "" && strings.HasPrefix(p, "/api/reports/") {
					u += "?" + q
				} else if q != "" {
					continue
				}
				code, body := c.raw(http.MethodGet, u, "", nil)
				if code == http.StatusNotFound && !seeded {
					continue // no record to show yet
				}
				if code != http.StatusOK {
					t.Errorf("GET %s: %d %s", u, code, body)
					continue
				}
				var v any
				if err := json.Unmarshal(body, &v); err != nil {
					t.Errorf("GET %s: %v", u, err)
					continue
				}
				var found []string
				nulls("", v, &found)
				for _, n := range found {
					if !singleNulls.MatchString(n) {
						t.Errorf("GET %s (seeded %v): %s is null; a list answers [] and an object {}", u, seeded, n)
					}
				}
			}
		}
	}
}

// expand fills a route's path parameters; a route with a parameter the
// test does not know fails, so that a new list route is covered.
func expand(t *testing.T, pattern string, params map[string][]string, seeded bool) []string {
	t.Helper()
	re := regexp.MustCompile(`\{([a-z]+)\}`)
	if !re.MatchString(pattern) {
		return []string{pattern}
	}
	out := []string{pattern}
	for _, m := range re.FindAllStringSubmatch(pattern, -1) {
		key := m[1]
		if key == "id" {
			seg := strings.Split(strings.TrimPrefix(pattern, "/api/"), "/")[0]
			key = seg
		}
		vals, ok := params[key]
		if !ok {
			if !seeded {
				return nil
			}
			t.Fatalf("the route %s has a parameter %s the test cannot fill: add a value to TestNoListIsNull", pattern, m[0])
		}
		var next []string
		for _, p := range out {
			for _, v := range vals {
				next = append(next, strings.Replace(p, m[0], url.PathEscape(v), 1))
			}
		}
		out = next
	}
	return out
}
