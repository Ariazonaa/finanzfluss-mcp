package tools

import (
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
}

// twoCashPages liefert zwei Seiten mit je einer Ausgabe von 10; Seite 2 geht an second.
func twoCashPages(second http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			second(w, r)
			return
		}
		serve(cashPage(1, 2, cashTx(1, "2026-02-10", -10, false, ""))).ServeHTTP(w, r)
	}
}

var february = map[string]any{"from": "2026-02-01", "to": "2026-02-28"}

// Eine fehlende Seite muss ein Fehler sein, keine zu kleine Summe.
func TestCashflowFailsWhenPageFails(t *testing.T) {
	e := cashEnv(t, twoCashPages(status(http.StatusBadGateway)))
	res, _ := e.call(t, "get_cashflow", february)
	if !res.IsError || !strings.Contains(errText(res), "HTTP 502") {
		t.Fatalf("IsError=%v Text=%q", res.IsError, errText(res))
	}
}

// Läuft die Sitzung mitten im Blättern ab, beginnt der Abruf von vorn, ohne
// die erste Seite doppelt zu zählen.
func TestCashflowRestartsAfterAuthErrorOnLaterPage(t *testing.T) {
	var second atomic.Int32
	e := cashEnv(t, twoCashPages(func(w http.ResponseWriter, r *http.Request) {
		if second.Add(1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		serve(cashPage(2, 2, cashTx(2, "2026-02-11", -10, false, ""))).ServeHTTP(w, r)
	}))
	res, out := e.call(t, "get_cashflow", february)
	if res.IsError {
		t.Fatal(errText(res))
	}
	if out["total_expenses"] != -20.0 {
		t.Errorf("total_expenses = %v", out["total_expenses"])
	}
}

// Ohne Kategorien ließe sich „Sparen & Anlegen“ nicht von Ausgaben trennen.
func TestCashflowFailsWithoutCategories(t *testing.T) {
	e := cashEnv(t, serve(cashPage(1, 1, cashTx(1, "2026-02-10", -300, false, `{"id":621,"name":"Wertpapieranlage","parentId":620}`))))
	e.h["v4/categories"] = status(http.StatusInternalServerError)
	if res, _ := e.call(t, "get_cashflow", february); !res.IsError || !strings.Contains(errText(res), "HTTP 500") {
		t.Fatalf("IsError=%v Text=%q", res.IsError, errText(res))
	}
}

func TestHoldingsRestartAndFailure(t *testing.T) {
	var second atomic.Int32
	code := http.StatusUnauthorized
	h := defaultHandlers(t)
	h["v1/investments"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			if second.Add(1) == 1 {
				w.WriteHeader(code)
				return
			}
			w.Write([]byte(`{"investments":[{"id":2,"name":"B","currentMarketValue":50}],"paging":{"page":2,"pageCount":2},"cashBalance":7}`))
			return
		}
		w.Write([]byte(`{"investments":[{"id":1,"name":"A","currentMarketValue":100}],"paging":{"page":1,"pageCount":2},"cashBalance":7}`))
	}
	e := newEnv(t, &fakeAuth{}, h)
	res, out := e.call(t, "get_holdings", nil)
	if res.IsError {
		t.Fatal(errText(res))
	}
	if out["total_market_value"] != 150.0 || len(out["holdings"].([]any)) != 2 {
		t.Errorf("nach 401 auf Seite 2: %v", out)
	}
	second.Store(0)
	code = http.StatusServiceUnavailable
	if res, _ := e.call(t, "get_holdings", nil); !res.IsError || !strings.Contains(errText(res), "HTTP 503") {
		t.Errorf("IsError=%v Text=%q", res.IsError, errText(res))
	}
}

func TestAccountSumsStaySeparatePerCurrency(t *testing.T) {
	h := defaultHandlers(t)
	h["v4/accounts"] = serve([]byte(`{"accounts":[
{"id":1,"type":"02_cash","name":"A","balance":0.1,"currency":"EUR"},
{"id":2,"type":"02_cash","name":"B","balance":0.2,"currency":"EUR"},
{"id":3,"type":"02_cash","name":"C","balance":100,"currency":"USD"},
{"id":4,"type":"02_cash","name":"D","balance":null,"currency":"USD"},
{"id":5,"type":"02_cash","name":"E","balance":999,"currency":"EUR","isHidden":true}]}`))
	e := newEnv(t, &fakeAuth{}, h)
	_, out := e.call(t, "list_accounts", nil)
	if got, want := out["balance_sum_by_currency"], (map[string]any{"EUR": 0.3, "USD": 100.0}); !reflect.DeepEqual(got, want) {
		t.Errorf("Summen = %v, erwartet %v", got, want)
	}
}

