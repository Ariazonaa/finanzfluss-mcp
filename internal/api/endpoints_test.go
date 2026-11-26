package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type seen struct {
	method, path, query, body string
	ff, wapi                  string
}

// serve liefert die Fixture aus testdata und merkt sich die Anfrage.
func serve(t *testing.T, fixture string) (*Client, *seen) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	s := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.method, s.path, s.body = r.Method, r.URL.Path, string(b)
		s.query = r.URL.Query().Encode() // sortiert
		s.ff, s.wapi = r.Header.Get("Authorization"), r.Header.Get("wapi-authorization")
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "ua"), s
}

var (
	ctx = context.Background()
	tok = Tokens{FF: "ff", WAPI: "wapi"}
)

func enc(kv ...string) string {
	q := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		q.Add(kv[i], kv[i+1])
	}
	return q.Encode()
}

func check(t *testing.T, s *seen, method, path, query string) {
	t.Helper()
	if s.method != method || s.path != path {
		t.Errorf("Anfrage = %s %s, erwartet %s %s", s.method, s.path, method, path)
	}
	if s.query != query {
		t.Errorf("Query = %q, erwartet %q", s.query, query)
	}
	if s.ff != "Bearer ff" || s.wapi != "Bearer wapi" {
		t.Errorf("Auth-Header falsch")
	}
}

func TestAccounts(t *testing.T) {
	c, s := serve(t, "accounts.json")
	got, err := c.Accounts(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v4/accounts", "")
	if len(got) != 3 {
		t.Fatalf("len = %d", len(got))
	}
	a := got[0]
	if a.ID != 1001 || a.Type != "01_depot" || a.Name != "Beispiel-Depot" || a.Balance != 1234.5 ||
		a.Currency != "EUR" || a.BankName != "Beispielbank" || a.IsHidden || a.LastSyncDate != "2026-01-02T10:00:00Z" ||
		a.ConnectionStatus != "UPDATED" {
		t.Errorf("Konto 0 = %+v", a)
	}
	if !got[1].IsHidden || got[1].ConnectionStatus != "" {
		t.Errorf("Konto 1 = %+v", got[1])
	}
	if got[2].Name != "" || got[2].BankName != "" || got[2].LastSyncDate != "" {
		t.Errorf("Konto 2 = %+v", got[2])
	}
}

func TestSyncStatus(t *testing.T) {
	c, s := serve(t, "sync.json")
	got, err := c.SyncStatus(ctx, tok, []int{1001, 1002})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v1/accounts/manualSyncRequired", enc("accountId[]", "1001", "accountId[]", "1002"))
	if len(got) != 2 || got[1001] || !got[1002] {
		t.Errorf("got = %v", got)
	}
}

func TestInvestments(t *testing.T) {
	c, s := serve(t, "investments.json")
	got, err := c.Investments(ctx, tok, []int{1001}, 2, 50)
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v1/investments", enc("accountId[]", "1001", "includeHistoric", "false", "page", "2", "perPage", "50"))
	if got.Page != 1 || got.PageCount != 1 || got.TotalCount != 2 || got.CashBalance != 250.75 || len(got.Items) != 2 {
		t.Fatalf("Seite = %+v", got)
	}
	i := got.Items[0]
	want := Investment{ID: 1101, Name: "MSCI World ETF", ISIN: "XX0000000001", WKN: "A0XXXX", Type: "22_etf",
		AccountID: 1001, AccountName: "Beispiel-Depot", Currency: "EUR", NumberOfLots: 10.5, QuoteLast: 100.5,
		QuoteDateTime: "2026-01-02T16:00:00Z", PurchaseValue: 945, CurrentMarketValue: 1055.25,
		ReturnOnInvestment: 110.25, ReturnOnInvestmentInPercent: 11.67, ReceivedTotalDividend: 12.25}
	if i != want {
		t.Errorf("Investment = %+v", i)
	}
	// quote und account null, wkn null
	j := got.Items[1]
	if j.QuoteLast != 0 || j.QuoteDateTime != "" || j.AccountName != "" || j.WKN != "" || j.Name != "Beispiel Aktie" {
		t.Errorf("Investment 1 = %+v", j)
	}
}

func TestMovers(t *testing.T) {
	c, s := serve(t, "movers.json")
	got, err := c.Movers(ctx, tok, "gainers", []int{1001, 1002})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v1/investments/gainersAndLosers", enc("mode", "gainers", "accountId[]", "1001", "accountId[]", "1002"))
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	want := Mover{Name: "MSCI World ETF", ISIN: "XX0000000001", Type: "22_etf", LastEUR: 100.5, ChangeAbsEUR: 1.5, ChangePercent: 1.52}
	if got[0] != want {
		t.Errorf("Mover = %+v", got[0])
	}
	if got[1].ISIN != "" || got[1].LastEUR != 0 {
		t.Errorf("Mover 1 = %+v", got[1])
	}
}

func TestMoversInvalidMode(t *testing.T) {
	c, s := serve(t, "movers.json")
	if _, err := c.Movers(ctx, tok, "foo", nil); err == nil {
		t.Fatal("Fehler erwartet")
	}
	if s.method != "" {
		t.Error("Anfrage trotz ungültigem Modus gesendet")
	}
	if _, err := c.Movers(ctx, tok, "losers", nil); err != nil {
		t.Errorf("losers: %v", err)
	}
}

func TestPerformance(t *testing.T) {
	c, s := serve(t, "performance.json")
	got, err := c.Performance(ctx, tok, PerformanceRequest{AccountIDs: []int{1001}, From: "2026-01-01", To: "2026-01-03", IncludeCash: true, IncludeDividends: false})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "POST", "/v1/performance", enc("ignoreFirstLevelCache", "true"))
	wantBody := `{"accountIds":[1001],"startDate":"2026-01-01","endDate":"2026-01-03","interval":"day","cashFlowAndPerformanceStatisticsParamsList":[{"includeCash":true,"includeDividends":false}]}`
	if s.body != wantBody {
		t.Errorf("Body = %s", s.body)
	}
	if len(got.Points) != 3 || got.IRRTotal != 4.2 || got.NetDividendGain != 5 || got.NetInterestGain != 2.5 || got.NetTradingGain != 20 {
		t.Fatalf("Ergebnis = %+v", got)
	}
	want := PerfPoint{Date: "2026-01-02", TWROR: 1.5, CurrentMarketValue: 1015, PurchaseValue: 1000, ValuationGainAbs: 15, CashBalance: 10}
	if got.Points[1] != want {
		t.Errorf("Punkt = %+v", got.Points[1])
	}
}

