package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
)

func idParam(q url.Values, name string, ids []int) {
	if len(ids) == 0 {
		return
	}
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.Itoa(id)
	}
	ArrayParam(q, name, s...)
}

func pageParams(q url.Values, page, perPage int) {
	q.Set("page", strconv.Itoa(page))
	q.Set("perPage", strconv.Itoa(perPage))
}

func dateParams(q url.Values, from, to string) {
	if from != "" {
		q.Set("minDate", from)
	}
	if to != "" {
		q.Set("maxDate", to)
	}
}

// Accounts liefert alle Konten und Depots.
func (c *Client) Accounts(ctx context.Context, t Tokens) ([]Account, error) {
	var raw struct {
		Accounts []struct {
			ID           int     `json:"id"`
			Type         string  `json:"type"`
			Name         string  `json:"name"`
			Balance      float64 `json:"balance"`
			Currency     string  `json:"currency"`
			BankName     string  `json:"bankName"`
			IsHidden     bool    `json:"isHidden"`
			LastSyncDate string  `json:"lastSyncDate"`
			Status       *struct {
				Status string `json:"status"`
			} `json:"bankConnectionStatus"`
		} `json:"accounts"`
	}
	if err := c.getJSON(ctx, t, "v4/accounts", nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Account, 0, len(raw.Accounts))
	for _, a := range raw.Accounts {
		acc := Account{ID: a.ID, Type: a.Type, Name: a.Name, Balance: a.Balance, Currency: a.Currency,
			BankName: a.BankName, IsHidden: a.IsHidden, LastSyncDate: a.LastSyncDate}
		if a.Status != nil {
			acc.ConnectionStatus = a.Status.Status
		}
		out = append(out, acc)
	}
	return out, nil
}

// SyncStatus liefert je Konto, ob eine manuelle Synchronisierung nötig ist.
func (c *Client) SyncStatus(ctx context.Context, t Tokens, ids []int) (map[int]bool, error) {
	q := url.Values{}
	idParam(q, "accountId", ids)
	var raw struct {
		SyncStatuses []struct {
			AccountID          int  `json:"accountId"`
			ManualSyncRequired bool `json:"manualSyncRequired"`
		} `json:"syncStatuses"`
	}
	if err := c.getJSON(ctx, t, "v1/accounts/manualSyncRequired", q, &raw); err != nil {
		return nil, err
	}
	out := make(map[int]bool, len(raw.SyncStatuses))
	for _, s := range raw.SyncStatuses {
		out[s.AccountID] = s.ManualSyncRequired
	}
	return out, nil
}

// Investments liefert die aktuellen Depotpositionen (ohne historische).
func (c *Client) Investments(ctx context.Context, t Tokens, accountIDs []int, page, perPage int) (InvestmentsPage, error) {
	q := url.Values{}
	idParam(q, "accountId", accountIDs)
	pageParams(q, page, perPage)
	q.Set("includeHistoric", "false")
	var raw struct {
		Investments []struct {
			ID                          int     `json:"id"`
			Name                        string  `json:"name"`
			ISIN                        string  `json:"isin"`
			WKN                         string  `json:"wkn"`
			Type                        string  `json:"type"`
			AccountID                   int     `json:"accountId"`
			Currency                    string  `json:"currency"`
			NumberOfLots                float64 `json:"numberOfLots"`
			PurchaseValue               float64 `json:"purchaseValue"`
			CurrentMarketValue          float64 `json:"currentMarketValue"`
			ReturnOnInvestment          float64 `json:"returnOnInvestment"`
			ReturnOnInvestmentInPercent float64 `json:"returnOnInvestmentInPercent"`
			ReceivedTotalDividend       float64 `json:"receivedTotalDividend"`
			Quote                       *struct {
				Last         float64 `json:"last"`
				LastDateTime string  `json:"lastDateTime"`
			} `json:"quote"`
			Account *struct {
				Name string `json:"name"`
			} `json:"account"`
		} `json:"investments"`
		Paging struct {
			Page       int `json:"page"`
			PageCount  int `json:"pageCount"`
			TotalCount int `json:"totalCount"`
		} `json:"paging"`
		CashBalance float64 `json:"cashBalance"`
	}
	if err := c.getJSON(ctx, t, "v1/investments", q, &raw); err != nil {
		return InvestmentsPage{}, err
	}
	out := InvestmentsPage{Items: make([]Investment, 0, len(raw.Investments)), Page: raw.Paging.Page,
		PageCount: raw.Paging.PageCount, TotalCount: raw.Paging.TotalCount, CashBalance: raw.CashBalance}
	for _, i := range raw.Investments {
		inv := Investment{ID: i.ID, Name: i.Name, ISIN: i.ISIN, WKN: i.WKN, Type: i.Type, AccountID: i.AccountID,
			Currency: i.Currency, NumberOfLots: i.NumberOfLots, PurchaseValue: i.PurchaseValue,
			CurrentMarketValue: i.CurrentMarketValue, ReturnOnInvestment: i.ReturnOnInvestment,
			ReturnOnInvestmentInPercent: i.ReturnOnInvestmentInPercent, ReceivedTotalDividend: i.ReceivedTotalDividend}
		if i.Quote != nil {
			inv.QuoteLast, inv.QuoteDateTime = i.Quote.Last, i.Quote.LastDateTime
		}
		if i.Account != nil {
			inv.AccountName = i.Account.Name
		}
		out.Items = append(out.Items, inv)
	}
	return out, nil
}

