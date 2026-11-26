package tools

import (
	"context"
	"math"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultMaxPoints = 60
	minMaxPoints     = 2
	maxMaxPoints     = 366
)

type performanceIn struct {
	From             string `json:"from,omitempty" jsonschema:"Startdatum JJJJ-MM-TT (Standard: heute minus 1 Jahr)"`
	To               string `json:"to,omitempty" jsonschema:"Enddatum JJJJ-MM-TT (Standard: heute)"`
	AccountIDs       []int  `json:"account_ids,omitempty" jsonschema:"Konto-IDs (Standard: alle sichtbaren Konten)"`
	IncludeCash      bool   `json:"include_cash,omitempty" jsonschema:"Verrechnungskonto einbeziehen (Standard: nein)"`
	IncludeDividends *bool  `json:"include_dividends,omitempty" jsonschema:"Dividenden einbeziehen (Standard: ja)"`
	MaxPoints        int    `json:"max_points,omitempty" jsonschema:"höchstens so viele Punkte in der Zeitreihe, 2 bis 366 (Standard: 60)"`
}

type seriesPoint struct {
	Date        string  `json:"date"`
	MarketValue float64 `json:"market_value"`
	TWROR       float64 `json:"twror"`
}

type performanceOut struct {
	From             string        `json:"from"`
	To               string        `json:"to"`
	StartValue       float64       `json:"start_value"`
	EndValue         float64       `json:"end_value"`
	PurchaseValueEnd float64       `json:"purchase_value_end"`
	TWROREnd         float64       `json:"twror_end"`
	GainAbsEnd       float64       `json:"gain_abs_end"`
	IRRTotal         float64       `json:"irr_total"`
	NetDividends     float64       `json:"net_dividends"`
	NetInterest      float64       `json:"net_interest"`
	NetTrading       float64       `json:"net_trading"`
	Series           []seriesPoint `json:"series"`
}

// downsample wählt k von n Punkten mit den Indizes round(i*(n-1)/(k-1)).
func downsample(pts []api.PerfPoint, k int) []api.PerfPoint {
	n := len(pts)
	if k >= n {
		return pts
	}
	out := make([]api.PerfPoint, 0, k)
	for i := 0; i < k; i++ {
		out = append(out, pts[int(math.Round(float64(i)*float64(n-1)/float64(k-1)))])
	}
	return out
}

func (d *deps) registerPerformance(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "get_performance",
		Description: "Berechnet die Wertentwicklung der Depots im Zeitraum: Start- und Endwert, Kaufwert, zeitgewichtete Rendite (TWROR), " +
			"Gewinn, interner Zinsfuß, Netto-Dividenden, -Zinsen und -Handelsgewinne sowie eine auf max_points ausgedünnte Zeitreihe. " +
			"Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in performanceIn) (*mcp.CallToolResult, performanceOut, error) {
		out := performanceOut{Series: []seriesPoint{}}
		today := d.today()
		to, err := date(in.To, today.Format(dateLayout))
		if err != nil {
			return nil, out, err
		}
		toT, _ := time.Parse(dateLayout, to)
		from, err := date(in.From, toT.AddDate(-1, 0, 0).Format(dateLayout))
		if err != nil {
			return nil, out, err
		}
		maxPoints := in.MaxPoints
		if maxPoints == 0 {
			maxPoints = defaultMaxPoints
		}
		if maxPoints < minMaxPoints || maxPoints > maxMaxPoints {
			return nil, out, errBadMaxPoints
		}
		dividends := true
		if in.IncludeDividends != nil {
			dividends = *in.IncludeDividends
		}
		err = d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			r, err := d.c.Performance(ctx, t, api.PerformanceRequest{AccountIDs: ids, From: from, To: to,
				IncludeCash: in.IncludeCash, IncludeDividends: dividends})
			if err != nil {
				return err
			}
			out = performanceOut{From: from, To: to, IRRTotal: r.IRRTotal, NetDividends: r.NetDividendGain,
				NetInterest: r.NetInterestGain, NetTrading: r.NetTradingGain, Series: []seriesPoint{}}
			if n := len(r.Points); n > 0 {
				first, last := r.Points[0], r.Points[n-1]
				out.StartValue, out.EndValue = first.CurrentMarketValue, last.CurrentMarketValue
				out.PurchaseValueEnd, out.TWROREnd, out.GainAbsEnd = last.PurchaseValue, last.TWROR, last.ValuationGainAbs
			}
			for _, p := range downsample(r.Points, maxPoints) {
				out.Series = append(out.Series, seriesPoint{Date: p.Date, MarketValue: p.CurrentMarketValue, TWROR: p.TWROR})
			}
			return nil
		})
		return nil, out, err
	})
}
