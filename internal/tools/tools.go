// Package tools registriert die lesenden MCP-Tools des Finanzfluss-Servers.
package tools

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/session"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	dateLayout     = "2006-01-02"
	defaultPerPage = 50
	maxPerPage     = 100
	typeDepot      = "01_depot"
)

var (
	errBadDate      = errors.New("Datum im Format JJJJ-MM-TT angeben")
	errBadMonth     = errors.New("Monat im Format JJJJ-MM angeben")
	errNoAccts      = errors.New("Keine passenden Konten gefunden")
	errBadMode      = errors.New("mode muss \"gainers\" oder \"losers\" sein")
	errBadMaxPoints = errors.New("max_points muss zwischen 2 und 366 liegen")
)

type deps struct {
	c   *api.Client
	m   *session.Manager
	now func() time.Time
}

// Register meldet alle acht Lese-Tools am Server an.
func Register(s *mcp.Server, c *api.Client, m *session.Manager, now func() time.Time) {
	d := &deps{c: c, m: m, now: now}
	d.registerAccounts(s)
	d.registerHoldings(s)
	d.registerPerformance(s)
	d.registerActivity(s)
	d.registerBudget(s)
}

func readOnly() *mcp.ToolAnnotations { return &mcp.ToolAnnotations{ReadOnlyHint: true} }

// today liefert das heutige Datum in der lokalen Zeitzone (Mitternacht).
func (d *deps) today() time.Time {
	n := d.now().In(time.Local)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.Local)
}

// date prüft ein YYYY-MM-DD-Datum; leer ergibt def.
func date(s, def string) (string, error) {
	if s == "" {
		return def, nil
	}
	if _, err := time.Parse(dateLayout, s); err != nil {
		return "", errBadDate
	}
	return s, nil
}

// optDate prüft ein optionales Datum; leer bleibt leer.
func optDate(s string) (string, error) { return date(s, "") }

func paging(page, perPage int) (int, int) {
	if page < 1 {
		page = 1
	}
	switch {
	case perPage < 1:
		perPage = defaultPerPage
	case perPage > maxPerPage:
		perPage = maxPerPage
	}
	return page, perPage
}

// selectIDs liefert die angegebenen Konto-IDs oder alle sichtbaren Konten
// (bei depotOnly nur Depots).
func (d *deps) selectIDs(ctx context.Context, t api.Tokens, explicit []int, depotOnly bool) ([]int, error) {
	if len(explicit) > 0 {
		return explicit, nil
	}
	accs, err := d.c.Accounts(ctx, t)
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(accs))
	for _, a := range accs {
		if a.IsHidden || (depotOnly && a.Type != typeDepot) {
			continue
		}
		ids = append(ids, a.ID)
	}
	if len(ids) == 0 {
		return nil, errNoAccts
	}
	return ids, nil
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }
