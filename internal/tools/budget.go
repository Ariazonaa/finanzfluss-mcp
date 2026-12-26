package tools

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type cashflowIn struct {
	From       string `json:"from,omitempty" jsonschema:"Startdatum JJJJ-MM-TT (Standard: Monatserster 11 Monate vor to)"`
	To         string `json:"to,omitempty" jsonschema:"Enddatum JJJJ-MM-TT (Standard: Monatsletzter des aktuellen Monats)"`
	AccountIDs []int  `json:"account_ids,omitempty" jsonschema:"Konto-IDs (Standard: alle sichtbaren Konten)"`
}

type periodOut struct {
	Month             string  `json:"month"`              // JJJJ-MM
	Income            float64 `json:"income"`             // Summe positiver Beträge ohne Umbuchungen und ohne Anlage-Gruppe
	Expenses          float64 `json:"expenses"`           // Summe negativer Beträge ohne Umbuchungen und ohne Anlage-Gruppe (negativ)
	Invested          float64 `json:"invested"`           // −Summe der Beträge in „Sparen & Anlegen“ ohne Umbuchungen
	Savings           float64 `json:"savings"`            // Income + Expenses
	TransfersExcluded float64 `json:"transfers_excluded"` // −Summe der negativen Umbuchungsbeträge (positiv)
}

type cashflowOut struct {
	Periods                []periodOut `json:"periods"`
	TotalIncome            float64     `json:"total_income"`
	TotalExpenses          float64     `json:"total_expenses"`
	TotalInvested          float64     `json:"total_invested"`
	TotalSavings           float64     `json:"total_savings"`
	TotalTransfersExcluded float64     `json:"total_transfers_excluded"`
}

const (
	investGroup  = "Sparen & Anlegen"
	maxCashPages = 50

	pairMaxDays  = 3 // größter Buchungsabstand eines Umbuchungspaars
	pairMaxCents = 1 // größte Betragsabweichung eines Umbuchungspaars in Cent
)

var errTooManyTx = errors.New("Zeitraum enthält mehr als 5000 Umsätze, bitte verkleinern")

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

