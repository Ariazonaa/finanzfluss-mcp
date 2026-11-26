package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/session"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var fixedNow = time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)

func fakeJWT(exp time.Time) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	return h + "." + p + ".sig"
}

type fakeAuth struct{ refreshErr error }

func (f *fakeAuth) tokens() api.Tokens {
	return api.Tokens{FF: fakeJWT(fixedNow.Add(time.Hour)), WAPI: fakeJWT(fixedNow.Add(time.Hour)),
		Refresh: "refresh-1", AutoSignOutAt: fixedNow.Add(24 * time.Hour)}
}
func (f *fakeAuth) Login(context.Context, string, string) (api.Tokens, error) { return f.tokens(), nil }
func (f *fakeAuth) Refresh(context.Context, string) (api.Tokens, error) {
	if f.refreshErr != nil {
		return api.Tokens{}, f.refreshErr
	}
	return f.tokens(), nil
}

type recorded struct {
	path  string
	query url.Values
	body  []byte
}

type env struct {
	cs   *mcp.ClientSession
	mu   sync.Mutex
	reqs []recorded
	h    map[string]http.HandlerFunc
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "api", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (e *env) last(suffix string) (recorded, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.reqs) - 1; i >= 0; i-- {
		if strings.HasSuffix(e.reqs[i].path, suffix) {
			return e.reqs[i], true
		}
	}
	return recorded{}, false
}

func (e *env) lastQuery(suffix string) url.Values {
	r, _ := e.last(suffix)
	return r.query
}

func (e *env) requestCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.reqs)
}

func newEnv(t *testing.T, auth *fakeAuth, h map[string]http.HandlerFunc) *env {
	t.Helper()
	e := &env{h: h}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		e.mu.Lock()
		e.reqs = append(e.reqs, recorded{r.URL.Path, r.URL.Query(), b})
		e.mu.Unlock()
		for suffix, fn := range e.h {
			if strings.HasSuffix(r.URL.Path, suffix) {
				fn(w, r)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	c := api.New(srv.URL, "test")
	st := creds.NewMemory()
	if err := st.SaveCredentials(creds.Credentials{Email: "a@example.org", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	m := session.New(auth, st, func() time.Time { return fixedNow })
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	Register(s, c, m, func() time.Time { return fixedNow })
	ct, st2 := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st2, nil); err != nil {
		t.Fatal(err)
	}
	cl := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil)
	cs, err := cl.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	e.cs = cs
	return e
}

func serve(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}
}

func (e *env) call(t *testing.T, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := e.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if !res.IsError {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
	}
	return res, out
}

func errText(res *mcp.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func defaultHandlers(t *testing.T) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"v4/accounts":                      serve(fixture(t, "accounts.json")),
		"v1/accounts/manualSyncRequired":   serve(fixture(t, "sync.json")),
		"v1/investments/gainersAndLosers":  serve(fixture(t, "movers.json")),
		"v1/performance":                   serve(fixture(t, "performance.json")),
		"v7/transactions":                  serve(fixture(t, "transactions.json")),
		"v2/bookings":                      serve(fixture(t, "bookings.json")),
		"v5/budgetBuckets/monthlyOverview": serve(fixture(t, "budget.json")),
		"v1/investments":                   serve(fixture(t, "investments.json")),
		"v4/categories":                    serve(fixture(t, "categories.json")),
	}
}

func TestToolsListed(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	res, err := e.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"list_accounts": true, "get_holdings": true, "get_gainers_losers": true,
		"get_performance": true, "list_transactions": true, "list_bookings": true, "get_cashflow": true, "get_budget": true}
	if len(res.Tools) != len(want) {
		t.Fatalf("%d Tools", len(res.Tools))
	}
	for _, tl := range res.Tools {
		if !want[tl.Name] {
			t.Errorf("unerwartet: %s", tl.Name)
		}
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s nicht ReadOnly", tl.Name)
		}
		if tl.Description == "" {
			t.Errorf("%s ohne Beschreibung", tl.Name)
		}
	}
}

func TestListAccountsHidesHidden(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	_, out := e.call(t, "list_accounts", nil)
	accs := out["accounts"].([]any)
	if len(accs) != 2 {
		t.Fatalf("accounts = %d", len(accs))
	}
	for _, a := range accs {
		if a.(map[string]any)["hidden"] == true {
			t.Fatal("verstecktes Konto enthalten")
		}
	}
	_, out = e.call(t, "list_accounts", map[string]any{"include_hidden": true})
	accs = out["accounts"].([]any)
	if len(accs) != 3 {
		t.Fatalf("accounts = %d", len(accs))
	}
	sums := out["balance_sum_by_currency"].(map[string]any)
	if sums["EUR"].(float64) != 1744.5 {
		t.Fatalf("sums = %v", sums)
	}
	for _, a := range accs {
		m := a.(map[string]any)
		if m["id"].(float64) == 1002 && m["manual_sync_required"] != true {
			t.Fatal("manual_sync_required fehlt")
		}
	}
}

