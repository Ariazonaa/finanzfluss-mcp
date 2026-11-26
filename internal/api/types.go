package api

import "encoding/json"

// Account ist ein Konto oder Depot.
type Account struct {
	ID               int
	Type             string // 01_depot, 02_cash, 05_material_assets
	Name             string
	Balance          float64
	Currency         string
	BankName         string
	IsHidden         bool
	LastSyncDate     string
	ConnectionStatus string
}

// Investment ist eine Depotposition.
type Investment struct {
	ID                          int
	Name                        string
	ISIN                        string
	WKN                         string
	Type                        string
	AccountID                   int
	AccountName                 string
	Currency                    string
	NumberOfLots                float64
	QuoteLast                   float64
	QuoteDateTime               string
	PurchaseValue               float64
	CurrentMarketValue          float64
	ReturnOnInvestment          float64
	ReturnOnInvestmentInPercent float64
	ReceivedTotalDividend       float64
}

// InvestmentsPage ist eine Seite Positionen samt Verrechnungskonto-Saldo.
type InvestmentsPage struct {
	Items       []Investment
	Page        int
	PageCount   int
	TotalCount  int
	CashBalance float64
}

// Mover ist eine Position mit Tagesveränderung.
type Mover struct {
	Name          string
	ISIN          string
	Type          string
	LastEUR       float64
	ChangeAbsEUR  float64
	ChangePercent float64
}

// PerformanceRequest beschreibt eine Performance-Abfrage.
type PerformanceRequest struct {
	AccountIDs       []int
	From, To         string // YYYY-MM-DD
	IncludeCash      bool
	IncludeDividends bool
}

// PerfPoint ist ein Tageswert der Performance-Reihe.
type PerfPoint struct {
	Date               string
	TWROR              float64
	CurrentMarketValue float64
	PurchaseValue      float64
	ValuationGainAbs   float64
	CashBalance        float64
}

// PerformanceResult ist das Ergebnis einer Performance-Abfrage.
type PerformanceResult struct {
	Points          []PerfPoint
	IRRTotal        float64
	NetDividendGain float64
	NetInterestGain float64
	NetTradingGain  float64
}

// TxQuery filtert Umsätze; leere From/To werden weggelassen.
type TxQuery struct {
	AccountIDs []int
	Page       int
	PerPage    int
	From, To   string
}

// Transaction ist ein Kontoumsatz.
type Transaction struct {
	ID               int
	AccountID        int
	Type             string
	Amount           float64
	BookingDate      string
	ValueDate        string
	Purpose          string
	CounterpartName  string
	CategoryID       int
	Category         string
	CategoryParentID int
	IsTransfer       bool // Umbuchung zwischen eigenen Konten
	IsRegular        bool // wiederkehrende Zahlung
}

// Category ist eine Umsatzkategorie; ParentID 0 = Oberkategorie.
type Category struct {
	ID       int
	Name     string
	ParentID int
}

// TransactionsPage ist eine Seite Umsätze.
type TransactionsPage struct {
	Items      []Transaction
	Page       int
	PageCount  int
	TotalCount int
	TotalSum   float64
}

// BookingQuery filtert Depotbuchungen; leere From/To werden weggelassen.
type BookingQuery struct {
	DepotIDs []int
	Page     int
	PerPage  int
	From, To string
}

// Booking ist eine Depotbuchung (Kauf, Verkauf, ...).
type Booking struct {
	ID              int
	DepotID         int
	Type            string
	BankBookingDate string
	ValueDate       string
	InvestmentName  string
	ISIN            string
	NumberOfLots    float64
	SecurityPrice   float64
	Amount          float64
	Commission      float64
	TaxAmount       float64
}

// BookingsPage ist eine Seite Buchungen.
type BookingsPage struct {
	Items      []Booking
	Page       int
	PageCount  int
	TotalCount int
}

// CashflowPeriod ist ein Monat der Cashflow-Auswertung.
type CashflowPeriod struct {
	Date     string
	Income   float64
	Expenses float64
	Savings  float64
}

// Budget ist die Monatsübersicht der Budgets; die Bucket-Form ist unbekannt
// und wird unverändert durchgereicht.
type Budget struct {
	StartDate string
	EndDate   string
	Amount    float64
	Spent     float64
	Buckets   []json.RawMessage
}