// monthsBetween liefert alle Monate (JJJJ-MM) von from bis to aufsteigend; leer, wenn to vor from liegt.
func monthsBetween(from, to string) []string {
	f, err1 := time.Parse(dateLayout, from)
	e, err2 := time.Parse(dateLayout, to)
	if err1 != nil || err2 != nil || e.Before(f) {
		return nil
	}
	var out []string
	for m := time.Date(f.Year(), f.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(e); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

// shiftDate verschiebt ein JJJJ-MM-TT-Datum um n Tage; ungültige Eingaben bleiben unverändert.
func shiftDate(s string, n int) string {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return s
	}
	return t.AddDate(0, 0, n).Format(dateLayout)
}

// fetchAllTransactions holt alle Umsätze des Zeitraums seitenweise (höchstens maxCashPages Seiten).
func (d *deps) fetchAllTransactions(ctx context.Context, t api.Tokens, ids []int, from, to string) ([]api.Transaction, error) {
	var all []api.Transaction
	seen := map[int]bool{}
	for page := 1; ; page++ {
		p, err := d.c.Transactions(ctx, t, api.TxQuery{AccountIDs: ids, Page: page, PerPage: maxPerPage, From: from, To: to})
		if err != nil {
			return nil, err
		}
		if p.PageCount > maxCashPages {
			return nil, errTooManyTx
		}
		for _, x := range p.Items {
			// Die Sortierung nach Buchungsdatum hat keinen Tiebreaker, Umsätze können auf zwei Seiten auftauchen.
			if x.ID != 0 && seen[x.ID] {
				continue
			}
			seen[x.ID] = true
			all = append(all, x)
		}
		if page >= p.PageCount {
			return all, nil
		}
	}
}

// matchTransfers erkennt unmarkierte Umbuchungen: ein Ausgang und ein Eingang auf verschiedenen Konten mit
// (fast) gleichem Betrag und höchstens pairMaxDays Tagen Buchungsabstand. Zuordnung 1:1, greedy nach kleinstem
// Datumsabstand, dann kleinster Betragsabweichung, dann kleineren IDs. Liefert die IDs aller gepaarten Umsätze.
func matchTransfers(txs []api.Transaction) map[int]bool {
	type item struct {
		i     int
		day   int
		cents int64
	}
	var outs, ins []item
	for i, x := range txs {
		if len(x.BookingDate) < len(dateLayout) {
			continue
		}
		t, err := time.Parse(dateLayout, x.BookingDate[:len(dateLayout)])
		if err != nil || x.Amount == 0 {
			continue
		}
		it := item{i: i, day: int(t.Unix() / 86400), cents: int64(math.Round(math.Abs(x.Amount) * 100))}
		if x.Amount < 0 {
			outs = append(outs, it)
		} else {
			ins = append(ins, it)
		}
	}
	type cand struct {
		o, in, days int
		diff        int64
		marked      bool // beide Seiten bereits als Umbuchung markiert
	}
	var cands []cand
	for _, o := range outs {
		for _, in := range ins {
			if txs[o.i].AccountID == txs[in.i].AccountID {
				continue
			}
			days := o.day - in.day
			if days < 0 {
				days = -days
			}
			diff := o.cents - in.cents
			if diff < 0 {
				diff = -diff
			}
			if days <= pairMaxDays && diff <= pairMaxCents {
				cands = append(cands, cand{o.i, in.i, days, diff, txs[o.i].IsTransfer && txs[in.i].IsTransfer})
			}
		}
	}
	sort.Slice(cands, func(a, b int) bool {
		x, y := cands[a], cands[b]
		switch {
		case x.marked != y.marked:
			return x.marked
		case x.days != y.days:
			return x.days < y.days
		case x.diff != y.diff:
			return x.diff < y.diff
		case txs[x.o].ID != txs[y.o].ID:
			return txs[x.o].ID < txs[y.o].ID
		}
		return txs[x.in].ID < txs[y.in].ID
	})
	used := map[int]bool{} // Index in txs
	paired := map[int]bool{}
	for _, c := range cands {
		if used[c.o] || used[c.in] {
			continue
		}
		used[c.o], used[c.in] = true, true
		paired[txs[c.o].ID] = true
		paired[txs[c.in].ID] = true
	}
	return paired
}

// buildCashflow aggregiert Umsätze je Monat; nur Umsätze mit Buchungsdatum in [from, to] (leer = unbegrenzt) und
// innerhalb der Monate zählen, die übrigen dienen nur dem Paarabgleich.
func buildCashflow(ms []string, txs []api.Transaction, cats map[int]api.Category, from, to string) cashflowOut {
	res := cashflowOut{Periods: make([]periodOut, len(ms))}
	idx := make(map[string]int, len(ms))
	for i, m := range ms {
		res.Periods[i].Month = m
		idx[m] = i
	}
	paired := matchTransfers(txs)
	for _, x := range txs {
		if len(x.BookingDate) < 10 {
			continue
		}
		if d := x.BookingDate[:10]; (from != "" && d < from) || (to != "" && d > to) {
			continue
		}
		i, ok := idx[x.BookingDate[:7]]
		if !ok {
			continue
		}
		p := &res.Periods[i]
		switch {
		case x.IsTransfer || paired[x.ID]:
			if x.Amount < 0 {
				p.TransfersExcluded -= x.Amount
			}
		case categoryGroup(x, cats) == investGroup:
			p.Invested -= x.Amount
		case x.Amount >= 0:
			p.Income += x.Amount
		default:
			p.Expenses += x.Amount
		}
	}
	for i := range res.Periods {
		p := &res.Periods[i]
		p.Savings = p.Income + p.Expenses
		res.TotalIncome += p.Income
		res.TotalExpenses += p.Expenses
		res.TotalInvested += p.Invested
		res.TotalTransfersExcluded += p.TransfersExcluded
		p.Income, p.Expenses, p.Invested = round2(p.Income), round2(p.Expenses), round2(p.Invested)
		p.Savings, p.TransfersExcluded = round2(p.Savings), round2(p.TransfersExcluded)
	}
	res.TotalSavings = round2(res.TotalIncome + res.TotalExpenses)
	res.TotalIncome, res.TotalExpenses = round2(res.TotalIncome), round2(res.TotalExpenses)
	res.TotalInvested, res.TotalTransfersExcluded = round2(res.TotalInvested), round2(res.TotalTransfersExcluded)
	return res
}

func (d *deps) registerBudget(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "get_cashflow",
		Description: "Liefert Einnahmen, Ausgaben, Angelegtes und Sparbetrag je Monat für den Zeitraum (Standard: die letzten 12 Monate) " +
			"samt Summen. Die Werte werden aus den Kontoumsätzen gerechnet; Umbuchungen zwischen eigenen Konten fallen heraus " +
			"(ausgewiesen als transfers_excluded), und „Sparen & Anlegen“ steht getrennt als invested. Umbuchungen werden zusätzlich " +
			"per Paarabgleich erkannt (gleicher Betrag auf zwei eigenen Konten innerhalb von 3 Tagen); zwei fremde Buchungen mit " +
			"zufällig gleichem Betrag können dabei fälschlich herausfallen. Bei Filter auf einzelne Konten zählen Umbuchungen " +
			"nach außen als echte Zu-/Abflüsse, außer Finanzfluss hat sie selbst als Umbuchung markiert. Liest nur, ändert nichts.",
		Annotations: readOnly(),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cashflowIn) (*mcp.CallToolResult, cashflowOut, error) {
		out := cashflowOut{Periods: []periodOut{}}
		now := d.today()
		defTo := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, time.Local).Format(dateLayout)
		to, err := date(in.To, defTo)
		if err != nil {
			return nil, out, err
		}
		toT, _ := time.Parse(dateLayout, to)
		defFrom := time.Date(toT.Year(), toT.Month()-11, 1, 0, 0, 0, 0, time.UTC).Format(dateLayout)
		from, err := date(in.From, defFrom)
		if err != nil {
			return nil, out, err
		}
		ms := monthsBetween(from, to)
		if len(ms) == 0 {
			return nil, out, nil
		}
		err = d.m.Do(ctx, func(t api.Tokens) error {
			ids, err := d.selectIDs(ctx, t, in.AccountIDs, false)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				out = buildCashflow(ms, nil, nil, from, to)
				return nil
			}
			txs, err := d.fetchAllTransactions(ctx, t, ids, shiftDate(from, -pairMaxDays), shiftDate(to, pairMaxDays))
			if err != nil {
				return err
			}
			var cats map[int]api.Category
			if hasParentCategory(txs) {
				if cats, err = d.c.Categories(ctx, t); err != nil {
					return err
				}
			}
			out = buildCashflow(ms, txs, cats, from, to)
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