// Movers liefert Gewinner ("gainers") oder Verlierer ("losers").
func (c *Client) Movers(ctx context.Context, t Tokens, mode string, accountIDs []int) ([]Mover, error) {
	if mode != "gainers" && mode != "losers" {
		return nil, errors.New("Modus muss \"gainers\" oder \"losers\" sein")
	}
	q := url.Values{}
	q.Set("mode", mode)
	idParam(q, "accountId", accountIDs)
	var raw struct {
		Investments []struct {
			Name  string `json:"name"`
			ISIN  string `json:"isin"`
			Type  string `json:"type"`
			Quote *struct {
				LastEUR          float64 `json:"lastEUR"`
				ChangeAbsEUR     float64 `json:"changeAbsEUR"`
				ChangePercentAbs float64 `json:"changePercentAbs"`
			} `json:"quote"`
		} `json:"investments"`
	}
	if err := c.getJSON(ctx, t, "v1/investments/gainersAndLosers", q, &raw); err != nil {
		return nil, err
	}
	out := make([]Mover, 0, len(raw.Investments))
	for _, i := range raw.Investments {
		m := Mover{Name: i.Name, ISIN: i.ISIN, Type: i.Type}
		if i.Quote != nil {
			m.LastEUR, m.ChangeAbsEUR, m.ChangePercent = i.Quote.LastEUR, i.Quote.ChangeAbsEUR, i.Quote.ChangePercentAbs
		}
		out = append(out, m)
	}
	return out, nil
}

// Performance berechnet die Wertentwicklung für die angegebenen Konten.
func (c *Client) Performance(ctx context.Context, t Tokens, req PerformanceRequest) (PerformanceResult, error) {
	type statParams struct {
		IncludeCash      bool `json:"includeCash"`
		IncludeDividends bool `json:"includeDividends"`
	}
	ids := req.AccountIDs
	if ids == nil {
		ids = []int{}
	}
	body := struct {
		AccountIDs []int        `json:"accountIds"`
		StartDate  string       `json:"startDate"`
		EndDate    string       `json:"endDate"`
		Interval   string       `json:"interval"`
		Params     []statParams `json:"cashFlowAndPerformanceStatisticsParamsList"`
	}{ids, req.From, req.To, "day", []statParams{{req.IncludeCash, req.IncludeDividends}}}
	q := url.Values{}
	q.Set("ignoreFirstLevelCache", "true")
	var raw struct {
		Results []struct {
			Points []struct {
				Date               string  `json:"date"`
				TWROR              float64 `json:"twror"`
				CurrentMarketValue float64 `json:"currentMarketValue"`
				PurchaseValue      float64 `json:"purchaseValue"`
				ValuationGainAbs   float64 `json:"valuationGainAbs"`
				CashBalance        float64 `json:"cashBalance"`
			} `json:"twrorResults"`
			IRRTotal   float64 `json:"irrTotal"`
			Statistics *struct {
				NetDividendGain float64 `json:"netDividendGain"`
				NetInterestGain float64 `json:"netInterestGain"`
				NetTradingGain  float64 `json:"netTradingGain"`
			} `json:"aggregatedGainLossStatistics"`
		} `json:"portfolioPerformanceResults"`
	}
	if err := c.postJSON(ctx, t, "v1/performance", q, body, &raw); err != nil {
		return PerformanceResult{}, err
	}
	if len(raw.Results) == 0 {
		return PerformanceResult{}, nil
	}
	r := raw.Results[0]
	out := PerformanceResult{Points: make([]PerfPoint, 0, len(r.Points)), IRRTotal: r.IRRTotal}
	for _, p := range r.Points {
		out.Points = append(out.Points, PerfPoint{Date: p.Date, TWROR: p.TWROR, CurrentMarketValue: p.CurrentMarketValue,
			PurchaseValue: p.PurchaseValue, ValuationGainAbs: p.ValuationGainAbs, CashBalance: p.CashBalance})
	}
	if r.Statistics != nil {
		out.NetDividendGain, out.NetInterestGain, out.NetTradingGain =
			r.Statistics.NetDividendGain, r.Statistics.NetInterestGain, r.Statistics.NetTradingGain
	}
	return out, nil
}

