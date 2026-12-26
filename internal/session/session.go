// Package session verwaltet Tokens: gültige Tokens liefern, bei Bedarf
// erneuern oder neu anmelden, bei Auth-Fehlern einmal wiederholen, nach
// falschen Zugangsdaten sperren und nach anderen Fehlschlägen eine Weile
// keinen neuen Login versuchen.
package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
)

// expirySkew: Tokens gelten als abgelaufen, wenn exp in weniger als dieser Zeit erreicht ist.
const expirySkew = 2 * time.Minute

// loginBackoff: Mindestabstand zwischen zwei Logins nach einem Fehlschlag.
const loginBackoff = 5 * time.Minute

var errCredentialsChanged = errors.New("Zugangsdaten wurden gerade geändert, bitte noch einmal versuchen")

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

	// Sperre nach falschen Zugangsdaten. Sie fällt, sobald im Store andere
	// Zugangsdaten oder andere Tokens liegen (`finanzfluss-mcp login`).
	locked        bool
	lockedFP      [sha256.Size]byte // Fingerabdruck der abgelehnten Zugangsdaten, nie Klartext
	lockedRefresh string            // Refresh-Token im Store zum Zeitpunkt der Sperre

	loginFF  string    // ff-Token des letzten eigenen Logins
	retryAt  time.Time // vorher kein neuer Login
	retryErr error     // Fehler, der bis retryAt statt eines Logins zurückkommt

	refreshRetryAt time.Time // vorher kein neuer Refresh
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
// Lehnt fn auch frisch angemeldete Tokens ab, folgt für loginBackoff kein
// weiterer Login.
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
	err = fn(t)
	if errors.Is(err, api.ErrAuth) {
		m.rejectedAfterLogin(t)
	}
	return err
}

// rejectedAfterLogin startet die Wartezeit, wenn fn Tokens aus dem letzten
// eigenen Login abgelehnt hat: ein weiterer Login würde nichts ändern.
func (m *Manager) rejectedAfterLogin(t api.Tokens) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.FF != "" && t.FF == m.loginFF {
		m.backoff(api.ErrAuth)
	}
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
	if err != nil {
		log.Printf("Tokens konnten nicht gelesen werden: %v", err)
		return api.Tokens{}, false
	}
	if !ok {
		return api.Tokens{}, false
	}
	return t, true
}

// credentials liest die Zugangsdaten aus dem Store. Fehlende Zugangsdaten
// sind ein normaler Zustand, andere Fehler werden protokolliert.
func (m *Manager) credentials() (creds.Credentials, error) {
	c, err := m.store.Credentials()
	if err != nil && !errors.Is(err, creds.ErrNoCredentials) {
		log.Printf("Zugangsdaten konnten nicht gelesen werden: %v", err)
	}
	return c, err
}

func fingerprint(c creds.Credentials) [sha256.Size]byte {
	return sha256.Sum256([]byte(c.Email + "\x00" + c.Password))
}

// obtain liefert gültige Tokens. rejected ist das Token, mit dem fn einen
// Auth-Fehler bekam (sonst nil).
func (m *Manager) obtain(ctx context.Context, rejected *api.Tokens) (api.Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locked {
		c, err := m.credentials()
		if err != nil {
			return api.Tokens{}, err
		}
		stored, _ := m.cached()
		if fingerprint(c) == m.lockedFP && stored.Refresh == m.lockedRefresh {
			return api.Tokens{}, api.ErrBadCredentials
		}
		m.locked = false // `login` wurde neu ausgeführt: einen Versuch erlauben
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

	// Vor Refresh oder Login: Nach `logout` nichts erneuern und nichts
	// zurück in den Schlüsselbund schreiben.
	c, err := m.credentials()
	if err != nil {
		if errors.Is(err, creds.ErrNoCredentials) {
			m.tokens = api.Tokens{}
		}
		return api.Tokens{}, err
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
		if refresh != "" && m.now().Before(signOut) && !m.now().Before(m.refreshRetryAt) {
			t, err := m.auth.Refresh(ctx, refresh)
			if err == nil {
				return m.adopt(c, t)
			}
			if ctx.Err() != nil {
				return api.Tokens{}, ctx.Err()
			}
			// Hat die API geantwortet (5xx, Token abgelehnt), wartet auch der Refresh.
			// Ohne Antwort (Netz weg) darf ihn der nächste Aufruf wiederholen.
			var he *api.HTTPError
			if errors.As(err, &he) || errors.Is(err, api.ErrAuth) {
				m.refreshRetryAt = m.now().Add(loginBackoff)
			}
			// Anderer Prozess war evtl. schneller.
			if again, ok := m.cached(); ok && m.valid(again) && again.Refresh != refresh {
				m.tokens = again
				return again, nil
			}
		}
	}
	return m.login(ctx, c)
}

// adopt übernimmt Tokens, die mit den Zugangsdaten c geholt wurden. Während der
// Anfrage kann ein anderer Prozess `logout` oder `login` ausgeführt haben: Dann
// werden die Tokens verworfen, statt den Store damit zu überschreiben.
func (m *Manager) adopt(c creds.Credentials, t api.Tokens) (api.Tokens, error) {
	m.tokens = api.Tokens{}
	switch cur, err := m.credentials(); {
	case err != nil:
		return api.Tokens{}, err
	case cur != c:
		return api.Tokens{}, errCredentialsChanged
	}
	if err := m.store.SaveTokens(t); err != nil {
		log.Printf("Tokens konnten nicht gespeichert werden: %v", err)
	}
	// `logout` löscht zuerst die Zugangsdaten, dann die Tokens. Fehlen sie erst
	// jetzt, können die eben geschriebenen Tokens übrig geblieben sein.
	if _, err := m.credentials(); errors.Is(err, creds.ErrNoCredentials) {
		if err := m.store.DeleteAll(); err != nil {
			log.Printf("Tokens konnten nach logout nicht entfernt werden: %v", err)
		}
		return api.Tokens{}, err
	}
	m.tokens = t
	return t, nil
}

// backoff verhindert für loginBackoff weitere Logins; bis dahin kommt err zurück.
func (m *Manager) backoff(err error) {
	m.retryAt = m.now().Add(loginBackoff)
	m.retryErr = fmt.Errorf("%w (nächster Anmeldeversuch frühestens um %s Uhr)", err, m.retryAt.Local().Format("15:04"))
}

func (m *Manager) login(ctx context.Context, c creds.Credentials) (api.Tokens, error) {
	if m.now().Before(m.retryAt) {
		return api.Tokens{}, m.retryErr
	}
	t, err := m.auth.Login(ctx, c.Email, c.Password)
	if err != nil {
		switch {
		case errors.Is(err, api.ErrBadCredentials):
			m.locked = true
			m.lockedFP = fingerprint(c)
			stored, _ := m.cached()
			m.lockedRefresh = stored.Refresh
		case ctx.Err() == nil:
			m.backoff(err)
		}
		return api.Tokens{}, err
	}
	m.retryAt, m.retryErr = time.Time{}, nil
	m.loginFF = t.FF
	return m.adopt(c, t)
}
