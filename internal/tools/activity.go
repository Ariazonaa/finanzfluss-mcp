package tools

import (
	"context"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type transactionsIn struct {
	AccountIDs []int  `json:"account_ids,omitempty" jsonschema:"Konto-IDs (Standard: alle sichtbaren Konten)"`
	From       string `json:"from,omitempty" jsonschema:"frühestes Buchungsdatum JJJJ-MM-TT"`
	To         string `json:"to,omitempty" jsonschema:"spätestes Buchungsdatum JJJJ-MM-TT"`
	Page       int    `json:"page,omitempty" jsonschema:"Seite, ab 1 (Standard: 1)"`
	PerPage    int    `json:"per_page,omitempty" jsonschema:"Einträge je Seite, höchstens 100 (Standard: 50)"`
}

type transactionOut struct {
	ID            int     `json:"id"`
	AccountID     int     `json:"account_id"`
	Date          string  `json:"date"`
	ValueDate     string  `json:"value_date"`
	Amount        float64 `json:"amount"`
	Type          string  `json:"type"`
	Purpose       string  `json:"purpose"`
	Counterpart   string  `json:"counterpart"`
	Category      string  `json:"category"`
	CategoryGroup string  `json:"category_group"`
	IsTransfer    bool    `json:"is_transfer"`
	IsRegular     bool    `json:"is_regular"`
}

type transactionsOut struct {
	Transactions []transactionOut `json:"transactions"`
	Page         int              `json:"page"`
	PageCount    int              `json:"page_count"`
	Total        int              `json:"total"`
	TotalSum     float64          `json:"total_sum"`
}

type bookingsIn struct {
	DepotIDs []int  `json:"depot_ids,omitempty" jsonschema:"Depot-IDs (Standard: alle sichtbaren Depots)"`
	From     string `json:"from,omitempty" jsonschema:"frühestes Buchungsdatum JJJJ-MM-TT"`
	To       string `json:"to,omitempty" jsonschema:"spätestes Buchungsdatum JJJJ-MM-TT"`
	Page     int    `json:"page,omitempty" jsonschema:"Seite, ab 1 (Standard: 1)"`
	PerPage  int    `json:"per_page,omitempty" jsonschema:"Einträge je Seite, höchstens 100 (Standard: 50)"`
}

type bookingOut struct {
	ID         int     `json:"id"`
	DepotID    int     `json:"depot_id"`
	Date       string  `json:"date"`
	Type       string  `json:"type"`
	Name       string  `json:"name"`
	ISIN       string  `json:"isin"`
	Quantity   float64 `json:"quantity"`
	Price      float64 `json:"price"`
	Amount     float64 `json:"amount"`
	Commission float64 `json:"commission"`
	Tax        float64 `json:"tax"`
}

type bookingsOut struct {
	Bookings  []bookingOut `json:"bookings"`
	Page      int          `json:"page"`
	PageCount int          `json:"page_count"`
	Total     int          `json:"total"`
}

func (d *deps) registerActivity(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "list_transactions",
		Description: "Listet Kontoumsätze (neueste zuerst) mit Datum, Betrag, Verwendungszweck, Gegenpartei, Kategorie samt " +
			"Oberkategorie sowie Kennzeichen für Umbuchungen zwischen eigenen Konten und wiederkehrende Zahlungen, seitenweise, " +
			"optional nach Konto und Zeitraum gefiltert; dazu Gesamtzahl und Summe aller Treffer. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in transactionsIn) (*mcp.CallToolResult, transactionsOut, error) {
		out := transactionsOut{Transactions: []transactionOut{}}
		from, err := optDate(in.From)
		if err != nil {
			return nil, out, err
		}
		to, err := optDate(in.To)
		if err != nil {
			return nil, out, err
		}
		page, perPage := paging(in.Page, in.PerPage)
		err = d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			p, err := d.c.Transactions(ctx, t, api.TxQuery{AccountIDs: ids, Page: page, PerPage: perPage, From: from, To: to})
			if err != nil {
				return err
			}
			var cats map[int]api.Category
			if hasParentCategory(p.Items) {
				if cats, err = d.c.Categories(ctx, t); err != nil {
					return err
				}
			}
			out = transactionsOut{Transactions: make([]transactionOut, 0, len(p.Items)), Page: p.Page,
				PageCount: p.PageCount, Total: p.TotalCount, TotalSum: p.TotalSum}
			for _, x := range p.Items {
				o := transactionOut{ID: x.ID, AccountID: x.AccountID, Date: x.BookingDate, ValueDate: x.ValueDate,
					Amount: x.Amount, Type: x.Type, Purpose: x.Purpose, Counterpart: x.CounterpartName,
					Category: x.Category, IsTransfer: x.IsTransfer, IsRegular: x.IsRegular}
				o.CategoryGroup = categoryGroup(x, cats)
				out.Transactions = append(out.Transactions, o)
			}
			return nil
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "list_bookings",
		Description: "Listet Depotbuchungen (Käufe, Verkäufe, Dividenden usw., neueste zuerst) mit Wertpapier, Stückzahl, Kurs, Betrag, " +
			"Provision und Steuer, seitenweise, optional nach Depot und Zeitraum gefiltert. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in bookingsIn) (*mcp.CallToolResult, bookingsOut, error) {
		out := bookingsOut{Bookings: []bookingOut{}}
		from, err := optDate(in.From)
		if err != nil {
			return nil, out, err
		}
		to, err := optDate(in.To)
		if err != nil {
			return nil, out, err
		}
		page, perPage := paging(in.Page, in.PerPage)
		err = d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.DepotIDs, true)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			p, err := d.c.Bookings(ctx, t, api.BookingQuery{DepotIDs: ids, Page: page, PerPage: perPage, From: from, To: to})
			if err != nil {
				return err
			}
			out = bookingsOut{Bookings: make([]bookingOut, 0, len(p.Items)), Page: p.Page, PageCount: p.PageCount, Total: p.TotalCount}
			for _, b := range p.Items {
				out.Bookings = append(out.Bookings, bookingOut{ID: b.ID, DepotID: b.DepotID, Date: b.BankBookingDate, Type: b.Type,
					Name: b.InvestmentName, ISIN: b.ISIN, Quantity: b.NumberOfLots, Price: b.SecurityPrice, Amount: b.Amount,
					Commission: b.Commission, Tax: b.TaxAmount})
			}
			return nil
		})
		return nil, out, err
	})
}

// hasParentCategory meldet, ob ein Umsatz eine Unterkategorie trägt, deren Oberkategorie nachzuschlagen ist.
func hasParentCategory(items []api.Transaction) bool {
	for _, x := range items {
		if x.CategoryParentID != 0 {
			return true
		}
	}
	return false
}

// categoryGroup liefert den Namen der Oberkategorie eines Umsatzes, sonst den seiner eigenen Kategorie.
func categoryGroup(x api.Transaction, cats map[int]api.Category) string {
	if x.CategoryParentID != 0 {
		return cats[x.CategoryParentID].Name
	}
	return x.Category
}
