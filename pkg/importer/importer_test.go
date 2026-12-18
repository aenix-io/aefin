package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aefin/pkg/fin"
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustParse(t *testing.T, format, name string, m *CSVMapping) Statement {
	t.Helper()
	s, err := Parse(format, fixture(t, name), m)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return s
}

func dec(s string) fin.Dec { return fin.MustDec(s) }

func findRow(t *testing.T, s Statement, bankID string) Row {
	t.Helper()
	for _, r := range s.Rows {
		if r.BankID == bankID {
			return r
		}
	}
	t.Fatalf("no row with bank id %q", bankID)
	return Row{}
}

// checkRow compares the fields of want that are set.
func checkRow(t *testing.T, got, want Row) {
	t.Helper()
	cmp := func(field, g, w string) {
		if w != "" && g != w {
			t.Errorf("row %s: %s = %q, want %q", got.BankID, field, g, w)
		}
	}
	cmp("Reference", got.Reference, want.Reference)
	cmp("Date", got.Date, want.Date)
	cmp("ValueDate", got.ValueDate, want.ValueDate)
	cmp("Currency", got.Currency, want.Currency)
	cmp("OrigCurrency", got.OrigCurrency, want.OrigCurrency)
	cmp("VS", got.VS, want.VS)
	cmp("KS", got.KS, want.KS)
	cmp("SS", got.SS, want.SS)
	cmp("Counterparty", got.Counterparty, want.Counterparty)
	cmp("CounterpartyAccount", got.CounterpartyAccount, want.CounterpartyAccount)
	cmp("Description", got.Description, want.Description)
	if want.Amount != 0 && got.Amount != want.Amount {
		t.Errorf("row %s: Amount = %s, want %s", got.BankID, got.Amount, want.Amount)
	}
	if got.OrigAmount != want.OrigAmount {
		t.Errorf("row %s: OrigAmount = %s, want %s", got.BankID, got.OrigAmount, want.OrigAmount)
	}
	if got.FXRate != want.FXRate {
		t.Errorf("row %s: FXRate = %s, want %s", got.BankID, got.FXRate, want.FXRate)
	}
	if got.Fee != want.Fee {
		t.Errorf("row %s: Fee = %s, want %s", got.BankID, got.Fee, want.Fee)
	}
}

func checkStatement(t *testing.T, s Statement, want Statement, rows int) {
	t.Helper()
	for _, c := range [][3]string{
		{"Parser", s.Parser, want.Parser}, {"IBAN", s.IBAN, want.IBAN}, {"Number", s.Number, want.Number},
		{"BankCode", s.BankCode, want.BankCode}, {"Currency", s.Currency, want.Currency},
		{"AccountName", s.AccountName, want.AccountName}, {"From", s.From, want.From}, {"To", s.To, want.To},
	} {
		if c[1] != c[2] {
			t.Errorf("%s = %q, want %q", c[0], c[1], c[2])
		}
	}
	if s.HasBalances != want.HasBalances || s.Opening != want.Opening || s.Closing != want.Closing {
		t.Errorf("balances = %v %s %s, want %v %s %s", s.HasBalances, s.Opening, s.Closing, want.HasBalances, want.Opening, want.Closing)
	}
	if len(s.Rows) != rows {
		t.Errorf("%d rows, want %d", len(s.Rows), rows)
	}
	for i, r := range s.Rows {
		if r.Date == "" || r.BankID == "" && s.Format != fin.FormatCSV {
			t.Errorf("row %d has no date or bank id: %+v", i, r)
		}
		if r.Raw == nil {
			t.Errorf("row %d keeps no raw fields", i)
		}
	}
}