func TestPerformanceEmpty(t *testing.T) {
	c, _ := serve(t, "emptyinvestments.json") // enthält kein portfolioPerformanceResults
	got, err := c.Performance(ctx, tok, PerformanceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Points) != 0 || got.IRRTotal != 0 {
		t.Errorf("Ergebnis = %+v", got)
	}
}

func TestTransactions(t *testing.T) {
	c, s := serve(t, "transactions.json")
	got, err := c.Transactions(ctx, tok, TxQuery{AccountIDs: []int{1002}, Page: 1, PerPage: 25, From: "2026-01-01", To: "2026-01-31"})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v7/transactions", enc("accountId[]", "1002", "page", "1", "perPage", "25",
		"minDate", "2026-01-01", "maxDate", "2026-01-31", "order[]", "bankBookingDate DESC", "include[]", "categories"))
	if got.Page != 1 || got.PageCount != 1 || got.TotalCount != 2 || got.TotalSum != 87.66 || len(got.Items) != 2 {
		t.Fatalf("Seite = %+v", got)
	}
	want := Transaction{ID: 1201, AccountID: 1002, Type: "debit", Amount: -12.34, BookingDate: "2026-01-03",
		ValueDate: "2026-01-02", Purpose: "Beispiel Verwendungszweck", CounterpartName: "Beispiel GmbH",
		CategoryID: 501, Category: "Lebensmittel und Getränke", CategoryParentID: 500, IsRegular: true}
	if got.Items[0] != want {
		t.Errorf("Transaktion = %+v", got.Items[0])
	}
	if got.Items[1].Purpose != "" || got.Items[1].CounterpartName != "" || got.Items[1].CategoryID != 0 || !got.Items[1].IsTransfer {
		t.Errorf("Transaktion 1 = %+v", got.Items[1])
	}
}