func TestHoldingsMergesPages(t *testing.T) {
	h := defaultHandlers(t)
	h["v1/investments"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "1" {
			w.Write([]byte(`{"investments":[{"id":1,"accountId":1001,"name":"A","type":"22_etf","isin":"X1","currency":"EUR","numberOfLots":1,"currentMarketValue":100,"purchaseValue":90,"quote":{"last":100,"lastDateTime":"2026-01-01T00:00:00Z"}}],"paging":{"page":1,"pageCount":2,"totalCount":2},"cashBalance":7}`))
			return
		}
		w.Write([]byte(`{"investments":[{"id":2,"accountId":1001,"name":"B","type":"11_stock","isin":"X2","currency":"EUR","numberOfLots":2,"currentMarketValue":50.5,"purchaseValue":40}],"paging":{"page":2,"pageCount":2,"totalCount":2},"cashBalance":7}`))
	}
	e := newEnv(t, &fakeAuth{}, h)
	_, out := e.call(t, "get_holdings", nil)
	if n := len(out["holdings"].([]any)); n != 2 {
		t.Fatalf("holdings = %d", n)
	}
	if out["total_market_value"].(float64) != 150.5 {
		t.Fatalf("total = %v", out["total_market_value"])
	}
	if out["cash_balance"].(float64) != 7 {
		t.Fatalf("cash = %v", out["cash_balance"])
	}
	if got := e.lastQuery("v1/investments").Get("perPage"); got != "100" {
		t.Fatalf("perPage = %q", got)
	}
}