func TestCAMT053(t *testing.T) {
	s := mustParse(t, fin.FormatCAMT053, "camt053_northwind_eur_2026-11.xml", nil)
	checkStatement(t, s, Statement{
		Parser: "camt053/1", IBAN: "CZ7155000000001234567890", Currency: "EUR", AccountName: "Northwind s.r.o.",
		From: "2026-11-01", To: "2026-11-30", HasBalances: true, Opening: dec("25000"), Closing: dec("43710.11"),
	}, 14)
	if s.Raw["seq"] != "11" {
		t.Errorf("Raw[seq] = %q", s.Raw["seq"])
	}
	checkRow(t, findRow(t, s, "5500261102000001"), Row{
		Reference: "INV-2026-0141", Date: "2026-11-02", Amount: dec("12100"), Currency: "EUR",
		Counterparty: "Example GmbH", CounterpartyAccount: "DE89370400440532013000", Description: "Invoice 2026-0141",
	})
	// A foreign-currency card payment: the instructed amount and the rate.
	checkRow(t, findRow(t, s, "5500261104000003"), Row{
		Date: "2026-11-04", ValueDate: "2026-11-03", Amount: dec("-89.99"), OrigAmount: dec("-104.50"), OrigCurrency: "USD", FXRate: dec("1.1612"),
		Counterparty: "GITHUB INC",
	})
	// Czech symbols in the end-to-end id; NOTPROVIDED is no reference.
	checkRow(t, findRow(t, s, "5500261105000004"), Row{
		Reference: "/VS20261105/KS0308", VS: "20261105", KS: "0308", Amount: dec("-4800"),
		Counterparty: "Fabrikam Consulting s.r.o.",
	})
	if r := findRow(t, s, "5500261103000002"); r.Reference != "" {
		t.Errorf("NOTPROVIDED became the reference %q", r.Reference)
	}
	checkRow(t, findRow(t, s, "5500261118000010"), Row{CounterpartyAccount: "123456789", Amount: dec("-620")})
	checkRow(t, findRow(t, s, "5500261124000012"), Row{VS: "2026112", SS: "77", Amount: dec("-1100")})
}

func TestCAMT053BatchAndOldVersion(t *testing.T) {
	s := mustParse(t, fin.FormatCAMT053, "camt053_v02_batch.xml", nil)
	checkStatement(t, s, Statement{
		Parser: "camt053/1", Number: "2900123456", Currency: "CZK", AccountName: "Fabrikam Consulting s.r.o.",
		From: "2026-11-05", To: "2026-11-12", HasBalances: true, Opening: dec("-1500"), Closing: dec("27300"),
	}, 4)
	checkRow(t, findRow(t, s, "8800001"), Row{
		Date: "2026-11-05", Amount: dec("30000"), VS: "20261105", KS: "0308", SS: "",
		Counterparty: "Northwind s.r.o.", CounterpartyAccount: "1234567890/5500",
	})
	// The batch is split into its two payments, which sum to the entry.
	checkRow(t, findRow(t, s, "8800002-1"), Row{Amount: dec("-600"), VS: "7700112233", Reference: "7700112233",
		Counterparty: "Vodafone Czech Republic a.s.", CounterpartyAccount: "CZ6508000000192000145399"})
	checkRow(t, findRow(t, s, "8800002-2"), Row{Amount: dec("-400"), VS: "5500998877", KS: "0308", Counterparty: "PRE a.s."})
	// A batch whose parts do not sum to the entry stays one row.
	checkRow(t, findRow(t, s, "8800003"), Row{Amount: dec("-200"), Description: "part one"})
	// The pending entry is left out.
	for _, r := range s.Rows {
		if r.BankID == "8800004" {
			t.Error("a pending entry became a row")
		}
	}
}

func TestMT940(t *testing.T) {
	s := mustParse(t, fin.FormatMT940, "mt940_northwind_eur_2026-11.sta", nil)
	checkStatement(t, s, Statement{
		Parser: "mt940/1", IBAN: "CZ7155000000001234567890", Currency: "EUR",
		From: "2026-11-02", To: "2026-11-30", HasBalances: true, Opening: dec("25000"), Closing: dec("43710.11"),
	}, 14)
	checkRow(t, findRow(t, s, "5500261102000001"), Row{
		Reference: "INV-2026-0141", Date: "2026-11-02", ValueDate: "2026-11-02", Amount: dec("12100"), Currency: "EUR",
		Counterparty: "Example GmbH", CounterpartyAccount: "DE89370400440532013000", Description: "Invoice 2026-0141",
	})
	checkRow(t, findRow(t, s, "5500261104000003"), Row{Date: "2026-11-04", ValueDate: "2026-11-03", Amount: dec("-89.99")})
	checkRow(t, findRow(t, s, "5500261105000004"), Row{Reference: "/VS20261105/KS0308", VS: "20261105", KS: "0308",
		Counterparty: "Fabrikam Consulting s.r.o."})
	checkRow(t, findRow(t, s, "5500261112000008"), Row{Date: "2026-11-12", ValueDate: "2026-11-13", Amount: dec("7260")})
}