func TestInvalidInputWithoutAPICall(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_cashflow", map[string]any{"from": "2026-02-30"}},
		{"get_cashflow", map[string]any{"to": "2026-1-5"}},
		{"list_transactions", map[string]any{"to": "2026-02-29"}},
		{"list_transactions", map[string]any{"from": "2026-01-01T00:00:00Z"}},
		{"list_transactions", map[string]any{"account_ids": []string{"1&x=1"}}},
		{"list_transactions", map[string]any{"account_id": 1}}, // Tippfehler darf den Filter nicht still weglassen
		{"list_bookings", map[string]any{"account_ids": []int{1}}},
		{"get_gainers_losers", map[string]any{}},
		{"get_performance", map[string]any{"max_points": 367}},
		{"get_performance", map[string]any{"max_points": -1}},
		{"get_budget", map[string]any{"month": "2026-13"}},
		{"get_budget", map[string]any{"month": "2026-01-01"}},
	} {
		if res, _ := e.call(t, tc.tool, tc.args); !res.IsError {
			t.Errorf("%s %v: kein Fehler", tc.tool, tc.args)
		}
	}
	if n := e.requestCount(); n != 0 {
		t.Errorf("%d API-Aufrufe", n)
	}
}

func TestFiltersArePassedOn(t *testing.T) {
	e := newEnv(t, &fakeAuth{}, defaultHandlers(t))
	e.call(t, "list_transactions", map[string]any{"account_ids": []int{7, 8}, "from": "2024-02-29", "to": "2024-03-01", "page": 3, "per_page": 20})
	e.call(t, "list_bookings", map[string]any{"depot_ids": []int{7, 8}, "from": "2024-02-29", "to": "2024-03-01", "page": 3, "per_page": 20})
	for _, path := range []string{"v7/transactions", "v2/bookings"} {
		q := e.lastQuery(path)
		if !reflect.DeepEqual(q["accountId[]"], []string{"7", "8"}) || q.Get("minDate") != "2024-02-29" ||
			q.Get("maxDate") != "2024-03-01" || q.Get("page") != "3" || q.Get("perPage") != "20" {
			t.Errorf("%s: %v", path, q)
		}
	}
	if _, called := e.last("v4/accounts"); called {
		t.Error("Kontenliste trotz angegebener IDs abgerufen")
	}
}

// „Heute“ ist der lokale Kalendertag, auch wenn in UTC noch der alte Monat läuft.
func TestTodayUsesLocalDay(t *testing.T) {
	prev := time.Local
	time.Local = time.FixedZone("MEZ", 3600)
	defer func() { time.Local = prev }()
	d := &deps{now: func() time.Time { return time.Date(2025, 12, 31, 23, 30, 0, 0, time.UTC) }}
	if got := d.today().Format(dateLayout); got != "2026-01-01" {
		t.Errorf("today = %s", got)
	}
}

func TestMonthsBetweenBorders(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     []string
	}{
		{"2025-12-31", "2026-01-01", []string{"2025-12", "2026-01"}},
		{"2024-01-31", "2024-03-01", []string{"2024-01", "2024-02", "2024-03"}},
		{"2024-02-29", "2024-02-29", []string{"2024-02"}},
	} {
		if got := monthsBetween(tc.from, tc.to); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s..%s = %v", tc.from, tc.to, got)
		}
	}
}

// Nur `to` gesetzt: Der Zeitraum endet dort und umfasst die 12 Monate davor.
func TestCashflowDefaultFromRelativeToTo(t *testing.T) {
	e := cashEnv(t, serve(cashPage(1, 1, cashTx(1, "2024-06-10", 100, false, ""))))
	res, out := e.call(t, "get_cashflow", map[string]any{"to": "2024-06-30"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	p := periodsOf(t, out)
	if len(p) != 12 || p[0]["month"] != "2023-07" || p[11]["month"] != "2024-06" {
		t.Fatalf("Zeitraum falsch: %v", p)
	}
	if out["total_income"] != 100.0 {
		t.Fatalf("total_income = %v", out["total_income"])
	}
}