func perfJSON(n int) []byte {
	var sb strings.Builder
	sb.WriteString(`{"portfolioPerformanceResults":[{"twrorResults":[`)
	d := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"date":"%s","twror":%d,"currentMarketValue":%d,"purchaseValue":1000,"valuationGainAbs":%d,"cashBalance":0}`,
			d.AddDate(0, 0, i).Format("2006-01-02"), i, 1000+i, i)
	}
	sb.WriteString(`],"irrTotal":1}]}`)
	return []byte(sb.String())
}

func TestPerformanceDownsample(t *testing.T) {
	h := defaultHandlers(t)
	h["v1/performance"] = serve(perfJSON(366))
	e := newEnv(t, &fakeAuth{}, h)
	_, out := e.call(t, "get_performance", map[string]any{"max_points": 60})
	s := out["series"].([]any)
	if len(s) != 60 {
		t.Fatalf("series = %d", len(s))
	}
	first := s[0].(map[string]any)["date"]
	last := s[59].(map[string]any)["date"]
	if first != "2025-01-01" || last != "2026-01-01" {
		t.Fatalf("first=%v last=%v", first, last)
	}
	if out["start_value"].(float64) != 1000 || out["end_value"].(float64) != 1365 {
		t.Fatalf("start/end = %v/%v", out["start_value"], out["end_value"])
	}
	res, _ := e.call(t, "get_performance", map[string]any{"max_points": 1})
	if !res.IsError || !strings.Contains(errText(res), "max_points") {
		t.Fatalf("erwartet Fehler: %v", errText(res))
	}
}

func TestPerformanceRequestBody(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	e.call(t, "get_performance", nil)
	r, ok := e.last("v1/performance")
	if !ok {
		t.Fatal("kein Performance-Request")
	}
	var got struct {
		AccountIDs []int  `json:"accountIds"`
		StartDate  string `json:"startDate"`
		EndDate    string `json:"endDate"`
		Params     []struct {
			IncludeCash      bool `json:"includeCash"`
			IncludeDividends bool `json:"includeDividends"`
		} `json:"cashFlowAndPerformanceStatisticsParamsList"`
	}
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatalf("%v: %s", err, r.body)
	}
	if len(got.AccountIDs) != 2 || got.AccountIDs[0] != 1001 || got.AccountIDs[1] != 1003 {
		t.Fatalf("ids = %v", got.AccountIDs)
	}
	if got.StartDate != "2025-11-26" || got.EndDate != "2026-11-26" {
		t.Fatalf("dates = %s..%s", got.StartDate, got.EndDate)
	}
	if len(got.Params) != 1 || got.Params[0].IncludeCash || !got.Params[0].IncludeDividends {
		t.Fatalf("params = %+v", got.Params)
	}
}

func TestInvalidDate(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	for _, tool := range []string{"get_performance", "list_transactions", "list_bookings", "get_cashflow"} {
		res, _ := e.call(t, tool, map[string]any{"from": "26.11.2026"})
		if !res.IsError || !strings.Contains(errText(res), "Datum im Format JJJJ-MM-TT angeben") {
			t.Fatalf("%s: %v", tool, errText(res))
		}
	}
	res, _ := e.call(t, "get_gainers_losers", map[string]any{"mode": "foo"})
	if !res.IsError {
		t.Fatal("mode foo muss Fehler sein")
	}
	res, _ = e.call(t, "get_budget", map[string]any{"month": "11/2026"})
	if !res.IsError || !strings.Contains(errText(res), "Monat im Format JJJJ-MM angeben") {
		t.Fatalf("budget: %v", errText(res))
	}
	if n := e.requestCount(); n != 0 {
		t.Fatalf("%d API-Aufrufe", n)
	}
}

func TestPerPageCapped(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	e.call(t, "list_transactions", map[string]any{"per_page": 500})
	if got := e.lastQuery("v7/transactions").Get("perPage"); got != "100" {
		t.Fatalf("perPage = %q", got)
	}
	e.call(t, "list_bookings", map[string]any{"per_page": 0, "page": 0})
	q := e.lastQuery("v2/bookings")
	if q.Get("perPage") != "50" || q.Get("page") != "1" {
		t.Fatalf("q = %v", q)
	}
}

func TestOtherToolsSmoke(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	_, out := e.call(t, "get_gainers_losers", map[string]any{"mode": "gainers"})
	if out["movers"] == nil {
		t.Fatal("movers null")
	}
	_, out = e.call(t, "list_transactions", nil)
	if len(out["transactions"].([]any)) != 2 || out["total_sum"].(float64) != 87.66 {
		t.Fatalf("%v", out)
	}
	_, out = e.call(t, "list_bookings", nil)
	if out["bookings"] == nil {
		t.Fatal("bookings null")
	}
	if got := e.lastQuery("v2/bookings")["accountId[]"]; len(got) != 1 || got[0] != "1001" {
		t.Fatalf("depots = %v", got)
	}
	_, out = e.call(t, "get_cashflow", nil)
	if out["periods"] == nil {
		t.Fatal("periods null")
	}
	q := e.lastQuery("v7/transactions")
	if q.Get("minDate") != "2025-12-01" || q.Get("maxDate") != "2026-11-30" {
		t.Fatalf("q = %v", q)
	}
	_, out = e.call(t, "get_budget", nil)
	if out["buckets"] == nil {
		t.Fatal("buckets null")
	}
	if got := e.lastQuery("v5/budgetBuckets/monthlyOverview").Get("month"); got != "2026-11-01" {
		t.Fatalf("month = %q", got)
	}
}

func TestNoSecretsInToolError(t *testing.T) {
	h := defaultHandlers(t)
	h["v4/accounts"] = func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }
	e := newEnv(t, &fakeAuth{refreshErr: errors.New("Anfrage fehlgeschlagen: netzwerk")}, h)
	res, _ := e.call(t, "list_accounts", nil)
	if !res.IsError {
		t.Fatal("erwartet Tool-Fehler")
	}
	if txt := errText(res); txt == "" || strings.Contains(txt, "eyJ") {
		t.Fatalf("Text: %q", txt)
	}
}

func TestPerformanceDefaultFromRelativeToTo(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	e.call(t, "get_performance", map[string]any{"to": "2024-06-30"})
	r, ok := e.last("v1/performance")
	if !ok {
		t.Fatal("kein Performance-Request")
	}
	var got struct {
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
	}
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatal(err)
	}
	if got.StartDate != "2023-06-30" || got.EndDate != "2024-06-30" {
		t.Fatalf("dates = %s..%s", got.StartDate, got.EndDate)
	}
}

func TestNoDepotGivesEmptyBookings(t *testing.T) {
	h := defaultHandlers(t)
	h["v4/accounts"] = serve([]byte(`{"accounts":[{"id":1002,"type":"02_cash","isHidden":false,"name":"Giro","balance":1,"currency":"EUR"}]}`))
	e := newEnv(t, &fakeAuth{}, h)
	res, out := e.call(t, "list_bookings", nil)
	if res.IsError {
		t.Fatalf("Fehler: %s", errText(res))
	}
	b, ok := out["bookings"].([]any)
	if !ok || len(b) != 0 {
		t.Fatalf("bookings = %v", out["bookings"])
	}
	if _, called := e.last("v2/bookings"); called {
		t.Fatal("v2/bookings darf nicht aufgerufen werden")
	}
}

func TestTransactionsCategories(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	_, out := e.call(t, "list_transactions", nil)
	txs := out["transactions"].([]any)
	first, second := txs[0].(map[string]any), txs[1].(map[string]any)
	if first["category"] != "Lebensmittel und Getränke" || first["category_group"] != "Lebenshaltung" ||
		first["is_transfer"] != false || first["is_regular"] != true {
		t.Errorf("erster Umsatz = %v", first)
	}
	if second["category"] != "" || second["category_group"] != "" || second["is_transfer"] != true {
		t.Errorf("zweiter Umsatz = %v", second)
	}
	if e.lastQuery("v4/categories") == nil {
		t.Error("Kategorien nicht abgefragt")
	}
}

const cashCategories = `{"categories":[
{"id":600,"name":"Einnahmen","parentId":null},
{"id":601,"name":"Gehalt","parentId":600},
{"id":610,"name":"Lebenshaltung","parentId":null},
{"id":611,"name":"Lebensmittel & Getränke","parentId":610},
{"id":620,"name":"Sparen & Anlegen","parentId":null},
{"id":621,"name":"Wertpapieranlage","parentId":620},
{"id":622,"name":"Festgeld / Tagesgeld / Sparkonto","parentId":620},
{"id":630,"name":"Bank & Kredit","parentId":null},
{"id":631,"name":"Kontentransfer","parentId":630}
]}`

func cashTx(id int, date string, amount float64, transfer bool, cat string) string {
	c := "null"
	if cat != "" {
		c = cat
	}
	return fmt.Sprintf(`{"id":%d,"accountId":1002,"type":"debit","amount":%v,"valueDate":"%s","bookingDate":"%s","purpose":null,"counterpartName":null,"isRegular":false,"isInterAccountTransfer":%v,"category":%s}`,
		id, amount, date, date, transfer, c)
}

func cashPage(page, pageCount int, txs ...string) []byte {
	return []byte(fmt.Sprintf(`{"transactions":[%s],"paging":{"page":%d,"perPage":100,"pageCount":%d,"totalItemCount":%d},"meta":{"totalSum":0}}`,
		strings.Join(txs, ","), page, pageCount, len(txs)))
}

func cashEnv(t *testing.T, tx http.HandlerFunc) *env {
	h := defaultHandlers(t)
	h["v7/transactions"] = tx
	h["v4/categories"] = serve([]byte(cashCategories))
	return newEnv(t, &fakeAuth{}, h)
}

func periodsOf(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := out["periods"].([]any)
	if !ok {
		t.Fatalf("periods = %v", out["periods"])
	}
	res := make([]map[string]any, len(raw))
	for i, p := range raw {
		res[i] = p.(map[string]any)
	}
	return res
}

func TestCashflowFromTransactions(t *testing.T) {
	body := cashPage(1, 1,
		cashTx(1, "2026-01-05", 2000, false, `{"id":601,"name":"Gehalt","parentId":600}`),
		cashTx(2, "2026-01-10", -50, false, `{"id":611,"name":"Lebensmittel & Getränke","parentId":610}`),
		cashTx(3, "2026-01-15", -300, false, `{"id":621,"name":"Wertpapieranlage","parentId":620}`),
		cashTx(4, "2026-01-20", -41000, true, `{"id":631,"name":"Kontentransfer","parentId":630}`),
		cashTx(5, "2026-01-20", 41000, true, `{"id":631,"name":"Kontentransfer","parentId":630}`),
		cashTx(9, "2026-01-25", -500, true, `{"id":622,"name":"Festgeld / Tagesgeld / Sparkonto","parentId":620}`),
		cashTx(6, "2026-03-02", 100, false, `{"id":622,"name":"Festgeld / Tagesgeld / Sparkonto","parentId":620}`),
		cashTx(7, "2026-03-03", -20, false, ""),
		cashTx(8, "2026-05-01", -999, false, ""), // außerhalb der Monate
	)
	e := cashEnv(t, serve(body))
	res, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-01-01", "to": "2026-03-31"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	ps := periodsOf(t, out)
	if len(ps) != 3 || ps[0]["month"] != "2026-01" || ps[1]["month"] != "2026-02" || ps[2]["month"] != "2026-03" {
		t.Fatalf("periods = %v", ps)
	}
	want := []map[string]float64{
		{"income": 2000, "expenses": -50, "invested": 300, "savings": 1950, "transfers_excluded": 41500},
		{"income": 0, "expenses": 0, "invested": 0, "savings": 0, "transfers_excluded": 0},
		{"income": 0, "expenses": -20, "invested": -100, "savings": -20, "transfers_excluded": 0},
	}
	for i, w := range want {
		for k, v := range w {
			if ps[i][k] != v {
				t.Errorf("%s %s = %v, erwartet %v", ps[i]["month"], k, ps[i][k], v)
			}
		}
	}
	for k, v := range map[string]float64{"total_income": 2000, "total_expenses": -70, "total_invested": 200,
		"total_savings": 1930, "total_transfers_excluded": 41500} {
		if out[k] != v {
			t.Errorf("%s = %v, erwartet %v", k, out[k], v)
		}
	}
	q := e.lastQuery("v7/transactions")
	if q.Get("minDate") != "2026-01-01" || q.Get("maxDate") != "2026-03-31" || q.Get("perPage") != "100" {
		t.Errorf("q = %v", q)
	}
}

func TestCashflowPaging(t *testing.T) {
	var mu sync.Mutex
	var pages []string
	e := cashEnv(t, func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("page")
		mu.Lock()
		pages = append(pages, p)
		mu.Unlock()
		n := 1
		if p == "2" {
			n = 2
		}
		serve(cashPage(n, 2, cashTx(10+n, "2026-02-10", -10, false, ""))).ServeHTTP(w, r)
	})
	res, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-02-01", "to": "2026-02-28"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	if out["total_expenses"] != -20.0 {
		t.Errorf("total_expenses = %v", out["total_expenses"])
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Errorf("Seiten = %v", pages)
	}
}

func TestCashflowTooManyPages(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	e := cashEnv(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		serve(cashPage(1, 51, cashTx(1, "2026-02-10", -10, false, ""))).ServeHTTP(w, r)
	})
	res, _ := e.call(t, "get_cashflow", map[string]any{"from": "2026-02-01", "to": "2026-02-28"})
	if !res.IsError || !strings.Contains(errText(res), "mehr als 5000 Umsätze") {
		t.Fatalf("res = %v", errText(res))
	}
	if calls > 1 {
		t.Errorf("%d Abrufe", calls)
	}
}

func TestCashflowToBeforeFrom(t *testing.T) {
	e := cashEnv(t, serve(cashPage(1, 1)))
	res, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-03-01", "to": "2026-01-31"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	if ps, ok := out["periods"].([]any); !ok || len(ps) != 0 {
		t.Errorf("periods = %v", out["periods"])
	}
	if out["total_income"] != 0.0 {
		t.Errorf("total_income = %v", out["total_income"])
	}
	if _, ok := e.last("v7/transactions"); ok {
		t.Error("Umsätze abgerufen")
	}
}

func TestCashflowNoAccounts(t *testing.T) {
	h := defaultHandlers(t)
	h["v4/accounts"] = serve([]byte(`{"accounts":[]}`))
	e := newEnv(t, &fakeAuth{}, h)
	res, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-01-01", "to": "2026-02-28"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	if ps := periodsOf(t, out); len(ps) != 2 || ps[1]["month"] != "2026-02" || ps[0]["income"] != 0.0 {
		t.Errorf("periods = %v", ps)
	}
}

func TestCashflowDedupAcrossPages(t *testing.T) {
	e := cashEnv(t, func(w http.ResponseWriter, r *http.Request) {
		n := 1
		if r.URL.Query().Get("page") == "2" {
			n = 2
		}
		serve(cashPage(n, 2, cashTx(77, "2026-02-10", -10, false, ""), cashTx(80+n, "2026-02-11", -1, false, ""))).ServeHTTP(w, r)
	})
	_, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-02-01", "to": "2026-02-28"})
	if out["total_expenses"] != -12.0 {
		t.Errorf("total_expenses = %v", out["total_expenses"])
	}
}

func TestCashflowNoNegativeZero(t *testing.T) {
	e := cashEnv(t, serve(cashPage(1, 1,
		cashTx(1, "2026-02-01", 0.3, false, ""), cashTx(2, "2026-02-02", -0.1, false, ""), cashTx(3, "2026-02-03", -0.2, false, ""))))
	_, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-02-01", "to": "2026-02-28"})
	b, _ := json.Marshal(out["periods"])
	if strings.Contains(string(b), "-0,") || strings.Contains(string(b), "-0}") || math.Signbit(out["total_savings"].(float64)) {
		t.Errorf("negatives Null: %s", b)
	}
	if math.Signbit(round2(-1e-17)) {
		t.Error("round2(-1e-17) negativ")
	}
}
