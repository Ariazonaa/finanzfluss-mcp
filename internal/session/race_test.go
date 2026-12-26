package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
)

// hookAuth ruft during auf, während die Anfrage an die API noch läuft.
type hookAuth struct {
	*fakeAuth
	during func()
}

func (h *hookAuth) Login(ctx context.Context, email, password string) (api.Tokens, error) {
	h.during()
	return h.fakeAuth.Login(ctx, email, password)
}

func (h *hookAuth) Refresh(ctx context.Context, r string) (api.Tokens, error) {
	h.during()
	return h.fakeAuth.Refresh(ctx, r)
}

func wantLoggedOut(t *testing.T, st creds.Store, m *Manager) {
	t.Helper()
	called := false
	fn := func(api.Tokens) error { called = true; return nil }
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), fn); !errors.Is(err, creds.ErrNoCredentials) {
			t.Errorf("Aufruf %d: err = %v, erwartet ErrNoCredentials", i, err)
		}
	}
	if called {
		t.Error("API-Aufruf trotz logout")
	}
	if _, ok, _ := st.LoadTokens(); ok {
		t.Error("Tokens nach logout wieder im Store")
	}
}

func TestLogoutDuringLogin(t *testing.T) {
	fa, st, clk, _ := setup(t)
	m := New(&hookAuth{fa, func() { _ = st.DeleteAll() }}, st, clk.Now)
	wantLoggedOut(t, st, m)
}

func TestLogoutDuringRefresh(t *testing.T) {
	fa, st, clk, _ := setup(t)
	_ = st.SaveTokens(fa.issue())
	clk.Add(59 * time.Minute)
	m := New(&hookAuth{fa, func() { _ = st.DeleteAll() }}, st, clk.Now)
	wantLoggedOut(t, st, m)
	if fa.refreshes != 1 || fa.logins != 0 {
		t.Errorf("refreshes=%d logins=%d", fa.refreshes, fa.logins)
	}
}

// logoutOnSave: `logout` läuft komplett durch, kurz bevor die Tokens geschrieben werden.
type logoutOnSave struct{ creds.Store }

func (s logoutOnSave) SaveTokens(t api.Tokens) error {
	_ = s.Store.DeleteAll()
	return s.Store.SaveTokens(t)
}

func TestLogoutWhileSavingTokens(t *testing.T) {
	fa, st, clk, _ := setup(t)
	wantLoggedOut(t, st, New(fa, logoutOnSave{st}, clk.Now))
}

// `login` mit einem anderen Konto während eines Refresh: Die Tokens des alten
// Kontos dürfen die des neuen nicht überschreiben.
func TestAccountSwitchDuringRefresh(t *testing.T) {
	fa, st, clk, _ := setup(t)
	_ = st.SaveTokens(fa.issue())
	clk.Add(59 * time.Minute)
	other := fa.issue()
	m := New(&hookAuth{fa, func() {
		_ = st.SaveCredentials(creds.Credentials{Email: "b@example.invalid", Password: "pw-b"})
		_ = st.SaveTokens(other)
	}}, st, clk.Now)
	_ = m.Do(context.Background(), func(tk api.Tokens) error {
		if tk.FF != other.FF {
			t.Error("API-Aufruf mit Tokens des alten Kontos")
		}
		return nil
	})
	if stored, _, _ := st.LoadTokens(); stored.FF != other.FF {
		t.Error("Tokens des neuen Kontos überschrieben")
	}
	var got api.Tokens
	if err := m.Do(context.Background(), func(tk api.Tokens) error { got = tk; return nil }); err != nil || got.FF != other.FF {
		t.Errorf("nächster Aufruf: err=%v, Tokens des neuen Kontos: %v", err, got.FF == other.FF)
	}
}
