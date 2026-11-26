package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
		"v1/cashFlowAnalytics/summary":     serve(fixture(t, "cashflow.json")),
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
	q := e.lastQuery("v1/cashFlowAnalytics/summary")
	if q.Get("startDate") != "2025-12-01" || q.Get("endDate") != "2026-11-30" {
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