// Transactions liefert Kontoumsätze, neueste zuerst.
func (c *Client) Transactions(ctx context.Context, t Tokens, tq TxQuery) (TransactionsPage, error) {
	q := url.Values{}
	idParam(q, "accountId", tq.AccountIDs)
	pageParams(q, tq.Page, tq.PerPage)
	dateParams(q, tq.From, tq.To)
	ArrayParam(q, "order", "bankBookingDate DESC")
	ArrayParam(q, "include", "categories")
	var raw struct {
		Transactions []struct {
			ID              int     `json:"id"`
			AccountID       int     `json:"accountId"`
			Type            string  `json:"type"`
			Amount          float64 `json:"amount"`
			BookingDate     string  `json:"bookingDate"`
			ValueDate       string  `json:"valueDate"`
			Purpose         string  `json:"purpose"`
			CounterpartName string  `json:"counterpartName"`
			IsTransfer      bool    `json:"isInterAccountTransfer"`
			IsRegular       bool    `json:"isRegular"`
			Category        *struct {
				ID       int    `json:"id"`
				Name     string `json:"name"`
				ParentID int    `json:"parentId"`
			} `json:"category"`
		} `json:"transactions"`
		Paging struct {
			Page       int `json:"page"`
			PageCount  int `json:"pageCount"`
			TotalCount int `json:"totalItemCount"`
		} `json:"paging"`
		Meta struct {
			TotalSum float64 `json:"totalSum"`
		} `json:"meta"`
	}
	if err := c.getJSON(ctx, t, "v7/transactions", q, &raw); err != nil {
		return TransactionsPage{}, err
	}
	out := TransactionsPage{Items: make([]Transaction, 0, len(raw.Transactions)), Page: raw.Paging.Page,
		PageCount: raw.Paging.PageCount, TotalCount: raw.Paging.TotalCount, TotalSum: raw.Meta.TotalSum}
	for _, x := range raw.Transactions {
		tx := Transaction{ID: x.ID, AccountID: x.AccountID, Type: x.Type, Amount: x.Amount,
			BookingDate: x.BookingDate, ValueDate: x.ValueDate, Purpose: x.Purpose, CounterpartName: x.CounterpartName,
			IsTransfer: x.IsTransfer, IsRegular: x.IsRegular}
		if x.Category != nil {
			tx.CategoryID, tx.Category, tx.CategoryParentID = x.Category.ID, x.Category.Name, x.Category.ParentID
		}
		out.Items = append(out.Items, tx)
	}
	return out, nil
}

// Categories liefert alle Umsatzkategorien, nach ID.
func (c *Client) Categories(ctx context.Context, t Tokens) (map[int]Category, error) {
	var raw struct {
		Categories []struct {
			ID       int    `json:"id"`
			Name     string `json:"name"`
			ParentID int    `json:"parentId"`
		} `json:"categories"`
	}
	if err := c.getJSON(ctx, t, "v4/categories", nil, &raw); err != nil {
		return nil, err
	}
	out := make(map[int]Category, len(raw.Categories))
	for _, x := range raw.Categories {
		out[x.ID] = Category{ID: x.ID, Name: x.Name, ParentID: x.ParentID}
	}
	return out, nil
}