func TestTransactionsNoDates(t *testing.T) {
	c, s := serve(t, "transactions.json")
	if _, err := c.Transactions(ctx, tok, TxQuery{Page: 3, PerPage: 10}); err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v7/transactions", enc("page", "3", "perPage", "10", "order[]", "bankBookingDate DESC", "include[]", "categories"))
}

func TestBookings(t *testing.T) {
	c, s := serve(t, "bookings.json")
	got, err := c.Bookings(ctx, tok, BookingQuery{DepotIDs: []int{1001}, Page: 1, PerPage: 20, From: "2026-01-01", To: "2026-02-01"})
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v2/bookings", enc("accountId[]", "1001", "page", "1", "perPage", "20",
		"minDate", "2026-01-01", "maxDate", "2026-02-01", "order[]", "bankBookingDate DESC"))
	if got.Page != 1 || got.PageCount != 1 || got.TotalCount != 2 || len(got.Items) != 2 {
		t.Fatalf("Seite = %+v", got)
	}
	want := Booking{ID: 1301, DepotID: 1001, Type: "buy", BankBookingDate: "2026-01-03", ValueDate: "2026-01-02",
		InvestmentName: "MSCI World ETF", ISIN: "XX0000000001", NumberOfLots: 2.5, SecurityPrice: 90.1, Amount: -226.75, Commission: 1.5}
	if got.Items[0] != want {
		t.Errorf("Buchung = %+v", got.Items[0])
	}
	if got.Items[1].InvestmentName != "" || got.Items[1].ISIN != "" || got.Items[1].Type != "sell" {
		t.Errorf("Buchung 1 = %+v", got.Items[1])
	}
}

func TestCashflow(t *testing.T) {
	c, s := serve(t, "cashflow.json")
	got, err := c.Cashflow(ctx, tok, []int{1002}, "2026-01-01", "2026-02-28")
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v1/cashFlowAnalytics/summary", enc("startDate", "2026-01-01", "endDate", "2026-02-28", "granularity", "month", "accountIds[]", "1002"))
	if len(got) != 2 || got[0] != (CashflowPeriod{Date: "2026-01-01", Income: 2000, Expenses: -1500.5, Savings: 499.5}) {
		t.Errorf("got = %+v", got)
	}
}

func TestBudget(t *testing.T) {
	c, s := serve(t, "budget.json")
	got, err := c.Budget(ctx, tok, "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v5/budgetBuckets/monthlyOverview", enc("month", "2026-01-01"))
	if got.StartDate != "2026-01-01" || got.EndDate != "2026-01-31" || got.Amount != 1000 || got.Spent != 250.5 || len(got.Buckets) != 1 {
		t.Fatalf("Budget = %+v", got)
	}
	if string(got.Buckets[0]) != `{"id":1401,"name":"Beispiel-Bucket","unknown":{"a":1}}` {
		t.Errorf("Bucket = %s", got.Buckets[0])
	}
}

func TestNullsAndUnknownFields(t *testing.T) {
	c, _ := serve(t, "emptyinvestments.json")
	got, err := c.Investments(ctx, tok, nil, 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 0 || got.TotalCount != 0 || got.CashBalance != 0 {
		t.Errorf("Seite = %+v", got)
	}
	// Fremde Struktur (fehlende Schlüssel) darf nicht paniken.
	c2, _ := serve(t, "sync.json")
	if _, err := c2.Accounts(ctx, tok); err != nil {
		t.Errorf("Accounts: %v", err)
	}
	if _, err := c2.Transactions(ctx, tok, TxQuery{}); err != nil {
		t.Errorf("Transactions: %v", err)
	}
	if _, err := c2.Bookings(ctx, tok, BookingQuery{}); err != nil {
		t.Errorf("Bookings: %v", err)
	}
	if _, err := c2.Budget(ctx, tok, "2026-01-01"); err != nil {
		t.Errorf("Budget: %v", err)
	}
}

func TestCategories(t *testing.T) {
	c, s := serve(t, "categories.json")
	got, err := c.Categories(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, "GET", "/v4/categories", "")
	if len(got) != 3 {
		t.Fatalf("%d Kategorien", len(got))
	}
	if got[500] != (Category{ID: 500, Name: "Lebenshaltung"}) {
		t.Errorf("500 = %+v", got[500])
	}
	if got[501] != (Category{ID: 501, Name: "Lebensmittel und Getränke", ParentID: 500}) {
		t.Errorf("501 = %+v", got[501])
	}
}
