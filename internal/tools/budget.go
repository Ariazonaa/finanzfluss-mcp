package tools

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type cashflowIn struct {
	From       string `json:"from,omitempty" jsonschema:"Startdatum JJJJ-MM-TT (Standard: Monatserster vor 11 Monaten)"`
	To         string `json:"to,omitempty" jsonschema:"Enddatum JJJJ-MM-TT (Standard: Monatsletzter des aktuellen Monats)"`
	AccountIDs []int  `json:"account_ids,omitempty" jsonschema:"Konto-IDs (Standard: alle sichtbaren Konten)"`
}

type periodOut struct {
	Month    string  `json:"month"`
	Income   float64 `json:"income"`
	Expenses float64 `json:"expenses"`
	Savings  float64 `json:"savings"`
}

type cashflowOut struct {
	Periods       []periodOut `json:"periods"`
	TotalIncome   float64     `json:"total_income"`
	TotalExpenses float64     `json:"total_expenses"`
	TotalSavings  float64     `json:"total_savings"`
}

type budgetIn struct {
	Month string `json:"month,omitempty" jsonschema:"Monat im Format JJJJ-MM (Standard: aktueller Monat)"`
}

type budgetOut struct {
	StartDate string  `json:"start_date"`
	EndDate   string  `json:"end_date"`
	Amount    float64 `json:"amount"`
	Spent     float64 `json:"spent"`
	Buckets   []any   `json:"buckets"`
}

func (d *deps) registerBudget(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "get_cashflow",
		Description: "Liefert Einnahmen, Ausgaben und Sparbetrag je Monat für den Zeitraum (Standard: die letzten 12 Monate) " +
			"samt Summen. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cashflowIn) (*mcp.CallToolResult, cashflowOut, error) {
		out := cashflowOut{Periods: []periodOut{}}
		now := d.today()
		defFrom := time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, time.Local).Format(dateLayout)
		defTo := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.Local).Format(dateLayout)
		from, err := date(in.From, defFrom)
		if err != nil {
			return nil, out, err
		}
		to, err := date(in.To, defTo)
		if err != nil {
			return nil, out, err
		}
		err = d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			ps, err := d.c.Cashflow(ctx, t, ids, from, to)
			if err != nil {
				return err
			}
			out = cashflowOut{Periods: make([]periodOut, 0, len(ps))}
			var inc, exp, sav float64
			for _, p := range ps {
				month := p.Date
				if len(month) > 7 {
					month = month[:7]
				}
				out.Periods = append(out.Periods, periodOut{Month: month, Income: p.Income, Expenses: p.Expenses, Savings: p.Savings})
				inc, exp, sav = inc+p.Income, exp+p.Expenses, sav+p.Savings
			}
			out.TotalIncome, out.TotalExpenses, out.TotalSavings = round2(inc), round2(exp), round2(sav)
			return nil
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "get_budget",
		Description: "Liefert die Budget-Monatsübersicht: Zeitraum, Budgetsumme, bisher ausgegeben und die einzelnen Budget-Kategorien (Buckets). " +
			"Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in budgetIn) (*mcp.CallToolResult, budgetOut, error) {
		out := budgetOut{Buckets: []any{}}
		month := d.today().Format("2006-01")
		if in.Month != "" {
			month = in.Month
		}
		if _, err := time.Parse("2006-01", month); err != nil || len(month) != 7 {
			return nil, out, errBadMonth
		}
		err := d.m.Do(ctx, func(t api.Tokens) error {
			b, err := d.c.Budget(ctx, t, month+"-01")
			if err != nil {
				return err
			}
			out = budgetOut{StartDate: b.StartDate, EndDate: b.EndDate, Amount: b.Amount, Spent: b.Spent,
				Buckets: make([]any, 0, len(b.Buckets))}
			for _, raw := range b.Buckets {
				var v any
				if json.Unmarshal(raw, &v) == nil {
					out.Buckets = append(out.Buckets, v)
				}
			}
			return nil
		})
		return nil, out, err
	})
}