func TestMT940MultiStatementAndCzech86(t *testing.T) {
	data := ":20:ST1\r\n:25:2010/2801234567\r\n:28C:1\r\n:60F:C261031CZK1000,00\r\n" +
		":61:2611021102D100,00NMSCNONREF//B1\r\n:86:Platba /VS/123/KS/0308/SS/9 najem\r\n" +
		":62F:C261102CZK900,00\r\n-\r\n" +
		":20:ST2\r\n:25:2010/2801234567\r\n:28C:2\r\n:60F:C261102CZK900,00\r\n" +
		":61:2612300102RC50,00NMSCREF1//B2\r\nsupplementary\r\n:86:reversal\r\n" +
		":61:261231C0,50NMSCNONREF\r\n" +
		":62F:C261231CZK850,50\r\n"
	s, err := Parse(fin.FormatMT940, []byte(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.Number != "2801234567" || s.BankCode != "2010" || s.Opening != dec("1000") || s.Closing != dec("850.50") || len(s.Rows) != 3 {
		t.Fatalf("statement = %+v", s)
	}
	checkRow(t, s.Rows[0], Row{VS: "123", KS: "0308", SS: "9", Amount: dec("-100"), Description: "Platba /VS/123/KS/0308/SS/9 najem"})
	// Entry date 0102 after a value date in December belongs to the next year.
	checkRow(t, s.Rows[1], Row{Date: "2027-01-02", ValueDate: "2026-12-30", Amount: dec("-50"), Reference: "REF1"})
	if s.Rows[2].BankID != "" || s.Rows[2].Amount != dec("0.50") {
		t.Errorf("a line without a bank reference: %+v", s.Rows[2])
	}
}

func TestFio(t *testing.T) {
	s := mustParse(t, fin.FormatFio, "fio_northwind_czk_2026-11.json", nil)
	checkStatement(t, s, Statement{
		Parser: "fio/1", IBAN: "CZ1120100000002801234567", Number: "2801234567", BankCode: "2010", Currency: "CZK",
		From: "2026-11-01", To: "2026-11-30", HasBalances: true, Opening: dec("184250.50"), Closing: dec("161220.27"),
	}, 16)
	checkRow(t, findRow(t, s, "30011500101"), Row{Date: "2026-11-02", Amount: dec("60500"), Currency: "CZK", VS: "20260141", KS: "0308",
		Counterparty: "Contoso CZ s.r.o.", CounterpartyAccount: "2900123456/0800", Description: "Faktura 20260141"})
	checkRow(t, findRow(t, s, "30011500103"), Row{Amount: dec("-1138.50"), OrigAmount: dec("-45"), OrigCurrency: "EUR", Counterparty: "Fourth Coffee Brno"})
	checkRow(t, findRow(t, s, "30011500104"), Row{CounterpartyAccount: "19-2000145399/0710", VS: "5021234567", KS: "1148"})
	checkRow(t, findRow(t, s, "30011500114"), Row{SS: "4455", VS: "261125"})
}

func TestGPC(t *testing.T) {
	s := mustParse(t, fin.FormatGPC, "gpc_northwind_czk_2026-11.gpc", nil)
	checkStatement(t, s, Statement{
		Parser: "gpc/1", Number: "2801234567", Currency: "CZK", AccountName: "Northwind s.r.o.",
		From: "2026-11-01", To: "2026-11-30", HasBalances: true, Opening: dec("184250.50"), Closing: dec("161220.27"),
	}, 16)
	checkRow(t, findRow(t, s, "30011500101"), Row{Date: "2026-11-02", ValueDate: "2026-11-02", Amount: dec("60500"), Currency: "CZK",
		VS: "20260141", KS: "0308", Counterparty: "Contoso CZ s.r.o.", CounterpartyAccount: "2900123456/0800", Description: "Faktura 20260141"})
	checkRow(t, findRow(t, s, "30011500104"), Row{CounterpartyAccount: "19-2000145399/0710", Amount: dec("-48000")})
	checkRow(t, findRow(t, s, "30011500116"), Row{Amount: dec("1.27"), Description: "Úrok"})
	if s.Raw["debit_turnover"] != "193831.50" || s.Raw["credit_turnover"] != "170801.27" {
		t.Errorf("turnovers = %v", s.Raw)
	}
}

func TestGPCReversalsAndCurrency(t *testing.T) {
	head := "074" + "0000002801234567" + pad("Northwind EUR", 20) + "311026" + "00000000010000" + "+" + "00000000010100" + "+" +
		"00000000000000" + "0" + "00000000000000" + "0" + "001" + "301126" + strings.Repeat(" ", 14)
	item := func(doc, amount, code string) string {
		return "075" + "0000002801234567" + "0000000000000000" + doc + amount + code + "0000000000" + "00" + "0000" + "0000" +
			"0000000000" + "051126" + pad("Example GmbH", 20) + "0" + "0978" + "051126"
	}
	data := head + "\r\n" + item("0000000000001", "000000000300", "2") + "\r\n" + item("0000000000002", "000000000100", "1") + "\r\n" +
		item("0000000000003", "000000000100", "4") + "\r\n" + item("0000000000004", "000000000200", "5") + "\r\n" +
		"076" + pad("TX-1", 26) + "051126" + "Extra message" + "\r\n"
	s, err := Parse(fin.FormatGPC, []byte(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	want := []string{"3.00", "-1.00", "1.00", "-2.00"}
	for i, r := range s.Rows {
		if r.Amount.String() != want[i] || r.Currency != "EUR" {
			t.Errorf("row %d: %s %s, want %s EUR", i, r.Amount, r.Currency, want[i])
		}
	}
	if s.Rows[3].Raw["transaction_id"] != "TX-1" || s.Rows[3].Description != "Extra message" {
		t.Errorf("the 076 record was not attached: %+v", s.Rows[3])
	}
}

func pad(s string, n int) string { return s + strings.Repeat(" ", n-len([]rune(s))) }

func TestWise(t *testing.T) {
	s := mustParse(t, fin.FormatWise, "wise_northwind_usd_2026-11.csv", nil)
	checkStatement(t, s, Statement{
		Parser: "wise/1", Currency: "USD", From: "2026-11-01", To: "2026-11-28",
		HasBalances: true, Opening: dec("18400"), Closing: dec("44182.93"),
	}, 12)
	if s.Rows[0].BankID != "TRANSFER-1480012001" {
		t.Errorf("rows are not oldest first: %s", s.Rows[0].BankID)
	}
	checkRow(t, findRow(t, s, "TRANSFER-1480012001"), Row{Reference: "INV-1041", Date: "2026-11-01", Amount: dec("24000"), Counterparty: "Example Corp"})
	checkRow(t, findRow(t, s, "TRANSFER-1480012002"), Row{Amount: dec("-6004.12"), Fee: dec("-4.12"),
		Counterparty: "Fabrikam Consulting s.r.o.", CounterpartyAccount: "CZ7208000000002900123456"})
	// A card payment in pounds from the dollar balance.
	checkRow(t, findRow(t, s, "CARD-2201933"), Row{Amount: dec("-31.65"), OrigAmount: dec("-25"), OrigCurrency: "GBP", FXRate: dec("0.79"), Counterparty: "Example Pub London"})
	checkRow(t, findRow(t, s, "BALANCE-310001"), Row{Amount: dec("-1003.50"), Fee: dec("-3.50"), OrigAmount: dec("-920"), OrigCurrency: "EUR", FXRate: dec("0.92")})
}

func TestWiseFeesSeparate(t *testing.T) {
	s := mustParse(t, fin.FormatWise, "wise_fees_separate.csv", nil)
	if s.Opening != dec("1000") || s.Closing != dec("1197.70") || s.Raw["fees"] != "separate" {
		t.Fatalf("statement = %s %s %v", s.Opening, s.Closing, s.Raw)
	}
	checkRow(t, findRow(t, s, "TRANSFER-2"), Row{Amount: dec("-201.50"), Fee: dec("-1.50")})
	checkRow(t, findRow(t, s, "TRANSFER-1"), Row{Amount: dec("500")})
}

func TestOFX1(t *testing.T) {
	s := mustParse(t, fin.FormatOFX, "ofx_northwind_usd_2026-11.ofx", nil)
	checkStatement(t, s, Statement{
		Parser: "ofx/1", Number: "000123456789", BankCode: "999999999", Currency: "USD",
		From: "2026-11-01", To: "2026-11-30", HasBalances: true, Opening: dec("28808.13"), Closing: dec("61234.56"),
	}, 12)
	if s.Raw["opening"] != "derived" || s.Raw["acct_type"] != "CHECKING" {
		t.Errorf("Raw = %v", s.Raw)
	}
	checkRow(t, findRow(t, s, "202611030002"), Row{Date: "2026-11-03", Amount: dec("45000"), Counterparty: "EXAMPLE CORP", Description: "ACH credit INV-1040", Currency: "USD"})
	checkRow(t, findRow(t, s, "202611170008"), Row{Amount: dec("-35"), Description: "Wire fee"})
}

func TestOFX2CreditCard(t *testing.T) {
	s := mustParse(t, fin.FormatOFX, "ofx2_creditcard.ofx", nil)
	checkStatement(t, s, Statement{
		Parser: "ofx/1", Number: "XXXXXXXXXXXX4321", Currency: "USD",
		From: "2026-11-01", To: "2026-11-30", HasBalances: true, Opening: dec("-1642.50"), Closing: dec("-1225.50"),
	}, 3)
	// ORIGCURRENCY: the amount is in dollars, the original was in euros.
	checkRow(t, findRow(t, s, "CC2026110401"), Row{Amount: dec("-58"), OrigAmount: dec("-50"), OrigCurrency: "EUR", FXRate: dec("1.16"),
		Counterparty: "EXAMPLE HOTEL BERLIN", Description: "Hotel & breakfast"})
	// CURRENCY: the amount is in pounds and converts to dollars.
	checkRow(t, findRow(t, s, "CC2026111002"), Row{Amount: dec("-25"), OrigAmount: dec("-20"), OrigCurrency: "GBP", FXRate: dec("1.25"),
		Counterparty: "FOURTH COFFEE LONDON"})
}

func TestOFXWithoutLedgerHasNoBalances(t *testing.T) {
	data := strings.Replace(string(fixture(t, "ofx2_creditcard.ofx")), "<LEDGERBAL><BALAMT>-1225.50</BALAMT><DTASOF>20261130</DTASOF></LEDGERBAL>", "", 1)
	s, err := Parse(fin.FormatOFX, []byte(data), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBalances || s.Raw["opening"] != "" {
		t.Errorf("balances without LEDGERBAL: %v %v", s.HasBalances, s.Raw)
	}
}

func TestCSVCzechSniffed(t *testing.T) {
	data := fixture(t, "csv_cz_bank_cp1250.csv")
	m, headers, sample, err := Sniff(data)
	if err != nil {
		t.Fatal(err)
	}
	want := CSVMapping{Delimiter: ";", Decimal: ",", DateFormat: "DD.MM.YYYY", SkipRows: 2, Encoding: "windows-1250",
		Date: "Datum", Amount: "Částka", Currency: "Měna", Counterparty: "Název protiúčtu", CounterpartyAccount: "Protiúčet",
		VS: "VS", Description: "Zpráva pro příjemce", Balance: "Zůstatek"}
	if m != want {
		t.Fatalf("Sniff mapping\n got %+v\nwant %+v", m, want)
	}
	if len(headers) != 8 || len(sample) != 5 || sample[0][0] != "02.11.2026" {
		t.Fatalf("headers %v, sample %v", headers, sample)
	}
	s, err := Parse(fin.FormatCSV, data, &m)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	checkStatement(t, s, Statement{Parser: "csv/1", Currency: "CZK", From: "2026-11-02", To: "2026-11-30",
		HasBalances: true, Opening: dec("52300"), Closing: dec("79062")}, 10)
	checkRow(t, s.Rows[0], Row{Date: "2026-11-02", Amount: dec("-1250"), Counterparty: "Kancelář Vinohrady", CounterpartyAccount: "1100223344/0100", VS: "2611", Description: "Nájem listopad"})
	checkRow(t, s.Rows[6], Row{Counterparty: "Žluťoučký kůň s.r.o.", Amount: dec("-605")})
	// Parse with a nil mapping sniffs the same.
	s2, err := Parse(fin.FormatCSV, data, nil)
	if err != nil || len(s2.Rows) != 10 {
		t.Fatalf("nil mapping: %v, %d rows", err, len(s2.Rows))
	}
}

func TestCSVGerman(t *testing.T) {
	data := fixture(t, "csv_de_bank.csv")
	m, _, _, err := Sniff(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.Date != "Buchungstag" || m.ValueDate != "Wertstellung" || m.Amount != "Betrag" || m.Currency != "Währung" ||
		m.Counterparty != "Empfänger" || m.CounterpartyAccount != "IBAN" || m.Description != "Verwendungszweck" || m.Decimal != "," {
		t.Fatalf("mapping = %+v", m)
	}
	s, err := Parse(fin.FormatCSV, data, &m)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBalances || len(s.Rows) != 4 {
		t.Fatalf("statement = %+v", s)
	}
	checkRow(t, s.Rows[1], Row{Date: "2026-11-05", ValueDate: "2026-11-06", Amount: dec("12100"), Currency: "EUR", Counterparty: "Example GmbH"})
}

func TestCSVPaidInOut(t *testing.T) {
	data := fixture(t, "csv_en_paid_in_out.csv")
	m, _, _, err := Sniff(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.Credit != "Paid in" || m.Debit != "Paid out" || m.DateFormat != "MM/DD/YYYY" || m.Delimiter != "," {
		t.Fatalf("mapping = %+v", m)
	}
	s, err := Parse(fin.FormatCSV, data, &m)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.Opening != 0 || s.Closing != dec("987.60") || s.Rows[0].Date != "2026-11-02" || s.Rows[1].Amount != dec("-5") {
		t.Fatalf("statement = %+v", s)
	}
}

func TestCSVExplicitMapping(t *testing.T) {
	data := []byte("x\n2026-11-01|1|-12.5|Example|ref 1|VS 42\n2026-11-02|2|30|Contoso|ref 2|\n")
	m := CSVMapping{Delimiter: "|", SkipRows: 0, Date: "0", BankID: "1", Amount: "2", Counterparty: "3", Reference: "4", Description: "5"}
	// The first line is the header row, so data starts on line 2; with
	// index columns the header names do not matter.
	s, err := Parse(fin.FormatCSV, data, &m)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Rows) != 2 || s.Rows[0].Amount != dec("-12.5") || s.Rows[0].VS != "42" || s.Rows[1].BankID != "2" {
		t.Fatalf("rows = %+v", s.Rows)
	}
	m.DateFormat = "DD.MM.YYYY"
	if _, err := Parse(fin.FormatCSV, data, &m); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("a wrong date format: %v", err)
	}
	m.DateFormat, m.Amount = "", "Betrag"
	if _, err := Parse(fin.FormatCSV, data, &m); err == nil || !strings.Contains(err.Error(), `"Betrag"`) {
		t.Errorf("an unknown column: %v", err)
	}
}

// The same movements exported in two formats give the same fingerprints.
func TestFingerprintAcrossFormats(t *testing.T) {
	pairs := []struct {
		a, b         string
		fa, fb       string
		account      string
		wantMatching int
	}{
		{"camt053_northwind_eur_2026-11.xml", "mt940_northwind_eur_2026-11.sta", fin.FormatCAMT053, fin.FormatMT940, "acct-eur", 14},
		{"fio_northwind_czk_2026-11.json", "gpc_northwind_czk_2026-11.gpc", fin.FormatFio, fin.FormatGPC, "acct-czk", 16},
	}
	for _, p := range pairs {
		a := mustParse(t, p.fa, p.a, nil)
		b := mustParse(t, p.fb, p.b, nil)
		fps := map[string]int{}
		for _, r := range a.Rows {
			fps[Fingerprint(p.account, r)]++
		}
		matching := 0
		for _, r := range b.Rows {
			if fps[Fingerprint(p.account, r)] > 0 {
				matching++
			} else {
				t.Errorf("%s row %s (%s %s %q) has no twin in %s", p.b, r.BankID, r.Date, r.Amount, r.Counterparty, p.a)
			}
		}
		if matching != p.wantMatching {
			t.Errorf("%s vs %s: %d matching rows, want %d", p.a, p.b, matching, p.wantMatching)
		}
		for i := range a.Rows {
			if a.Rows[i].BankID != b.Rows[i].BankID {
				t.Errorf("%s row %d: bank id %s vs %s", p.a, i, a.Rows[i].BankID, b.Rows[i].BankID)
			}
		}
	}
}

func TestFingerprint(t *testing.T) {
	r := Row{Date: "2026-11-02", Amount: dec("-1250"), Currency: "czk", Counterparty: "  Kancelář   Vinohrady, s.r.o. (Praha 2) and more text"}
	got := Fingerprint("acct", r)
	if want := "acct|2026-11-02|-1250.00|CZK|kancelarvinohradysroprah"; got != want {
		t.Errorf("Fingerprint = %q, want %q", got, want)
	}
	r2 := r
	r2.Counterparty = "KANCELAR VINOHRADY S.R.O. PRAHA 2 AND OTHER"
	if Fingerprint("acct", r2) != got {
		t.Errorf("case, diacritics and punctuation change the fingerprint: %q", Fingerprint("acct", r2))
	}
	r2.Amount = dec("1250")
	if Fingerprint("acct", r2) == got {
		t.Error("the sign does not change the fingerprint")
	}
}

func TestValidate(t *testing.T) {
	s := mustParse(t, fin.FormatCAMT053, "camt053_northwind_eur_2026-11.xml", nil)
	s.Closing += dec("10")
	err := s.Validate()
	if err == nil {
		t.Fatal("an unbalanced statement passed")
	}
	for _, part := range []string{"25000.00", "18710.11", "43710.11", "43720.11", "10.00"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the error %q does not name %s", err, part)
		}
	}
	s.HasBalances = false
	if err := s.Validate(); err != nil {
		t.Errorf("a statement without balances: %v", err)
	}
}

// Each format rejects an unbalanced file through Validate.
func TestBalanceMismatch(t *testing.T) {
	cases := []struct {
		format, file, from, to string
	}{
		{fin.FormatCAMT053, "camt053_northwind_eur_2026-11.xml", `<Amt Ccy="EUR">43710.11</Amt>`, `<Amt Ccy="EUR">43710.12</Amt>`},
		{fin.FormatMT940, "mt940_northwind_eur_2026-11.sta", ":62F:C261130EUR43710,11", ":62F:C261130EUR43711,11"},
		{fin.FormatFio, "fio_northwind_czk_2026-11.json", `"closingBalance": 161220.27`, `"closingBalance": 161220.28`},
		{fin.FormatGPC, "gpc_northwind_czk_2026-11.gpc", "00000016122027+", "00000016122028+"},
		{fin.FormatWise, "wise_northwind_usd_2026-11.csv", ",44182.93,", ",44182.99,"},
		{fin.FormatCSV, "csv_en_paid_in_out.csv", "Opening deposit,,505.00,505.00", "Opening deposit,,505.00,506.00"},
	}
	for _, c := range cases {
		data := string(fixture(t, c.file))
		if !strings.Contains(data, c.from) {
			t.Fatalf("%s does not contain %q", c.file, c.from)
		}
		s, err := Parse(c.format, []byte(strings.Replace(data, c.from, c.to, 1)), nil)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if err := s.Validate(); err == nil {
			t.Errorf("%s: an unbalanced file passed Validate", c.file)
		}
	}
}

func TestMalformed(t *testing.T) {
	cases := []struct {
		format string
		data   string
		want   string
	}{
		{fin.FormatCAMT053, "<Document><BkToCstmrStmt><Stmt>\n<Ntry></Stmt>", "line 2"},
		{fin.FormatCAMT053, "<Document><BkToCstmrStmt></BkToCstmrStmt></Document>", "no <Stmt>"},
		{fin.FormatCAMT053, `<Document><BkToCstmrStmt><Stmt><Acct><Id><IBAN>X</IBAN></Id></Acct><Ntry><Amt Ccy="EUR">1,5</Amt><CdtDbtInd>CRDT</CdtDbtInd><BookgDt><Dt>2026-11-01</Dt></BookgDt></Ntry></Stmt></BkToCstmrStmt></Document>`, "entry 1"},
		{fin.FormatCAMT053, `<Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="EUR">1</Amt><CdtDbtInd>CRDT</CdtDbtInd></Ntry></Stmt></BkToCstmrStmt></Document>`, "no booking date"},
		{fin.FormatFio, `{"accountStatement": {"info": {}, "transactionList": {"transaction": [{"column22": {"value": 1}, "column0": {"value": "yesterday"}}]}}}`, "transaction 1"},
		{fin.FormatFio, `{"accountStatement": `, "malformed"},
		{fin.FormatFio, `{"other": 1}`, "accountStatement"},
		{fin.FormatWise, "Date,Amount\n01-11-2026,1\n", "TransferWise ID"},
		{fin.FormatWise, "TransferWise ID,Date,Amount,Currency\nT1,2026-13-45,1,USD\n", "line 2"},
		{fin.FormatWise, "TransferWise ID,Date,Amount,Currency\nT1,01-11-2026,1,USD\nT2,01-11-2026,1,EUR\n", "mixes USD and EUR"},
		{fin.FormatGPC, "075short", "line 1"},
		{fin.FormatGPC, "999", "unknown record type"},
		{fin.FormatGPC, "074" + strings.Repeat("x", 111), "line 1"},
		{fin.FormatMT940, ":20:A\n:61:2611XX\n", "line 2"},
		{fin.FormatMT940, ":20:A\n:60F:C261031EUR1,00\n:61:261101C1,00\n:62F:C261101EUR2,00\n", "transaction type"},
		{fin.FormatMT940, "hello\n:20:A\n", "line 1"},
		{fin.FormatMT940, ":20:A\n:60F:C261031EUR1,00\n", "only one of"},
		{fin.FormatOFX, "OFXHEADER:100\n<OFX><BANKMSGSRSV1></BANKMSGSRSV1></OFX>", "STMTRS"},
		{fin.FormatOFX, "<OFX><STMTRS><CURDEF>USD<BANKTRANLIST><STMTTRN><TRNAMT>abc<FITID>1<DTPOSTED>20261101</STMTTRN></BANKTRANLIST></STMTRS></OFX>", "TRNAMT"},
		{fin.FormatOFX, "plain text", "no <OFX>"},
		{fin.FormatCSV, "", "empty"},
		{fin.FormatPDF, "%PDF-1.4", "MCP"},
		{FormatISDOC, "<Invoice/>", "ParseISDOC"},
		{"", "x", "not recognised"},
		{"xls", "x", "unknown"},
	}
	for _, c := range cases {
		_, err := Parse(c.format, []byte(c.data), nil)
		if err == nil {
			t.Errorf("%s %q: no error", c.format, c.data)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: error %q does not mention %q", c.format, c.data, err, c.want)
		}
	}
}

func TestMissingOptionalFields(t *testing.T) {
	// A camt.053 entry with no details, no value date, no references.
	camt := `<Document><BkToCstmrStmt><Stmt><Acct><Id><IBAN>CZ7155000000001234567890</IBAN></Id></Acct>` +
		`<Ntry><Amt Ccy="EUR">5</Amt><CdtDbtInd>DBIT</CdtDbtInd><BookgDt><Dt>2026-11-03</Dt></BookgDt></Ntry></Stmt></BkToCstmrStmt></Document>`
	s, err := Parse(fin.FormatCAMT053, []byte(camt), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBalances || len(s.Rows) != 1 || s.Rows[0].Amount != dec("-5") || s.Currency != "" || s.From != "2026-11-03" || s.To != "2026-11-03" {
		t.Errorf("statement = %+v", s)
	}
	// A Fio movement with only the required columns.
	fio := `{"accountStatement": {"info": {"currency": "CZK"}, "transactionList": {"transaction": [{"column22": {"value": 7, "name": "ID pohybu", "id": 22}, "column0": {"value": "2026-11-05+0100"}, "column1": {"value": 1.5e2}, "column2": null}]}}}`
	s, err = Parse(fin.FormatFio, []byte(fio), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBalances || s.Rows[0].Amount != dec("150") || s.Rows[0].Currency != "CZK" || s.Rows[0].BankID != "7" {
		t.Errorf("statement = %+v", s)
	}
	// A Wise file without running balances.
	s, err = Parse(fin.FormatWise, []byte("TransferWise ID,Date,Amount,Currency\nT1,01-11-2026,-1.25,USD\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasBalances || s.Rows[0].Amount != dec("-1.25") {
		t.Errorf("statement = %+v", s)
	}
}

func TestDetect(t *testing.T) {
	cases := []struct{ name, file, want string }{
		{"statement.xml", "camt053_northwind_eur_2026-11.xml", fin.FormatCAMT053},
		{"x.xml", "camt053_v02_batch.xml", fin.FormatCAMT053},
		{"x.json", "fio_northwind_czk_2026-11.json", fin.FormatFio},
		{"x.csv", "wise_northwind_usd_2026-11.csv", fin.FormatWise},
		{"x.csv", "wise_fees_separate.csv", fin.FormatWise},
		{"x.gpc", "gpc_northwind_czk_2026-11.gpc", fin.FormatGPC},
		{"x.sta", "mt940_northwind_eur_2026-11.sta", fin.FormatMT940},
		{"x.ofx", "ofx_northwind_usd_2026-11.ofx", fin.FormatOFX},
		{"x.ofx", "ofx2_creditcard.ofx", fin.FormatOFX},
		{"x.csv", "csv_cz_bank_cp1250.csv", fin.FormatCSV},
		{"x.csv", "csv_de_bank.csv", fin.FormatCSV},
		{"x.csv", "csv_en_paid_in_out.csv", fin.FormatCSV},
		{"x.isdoc", "isdoc_cz_vat.isdoc", FormatISDOC},
		{"x.isdocx", "isdoc_cz_vat.isdocx", FormatISDOC},
		{"x.pdf", "isdoc_embedded.pdf", fin.FormatPDF},
		{"x.pdf", "no_isdoc.pdf", fin.FormatPDF},
	}
	for _, c := range cases {
		if got := Detect(c.name, fixture(t, c.file)); got != c.want {
			t.Errorf("Detect(%s) = %q, want %q", c.file, got, c.want)
		}
	}
	for _, c := range []struct{ name, data, want string }{
		{"a.txt", "hello world", ""},
		{"a.zip", "PK\x03\x04garbage", ""},
		{"a.json", `{"a": 1}`, ""},
		{"a.xml", "<html></html>", ""},
		{"a.sta", "no fields here", fin.FormatMT940},
		{"a.txt", "\ufeff:20:X\n:25:Y\n:60F:C261031EUR1,00\n", fin.FormatMT940},
	} {
		if got := Detect(c.name, []byte(c.data)); got != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.data, got, c.want)
		}
	}
}

func TestSymbols(t *testing.T) {
	cases := []struct{ in, vs, ks, ss string }{
		{"/VS123/SS/KS0308", "123", "0308", ""},
		{"/VS/0000123/KS/308/SS/45", "123", "0308", "45"},
		{"VS: 2026112 KS 0558", "2026112", "0558", ""},
		{"vs=77 ss.88", "77", "", "88"},
		{"VSADNI 123", "", "", ""},
		{"NEWS123", "", "", ""},
		{"", "", "", ""},
	}
	for _, c := range cases {
		vs, ks, ss := symbols(c.in)
		if vs != c.vs || ks != c.ks || ss != c.ss {
			t.Errorf("symbols(%q) = %q %q %q, want %q %q %q", c.in, vs, ks, ss, c.vs, c.ks, c.ss)
		}
	}
}
