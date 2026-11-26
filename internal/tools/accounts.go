package tools

import (
	"context"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listAccountsIn struct {
	IncludeHidden bool `json:"include_hidden,omitempty" jsonschema:"auch ausgeblendete Konten auflisten (Standard: nein)"`
}

type accountOut struct {
	ID                 int     `json:"id"`
	Name               string  `json:"name"`
	Type               string  `json:"type"`
	Bank               string  `json:"bank"`
	Balance            float64 `json:"balance"`
	Currency           string  `json:"currency"`
	Hidden             bool    `json:"hidden"`
	LastSync           string  `json:"last_sync"`
	ManualSyncRequired bool    `json:"manual_sync_required"`
	ConnectionStatus   string  `json:"connection_status"`
}

type listAccountsOut struct {
	Accounts             []accountOut       `json:"accounts"`
	BalanceSumByCurrency map[string]float64 `json:"balance_sum_by_currency"`
}

func (d *deps) registerAccounts(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "list_accounts",
		Description: "Listet alle Konten und Depots aus dem Finanzfluss Copilot mit Saldo, Bank, letzter Synchronisierung, " +
			"Verbindungsstatus und ob eine manuelle Synchronisierung nötig ist; dazu die Saldensumme je Währung. " +
			"Ausgeblendete Konten nur auf Wunsch. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listAccountsIn) (*mcp.CallToolResult, listAccountsOut, error) {
		out := listAccountsOut{Accounts: []accountOut{}, BalanceSumByCurrency: map[string]float64{}}
		err := d.m.Do(ctx, func(t api.Tokens) error {
			accs, err := d.c.Accounts(ctx, t)
			if err != nil {
				return err
			}
			var ids []int
			for _, a := range accs {
				if a.IsHidden && !in.IncludeHidden {
					continue
				}
				ids = append(ids, a.ID)
			}
			var sync map[int]bool
			if len(ids) > 0 {
				if sync, err = d.c.SyncStatus(ctx, t, ids); err != nil {
					return err
				}
			}
			keep := make(map[int]bool, len(ids))
			for _, id := range ids {
				keep[id] = true
			}
			out = listAccountsOut{Accounts: []accountOut{}, BalanceSumByCurrency: map[string]float64{}}
			for _, a := range accs {
				if !keep[a.ID] {
					continue
				}
				out.Accounts = append(out.Accounts, accountOut{ID: a.ID, Name: a.Name, Type: a.Type, Bank: a.BankName,
					Balance: a.Balance, Currency: a.Currency, Hidden: a.IsHidden, LastSync: a.LastSyncDate,
					ManualSyncRequired: sync[a.ID], ConnectionStatus: a.ConnectionStatus})
				out.BalanceSumByCurrency[a.Currency] += a.Balance
			}
			for k, v := range out.BalanceSumByCurrency {
				out.BalanceSumByCurrency[k] = round2(v)
			}
			return nil
		})
		return nil, out, err
	})
}
