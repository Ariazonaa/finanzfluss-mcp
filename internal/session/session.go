// Package session verwaltet Tokens: gültige Tokens liefern, bei Bedarf
// erneuern oder neu anmelden, bei Auth-Fehlern einmal wiederholen und nach
// falschen Zugangsdaten sperren.
package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
)

// expirySkew: Tokens gelten als abgelaufen, wenn exp in weniger als dieser Zeit erreicht ist.
const expirySkew = 2 * time.Minute

// Authenticator ist der Teil von api.Client, den die Sitzung braucht.
type Authenticator interface {
	Login(ctx context.Context, email, password string) (api.Tokens, error)
	Refresh(ctx context.Context, refresh string) (api.Tokens, error)
}

// Manager gibt gültige Tokens an API-Aufrufe aus.
type Manager struct {
	auth  Authenticator
	store creds.Store
	now   func() time.Time

	mu     sync.Mutex
	tokens api.Tokens
	locked bool
}

// New erzeugt einen Manager. now darf nil sein (dann time.Now).
func New(a Authenticator, s creds.Store, now func() time.Time) *Manager {
	if now == nil {
		now = time.Now
	}
	return &Manager{auth: a, store: s, now: now}
}

// Do ruft fn mit gültigen Tokens auf. Liefert fn api.ErrAuth, werden die
// Tokens verworfen, einmal neu angemeldet und fn genau einmal wiederholt.
func (m *Manager) Do(ctx context.Context, fn func(api.Tokens) error) error {
	t, err := m.obtain(ctx, nil)
	if err != nil {
		return err
	}
	err = fn(t)
	if !errors.Is(err, api.ErrAuth) {
		return err
	}
	t, err = m.obtain(ctx, &t)
	if err != nil {
		return err
	}
	return fn(t)
}

// valid: ff und wapi vorhanden und nicht (fast) abgelaufen. Ein JWT ohne exp
// gilt als gültig, ein nicht lesbares als abgelaufen.
func (m *Manager) valid(t api.Tokens) bool {
	if t.FF == "" || t.WAPI == "" {
		return false
	}
	limit := m.now().Add(expirySkew)
	for _, jwt := range []string{t.FF, t.WAPI} {
		exp, err := api.TokenExpiry(jwt)
		if err != nil {
			return false
		}
		if !exp.IsZero() && exp.Before(limit) {
			return false
		}
	}
	return true
}

// cached liest den Store neu; ok nur, wenn dort Tokens liegen.
func (m *Manager) cached() (api.Tokens, bool) {
	t, ok, err := m.store.LoadTokens()
	if err != nil || !ok {
		return api.Tokens{}, false
	}
	return t, true
}

// obtain liefert gültige Tokens. rejected ist das Token, mit dem fn einen
// Auth-Fehler bekam (sonst nil).
func (m *Manager) obtain(ctx context.Context, rejected *api.Tokens) (api.Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locked {
		return api.Tokens{}, api.ErrBadCredentials
	}

	afterAuthFailure := rejected != nil
	same := func(a api.Tokens) bool { return afterAuthFailure && a.FF == rejected.FF && a.WAPI == rejected.WAPI }
	if m.valid(m.tokens) && !same(m.tokens) {
		return m.tokens, nil // z. B. von einem parallelen Aufruf bereits erneuert
	}
	if afterAuthFailure {
		m.tokens = api.Tokens{}
	}

	stored, haveStored := m.cached()
	if haveStored && m.valid(stored) && !same(stored) {
		m.tokens = stored
		return stored, nil
	}

	if !afterAuthFailure {
		refresh := stored.Refresh
		if !haveStored {
			refresh = m.tokens.Refresh
		}
		signOut := stored.AutoSignOutAt
		if !haveStored {
			signOut = m.tokens.AutoSignOutAt
		}
		if refresh != "" && m.now().Before(signOut) {
			t, err := m.auth.Refresh(ctx, refresh)
			if err == nil {
				return m.adopt(t), nil
			}
			if ctx.Err() != nil {
				return api.Tokens{}, ctx.Err()
			}
			// Anderer Prozess war evtl. schneller.
			if again, ok := m.cached(); ok && m.valid(again) && again.Refresh != refresh {
				m.tokens = again
				return again, nil
			}
		}
	}
	return m.login(ctx)
}

func (m *Manager) adopt(t api.Tokens) api.Tokens {
	m.tokens = t
	_ = m.store.SaveTokens(t)
	return t
}

func (m *Manager) login(ctx context.Context) (api.Tokens, error) {
	c, err := m.store.Credentials()
	if err != nil {
		return api.Tokens{}, err
	}
	t, err := m.auth.Login(ctx, c.Email, c.Password)
	if err != nil {
		if errors.Is(err, api.ErrBadCredentials) {
			m.locked = true
		}
		return api.Tokens{}, err
	}
	return m.adopt(t), nil
}
