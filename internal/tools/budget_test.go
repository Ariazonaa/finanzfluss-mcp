package tools

import (
	"fmt"
	"testing"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
)

func ptx(id, acc int, date string, amount float64) api.Transaction {
	return api.Transaction{ID: id, AccountID: acc, BookingDate: date, Amount: amount}
}

var pairCats = map[int]api.Category{
	10: {ID: 10, Name: "Sparen & Anlegen"},
	11: {ID: 11, Name: "Wertpapieranlage", ParentID: 10},
}

func TestMatchAcrossMonthBoundary(t *testing.T) {
	txs := []api.Transaction{ptx(1, 1, "2026-01-31", -1000), ptx(2, 2, "2026-02-01", 1000)}
	if m := matchTransfers(txs); !m[1] || !m[2] {
		t.Fatalf("m = %v", m)
	}
	out := buildCashflow([]string{"2026-01", "2026-02"}, txs, nil, "", "")
	if out.Periods[0].TransfersExcluded != 1000 || out.Periods[0].Expenses != 0 || out.Periods[1].Income != 0 {
		t.Errorf("out = %+v", out)
	}
}

func TestMatchWithMarkedSide(t *testing.T) {
	a := ptx(1, 1, "2026-03-10", -900)
	a.IsTransfer = true
	out := buildCashflow([]string{"2026-03"}, []api.Transaction{a, ptx(2, 2, "2026-03-10", 900)}, nil, "", "")
	p := out.Periods[0]
	if p.Income != 0 || p.Expenses != 0 || p.TransfersExcluded != 900 {
		t.Errorf("p = %+v", p)
	}
}

func TestSavingsPlanChain(t *testing.T) {
	giro := ptx(1, 1, "2026-03-05", -250)
	giro.Category, giro.CategoryParentID = "Sparen & Anlegen", 0
	inv := ptx(3, 2, "2026-03-06", -250)
	inv.CategoryID, inv.CategoryParentID = 11, 10
	out := buildCashflow([]string{"2026-03"}, []api.Transaction{giro, ptx(2, 2, "2026-03-05", 250), inv}, pairCats, "", "")
	p := out.Periods[0]
	if p.Invested != 250 || p.Expenses != 0 || p.Income != 0 || p.TransfersExcluded != 250 {
		t.Errorf("p = %+v", p)
	}
}

func TestNoMatchSameAccount(t *testing.T) {
	out := buildCashflow([]string{"2026-03"}, []api.Transaction{ptx(1, 1, "2026-03-05", -50), ptx(2, 1, "2026-03-05", 50)}, nil, "", "")
	if p := out.Periods[0]; p.Expenses != -50 || p.Income != 50 {
		t.Errorf("p = %+v", p)
	}
}

func TestNoMatchTwoOutflows(t *testing.T) {
	if m := matchTransfers([]api.Transaction{ptx(1, 1, "2026-03-05", -50), ptx(2, 2, "2026-03-05", -50)}); len(m) != 0 {
		t.Errorf("m = %v", m)
	}
}

func TestMatchPrefersClosest(t *testing.T) {
	txs := []api.Transaction{ptx(1, 1, "2026-03-10", -400), ptx(2, 3, "2026-03-12", -400), ptx(3, 2, "2026-03-12", 400)}
	m := matchTransfers(txs)
	if m[1] || !m[2] || !m[3] {
		t.Fatalf("m = %v", m)
	}
	out := buildCashflow([]string{"2026-03"}, txs, nil, "", "")
	if p := out.Periods[0]; p.Expenses != -400 || p.TransfersExcluded != 400 {
		t.Errorf("p = %+v", p)
	}
}

func TestMatchTolerance(t *testing.T) {
	if m := matchTransfers([]api.Transaction{ptx(1, 1, "2026-03-10", -100.00), ptx(2, 2, "2026-03-10", 100.01)}); !m[1] || !m[2] {
		t.Errorf("0,01 sollte paaren: %v", m)
	}
	if m := matchTransfers([]api.Transaction{ptx(1, 1, "2026-03-10", -100.00), ptx(2, 2, "2026-03-10", 100.02)}); len(m) != 0 {
		t.Errorf("0,02 sollte nicht paaren: %v", m)
	}
}

