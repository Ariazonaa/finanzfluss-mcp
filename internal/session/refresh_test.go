package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
)

// brokenRefresh zählt Refresh-Anfragen und beantwortet sie mit err.
type brokenRefresh struct {
	*fakeAuth
	err   error
	calls int
}

func (b *brokenRefresh) Refresh(ctx context.Context, r string) (api.Tokens, error) {
	b.calls++
	if b.err != nil {
		return api.Tokens{}, b.err
	}
	return b.fakeAuth.Refresh(ctx, r)
}

func expiredSetup(t *testing.T, err error) (*brokenRefresh, *clock, *Manager) {
	t.Helper()
	fa, st, clk, _ := setup(t)
	_ = st.SaveTokens(fa.issue())
	clk.Add(59 * time.Minute)
	b := &brokenRefresh{fakeAuth: fa, err: err}
	return b, clk, New(b, st, clk.Now)
}

// Lehnt die API Refresh und Login ab, wartet auch der Refresh.
func TestRefreshBackoff(t *testing.T) {
	for name, refreshErr := range map[string]error{"5xx": &api.HTTPError{Status: 503}, "401": api.ErrAuth} {
		t.Run(name, func(t *testing.T) {
			b, clk, m := expiredSetup(t, refreshErr)
			b.loginErr = &api.HTTPError{Status: 503}
			for i := 0; i < 4; i++ {
				var he *api.HTTPError
				if err := m.Do(context.Background(), noop); !errors.As(err, &he) || he.Status != 503 {
					t.Fatalf("Aufruf %d: %v", i, err)
				}
			}
			if b.calls != 1 || b.logins != 1 {
				t.Errorf("refreshes=%d logins=%d, erwartet je 1", b.calls, b.logins)
			}
			clk.Add(loginBackoff)
			b.err = nil
			if err := m.Do(context.Background(), noop); err != nil {
				t.Fatalf("nach Wartezeit: %v", err)
			}
			if b.calls != 2 || b.logins != 1 {
				t.Errorf("nach Wartezeit: refreshes=%d logins=%d", b.calls, b.logins)
			}
		})
	}
}

func TestRefreshFailureFallsBackToLogin(t *testing.T) {
	b, _, m := expiredSetup(t, &api.HTTPError{Status: 503})
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); err != nil {
			t.Fatal(err)
		}
	}
	if b.calls != 1 || b.logins != 1 {
		t.Errorf("refreshes=%d logins=%d", b.calls, b.logins)
	}
}

// Ohne Antwort der API (Netz weg) klappt der nächste Aufruf per Refresh sofort
// wieder, auch wenn der Login noch wartet.
func TestRefreshRecoversAfterNetworkError(t *testing.T) {
	b, _, m := expiredSetup(t, errors.New("Anfrage fehlgeschlagen: netz"))
	b.loginErr = errors.New("Anfrage fehlgeschlagen: netz")
	if err := m.Do(context.Background(), noop); err == nil {
		t.Fatal("Fehler erwartet")
	}
	b.err = nil
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if b.logins != 1 {
		t.Errorf("logins = %d", b.logins)
	}
}

func TestCanceledRefreshDoesNotLogin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	b, _, m := expiredSetup(t, context.Canceled)
	cancel()
	if err := m.Do(ctx, noop); !errors.Is(err, context.Canceled) || b.logins != 0 {
		t.Fatalf("err=%v logins=%d", err, b.logins)
	}
	b.err = nil // ein Abbruch startet keine Wartezeit
	if err := m.Do(context.Background(), noop); err != nil || b.logins != 0 {
		t.Fatalf("err=%v logins=%d", err, b.logins)
	}
}
