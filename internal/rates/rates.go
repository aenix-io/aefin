// Package rates fetches official exchange rates: the Czech National
// Bank's daily fixing (the legal rate of a Czech company's books) and the
// European Central Bank's reference rates.
package rates

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aefin/pkg/fin"
)

// Default endpoints.
const (
	// UserAgent names aefin to the rate sources.
	UserAgent  = "aefin/1 (+https://github.com/aenix-io/aefin)"
	CNBYearURL = "https://www.cnb.cz/en/financial-markets/foreign-exchange-market/central-bank-exchange-rate-fixing/central-bank-exchange-rate-fixing/year.txt?year="
	ECBHistURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.zip"
)

// Fetcher reads rates over HTTP.
type Fetcher struct {
	Client *http.Client
	CNBURL string // year.txt?year= prefix
	ECBURL string // the history zip
}

// New is a fetcher with the official endpoints.
func New() *Fetcher {
	return &Fetcher{Client: &http.Client{Timeout: 30 * time.Second}, CNBURL: CNBYearURL, ECBURL: ECBHistURL}
}

// Fetch returns the source's rates for the days from..to (YYYY-MM-DD).
func (f *Fetcher) Fetch(ctx context.Context, source, from, to string) ([]fin.Rate, error) {
	switch source {
	case fin.RateCNB:
		return f.cnb(ctx, from, to)
	case fin.RateECB:
		return f.ecb(ctx, from, to)
	}
	return nil, fmt.Errorf("aefin fetches rates only from cnb and ecb, not %q", source)
}

func (f *Fetcher) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// The ČNB site holds requests with Go's default user agent until they
	// time out.
	req.Header.Set("User-Agent", UserAgent)
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

func (f *Fetcher) cnb(ctx context.Context, from, to string) ([]fin.Rate, error) {
	if len(from) < 4 || len(to) < 4 {
		return nil, errors.New("a period is needed")
	}
	y0, _ := strconv.Atoi(from[:4])
	y1, _ := strconv.Atoi(to[:4])
	var out []fin.Rate
	for y := y0; y <= y1; y++ {
		body, err := f.get(ctx, f.CNBURL+strconv.Itoa(y))
		if err != nil {
			return nil, fmt.Errorf("ČNB rates for %d: %w", y, err)
		}
		rs, err := ParseCNBYear(body)
		if err != nil {
			return nil, fmt.Errorf("ČNB rates for %d: %w", y, err)
		}
		for _, r := range rs {
			if r.Date >= from && r.Date <= to {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// ParseCNBYear reads the ČNB yearly file: a header "Date|1 AUD|...|100 JPY|..."
// (a header line again where the currency list changes) and rows
// "02.01.2026|13.797|...". Rates are CZK per one unit of the currency.
func ParseCNBYear(body []byte) ([]fin.Rate, error) {
	var out []fin.Rate
	var cols []struct {
		cur   string
		units int64
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		parts := strings.Split(text, "|")
		if strings.HasPrefix(parts[0], "Date") || strings.HasPrefix(parts[0], "Datum") {
			cols = cols[:0]
			for _, h := range parts[1:] {
				n, cur, ok := strings.Cut(strings.TrimSpace(h), " ")
				units, err := strconv.ParseInt(n, 10, 64)
				if !ok || err != nil || units <= 0 {
					return nil, fmt.Errorf("line %d: column %q is not \"<units> <currency>\"", line, h)
				}
				cols = append(cols, struct {
					cur   string
					units int64
				}{cur, units})
			}
			continue
		}
		if len(cols) == 0 {
			return nil, fmt.Errorf("line %d: rates before the header", line)
		}
		d, err := time.Parse("02.01.2006", parts[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: %q is not a date", line, parts[0])
		}
		for i, v := range parts[1:] {
			if i >= len(cols) || strings.TrimSpace(v) == "" {
				continue
			}
			r, err := fin.ParseLocaleDec(v, '.')
			if err != nil {
				return nil, fmt.Errorf("line %d: %q is not a rate", line, v)
			}
			out = append(out, fin.Rate{Date: d.Format("2006-01-02"), Base: cols[i].cur, Quote: "CZK", Rate: r.MulRat(1, cols[i].units), Source: fin.RateCNB})
		}
	}
	return out, sc.Err()
}

func (f *Fetcher) ecb(ctx context.Context, from, to string) ([]fin.Rate, error) {
	body, err := f.get(ctx, f.ECBURL)
	if err != nil {
		return nil, fmt.Errorf("ECB rates: %w", err)
	}
	rs, err := ParseECBZip(body, from, to)
	if err != nil {
		return nil, fmt.Errorf("ECB rates: %w", err)
	}
	return rs, nil
}

// ParseECBZip reads eurofxref-hist.zip (one CSV "Date,USD,JPY,..." with
// "N/A" for missing values) and keeps the days from..to. Rates are units
// of the currency per one euro.
func ParseECBZip(body []byte, from, to string) ([]fin.Rate, error) {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	if len(zr.File) == 0 {
		return nil, errors.New("the archive is empty")
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return ParseECBCSV(rc, from, to)
}

// ParseECBCSV reads the ECB history CSV.
func ParseECBCSV(r io.Reader, from, to string) ([]fin.Rate, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return nil, err
	}
	var out []fin.Rate
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) == 0 {
			continue
		}
		day := strings.TrimSpace(rec[0])
		if day < from || day > to {
			continue
		}
		for i := 1; i < len(rec) && i < len(head); i++ {
			cur, v := strings.TrimSpace(head[i]), strings.TrimSpace(rec[i])
			if cur == "" || v == "" || v == "N/A" {
				continue
			}
			rate, err := fin.ParseDec(v)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %q is not a rate", day, cur, v)
			}
			out = append(out, fin.Rate{Date: day, Base: "EUR", Quote: cur, Rate: rate, Source: fin.RateECB})
		}
	}
	return out, nil
}