func TestMatchMaxThreeDays(t *testing.T) {
	if m := matchTransfers([]api.Transaction{ptx(1, 1, "2026-03-10", -70), ptx(2, 2, "2026-03-13", 70)}); !m[1] || !m[2] {
		t.Errorf("3 Tage sollten paaren: %v", m)
	}
	if m := matchTransfers([]api.Transaction{ptx(1, 1, "2026-03-10", -70), ptx(2, 2, "2026-03-14", 70)}); len(m) != 0 {
		t.Errorf("4 Tage sollten nicht paaren: %v", m)
	}
}

func TestMatchDeterministicTieBreak(t *testing.T) {
	// zwei gleich gute Ausgänge für einen Eingang: kleinere Ausgang-ID gewinnt
	m := matchTransfers([]api.Transaction{ptx(5, 1, "2026-03-10", -80), ptx(4, 3, "2026-03-10", -80), ptx(9, 2, "2026-03-10", 80)})
	if !m[4] || m[5] || !m[9] {
		t.Errorf("m = %v", m)
	}
}

func TestCashflowFetchBufferAndBoundaryPair(t *testing.T) {
	out1 := fmt.Sprintf(`{"id":1,"accountId":1001,"type":"debit","amount":-1000,"valueDate":"%[1]s","bookingDate":"%[1]s","isRegular":false,"isInterAccountTransfer":false,"category":null}`, "2025-12-31")
	in2 := fmt.Sprintf(`{"id":2,"accountId":1002,"type":"debit","amount":1000,"valueDate":"%[1]s","bookingDate":"%[1]s","isRegular":false,"isInterAccountTransfer":false,"category":null}`, "2026-01-01")
	e := cashEnv(t, serve(cashPage(1, 1, out1, in2)))
	res, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-01-01", "to": "2026-01-31"})
	if res.IsError {
		t.Fatal(errText(res))
	}
	if out["total_income"] != 0.0 || out["total_transfers_excluded"] != 0.0 {
		t.Errorf("out = %v", out)
	}
	q := e.lastQuery("v7/transactions")
	if q.Get("minDate") != "2025-12-29" || q.Get("maxDate") != "2026-02-03" {
		t.Errorf("q = %v", q)
	}
}

func TestCashflowOtherAccountNotQueried(t *testing.T) {
	e := cashEnv(t, serve(cashPage(1, 1, cashTx(1, "2026-03-05", -500, false, ""))))
	_, out := e.call(t, "get_cashflow", map[string]any{"from": "2026-03-01", "to": "2026-03-31", "account_ids": []int{1002}})
	if out["total_expenses"] != -500.0 || out["total_transfers_excluded"] != 0.0 {
		t.Errorf("out = %v", out)
	}
	if got := e.lastQuery("v7/transactions")["accountId[]"]; len(got) != 1 || got[0] != "1002" {
		t.Errorf("accountId[] = %v", got)
	}
}

func TestMatchBadBookingDates(t *testing.T) {
	txs := []api.Transaction{
		ptx(1, 1, "", -60), ptx(2, 2, "2026-03-1", 60), ptx(3, 2, "garbage-xx", 60),
		ptx(4, 1, "2026-03-10T00:00:00Z", -70), ptx(5, 2, "2026-03-10", 70),
	}
	m := matchTransfers(txs)
	if m[1] || m[2] || m[3] || !m[4] || !m[5] {
		t.Errorf("m = %v", m)
	}
	buildCashflow([]string{"2026-03"}, txs, nil, "", "")
}

func TestCashflowOnlyAggregatesWithinRange(t *testing.T) {
	txs := []api.Transaction{ptx(1, 1, "2026-03-13", -40), ptx(2, 1, "2026-03-16", -30), ptx(3, 1, "2026-03-31", -20), ptx(4, 1, "2026-04-01", -10)}
	out := buildCashflow([]string{"2026-03"}, txs, nil, "2026-03-15", "2026-03-31")
	if p := out.Periods[0]; p.Expenses != -50 {
		t.Errorf("p = %+v", p)
	}
}

func TestMatchPrefersBothMarked(t *testing.T) {
	a := ptx(5, 1, "2026-03-10", -900)
	a.IsTransfer = true
	b := ptx(6, 2, "2026-03-10", 900)
	b.IsTransfer = true
	c := ptx(2, 3, "2026-03-10", 900)
	txs := []api.Transaction{a, b, c}
	if m := matchTransfers(txs); !m[5] || !m[6] || m[2] {
		t.Fatalf("m = %v", m)
	}
	p := buildCashflow([]string{"2026-03"}, txs, nil, "", "").Periods[0]
	if p.Income != 900 || p.TransfersExcluded != 900 {
		t.Errorf("p = %+v", p)
	}
}
