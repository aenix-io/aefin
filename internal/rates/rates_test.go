package rates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchCNBSendsUserAgentAndParses(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("Date|1 EUR|100 JPY|1 USD\n02.01.2026|25.000|15.500|24.000\n05.01.2026|25.100|15.400|24.100\n"))
	}))
	defer srv.Close()
	f := New()
	f.CNBURL = srv.URL + "/?year="
	rs, err := f.Fetch(context.Background(), "cnb", "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if ua != UserAgent {
		t.Fatalf("user agent %q", ua)
	}
	found := false
	for _, r := range rs {
		if r.Date == "2026-01-02" && r.Base == "JPY" && r.Quote == "CZK" && r.Rate.String() == "0.155" {
			found = true
		}
	}
	if !found || len(rs) != 6 {
		t.Fatalf("rates %+v", rs)
	}
}