// Bookings liefert Depotbuchungen, neueste zuerst.
func (c *Client) Bookings(ctx context.Context, t Tokens, bq BookingQuery) (BookingsPage, error) {
	q := url.Values{}
	idParam(q, "accountId", bq.DepotIDs)
	pageParams(q, bq.Page, bq.PerPage)
	dateParams(q, bq.From, bq.To)
	ArrayParam(q, "order", "bankBookingDate DESC")
	var raw struct {
		Bookings []struct {
			ID              int     `json:"id"`
			DepotID         int     `json:"depotId"`
			Type            string  `json:"type"`
			BankBookingDate string  `json:"bankBookingDate"`
			ValueDate       string  `json:"valueDate"`
			NumberOfLots    float64 `json:"numberOfLots"`
			SecurityPrice   float64 `json:"securityPrice"`
			Amount          float64 `json:"amount"`
			Commission      float64 `json:"commission"`
			TaxAmount       float64 `json:"taxAmount"`
			Investment      *struct {
				Name string `json:"name"`
				ISIN string `json:"isin"`
			} `json:"investment"`
		} `json:"bookings"`
		Paging struct {
			Page       int `json:"page"`
			PageCount  int `json:"pageCount"`
			TotalCount int `json:"totalCount"`
		} `json:"paging"`
	}
	if err := c.getJSON(ctx, t, "v2/bookings", q, &raw); err != nil {
		return BookingsPage{}, err
	}
	out := BookingsPage{Items: make([]Booking, 0, len(raw.Bookings)), Page: raw.Paging.Page,
		PageCount: raw.Paging.PageCount, TotalCount: raw.Paging.TotalCount}
	for _, b := range raw.Bookings {
		bk := Booking{ID: b.ID, DepotID: b.DepotID, Type: b.Type, BankBookingDate: b.BankBookingDate, ValueDate: b.ValueDate,
			NumberOfLots: b.NumberOfLots, SecurityPrice: b.SecurityPrice, Amount: b.Amount, Commission: b.Commission,
			TaxAmount: b.TaxAmount}
		if b.Investment != nil {
			bk.InvestmentName, bk.ISIN = b.Investment.Name, b.Investment.ISIN
		}
		out.Items = append(out.Items, bk)
	}
	return out, nil
}

// Cashflow liefert Einnahmen, Ausgaben und Sparbetrag je Monat.
func (c *Client) Cashflow(ctx context.Context, t Tokens, accountIDs []int, from, to string) ([]CashflowPeriod, error) {
	q := url.Values{}
	q.Set("startDate", from)
	q.Set("endDate", to)
	q.Set("granularity", "month")
	idParam(q, "accountIds", accountIDs)
	var raw struct {
		Periods []struct {
			Date     string  `json:"date"`
			Income   float64 `json:"income"`
			Expenses float64 `json:"expenses"`
			Savings  float64 `json:"savings"`
		} `json:"periods"`
	}
	if err := c.getJSON(ctx, t, "v1/cashFlowAnalytics/summary", q, &raw); err != nil {
		return nil, err
	}
	out := make([]CashflowPeriod, 0, len(raw.Periods))
	for _, p := range raw.Periods {
		out = append(out, CashflowPeriod{Date: p.Date, Income: p.Income, Expenses: p.Expenses, Savings: p.Savings})
	}
	return out, nil
}

// Budget liefert die Budget-Monatsübersicht; month hat die Form YYYY-MM-01.
func (c *Client) Budget(ctx context.Context, t Tokens, month string) (Budget, error) {
	q := url.Values{}
	q.Set("month", month)
	var raw struct {
		StartDate string `json:"startDate"`
		EndDate   string `json:"endDate"`
		Totals    struct {
			Amount float64 `json:"amount"`
			Spent  float64 `json:"spent"`
		} `json:"totals"`
		Buckets []json.RawMessage `json:"buckets"`
	}
	if err := c.getJSON(ctx, t, "v5/budgetBuckets/monthlyOverview", q, &raw); err != nil {
		return Budget{}, err
	}
	return Budget{StartDate: raw.StartDate, EndDate: raw.EndDate, Amount: raw.Totals.Amount,
		Spent: raw.Totals.Spent, Buckets: raw.Buckets}, nil
}
