package tools

import (
	"context"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxHoldingPages = 100

type holdingsIn struct {
	AccountIDs []int `json:"account_ids,omitempty" jsonschema:"Konto-IDs der Depots (Standard: alle sichtbaren Konten)"`
}

type holdingOut struct {
	Name          string  `json:"name"`
	ISIN          string  `json:"isin"`
	Type          string  `json:"type"`
	Account       string  `json:"account"`
	Quantity      float64 `json:"quantity"`
	Price         float64 `json:"price"`
	PriceTime     string  `json:"price_time"`
	Currency      string  `json:"currency"`
	MarketValue   float64 `json:"market_value"`
	PurchaseValue float64 `json:"purchase_value"`
	GainAbs       float64 `json:"gain_abs"`
	GainPct       float64 `json:"gain_pct"`
	Dividends     float64 `json:"dividends"`
}

type holdingsOut struct {
	Holdings         []holdingOut `json:"holdings"`
	TotalMarketValue float64      `json:"total_market_value"`
	CashBalance      float64      `json:"cash_balance"`
}

type moversIn struct {
	Mode       string `json:"mode" jsonschema:"gainers (Gewinner) oder losers (Verlierer)"`
	AccountIDs []int  `json:"account_ids,omitempty" jsonschema:"Konto-IDs (Standard: alle sichtbaren Konten)"`
}

type moverOut struct {
	Name      string  `json:"name"`
	ISIN      string  `json:"isin"`
	Type      string  `json:"type"`
	PriceEUR  float64 `json:"price_eur"`
	ChangeAbs float64 `json:"change_abs_eur"`
	ChangePct float64 `json:"change_pct"`
}

type moversOut struct {
	Movers []moverOut `json:"movers"`
}

func (d *deps) registerHoldings(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "get_holdings",
		Description: "Liefert alle aktuellen Depotpositionen mit Stückzahl, Kurs, Marktwert, Kaufwert, Gewinn/Verlust und Dividenden " +
			"sowie Gesamtmarktwert und Verrechnungskonto-Saldo. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in holdingsIn) (*mcp.CallToolResult, holdingsOut, error) {
		out := holdingsOut{Holdings: []holdingOut{}}
		err := d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			out = holdingsOut{Holdings: []holdingOut{}}
			var total float64
			for page := 1; page <= maxHoldingPages; page++ {
				p, err := d.c.Investments(ctx, t, ids, page, maxPerPage)
				if err != nil {
					return err
				}
				if page == 1 {
					out.CashBalance = p.CashBalance
				}
				for _, i := range p.Items {
					total += i.CurrentMarketValue
					out.Holdings = append(out.Holdings, holdingOut{Name: i.Name, ISIN: i.ISIN, Type: i.Type,
						Account: i.AccountName, Quantity: i.NumberOfLots, Price: i.QuoteLast, PriceTime: i.QuoteDateTime,
						Currency: i.Currency, MarketValue: i.CurrentMarketValue, PurchaseValue: i.PurchaseValue,
						GainAbs: i.ReturnOnInvestment, GainPct: i.ReturnOnInvestmentInPercent, Dividends: i.ReceivedTotalDividend})
				}
				if len(p.Items) == 0 || page >= p.PageCount {
					break
				}
			}
			out.TotalMarketValue = round2(total)
			return nil
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_gainers_losers",
		Description: "Liefert die Depotpositionen mit der größten Tagesveränderung: Gewinner (gainers) oder Verlierer (losers), " +
			"mit Kurs, absoluter und prozentualer Veränderung in EUR. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in moversIn) (*mcp.CallToolResult, moversOut, error) {
		out := moversOut{Movers: []moverOut{}}
		if in.Mode != "gainers" && in.Mode != "losers" {
			return nil, out, errBadMode
		}
		err := d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			ms, err := d.c.Movers(ctx, t, in.Mode, ids)
			if err != nil {
				return err
			}
			out = moversOut{Movers: make([]moverOut, 0, len(ms))}
			for _, m := range ms {
				out.Movers = append(out.Movers, moverOut{Name: m.Name, ISIN: m.ISIN, Type: m.Type,
					PriceEUR: m.LastEUR, ChangeAbs: m.ChangeAbsEUR, ChangePct: m.ChangePercent})
			}
			return nil
		})
		return nil, out, err
	})
}
