// Package creds speichert Zugangsdaten und Sitzungs-Token im Schlüsselbund
// des Betriebssystems oder, bei gesetzten Umgebungsvariablen, nur im Speicher.
package creds

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/zalando/go-keyring"
)

const (
	service = "finanzfluss-mcp"

	entryCredentials = "credentials"
	entryFF          = "token-ff"
	entryWAPI        = "token-wapi"
	entryRefresh     = "token-refresh"
	entrySignOut     = "token-signout"
)

// ErrNoCredentials wird zurückgegeben, wenn keine Zugangsdaten vorliegen.
var ErrNoCredentials = errors.New("keine Zugangsdaten – `finanzfluss-mcp login` ausführen oder FINANZFLUSS_EMAIL/FINANZFLUSS_PASSWORD setzen")

// Credentials sind die Anmeldedaten des Nutzers.
type Credentials struct {
	Email, Password string
}

// Store speichert Zugangsdaten und Token.
type Store interface {
	Credentials() (Credentials, error)
	SaveCredentials(Credentials) error
	LoadTokens() (api.Tokens, bool, error)
	SaveTokens(api.Tokens) error
	DeleteAll() error
}

// FromEnvOrKeyring liefert einen Speicher-Store, wenn FINANZFLUSS_EMAIL und
// FINANZFLUSS_PASSWORD beide gesetzt sind, sonst den Schlüsselbund-Store.
func FromEnvOrKeyring() Store {
	email, password := os.Getenv("FINANZFLUSS_EMAIL"), os.Getenv("FINANZFLUSS_PASSWORD")
	if email != "" && password != "" {
		m := &memoryStore{}
		m.creds = &Credentials{Email: email, Password: password}
		return m
	}
	return NewKeyring()
}

// ---- Schlüsselbund ----

type keyringStore struct{}

// NewKeyring liefert einen Store auf dem Schlüsselbund des Betriebssystems.
func NewKeyring() Store { return keyringStore{} }

func (keyringStore) Credentials() (Credentials, error) {
	raw, err := keyring.Get(service, entryCredentials)
	if errors.Is(err, keyring.ErrNotFound) {
		return Credentials{}, ErrNoCredentials
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("Schlüsselbund lesen: %w", err)
	}
	var c struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.Email == "" || c.Password == "" {
		return Credentials{}, ErrNoCredentials
	}
	return Credentials{Email: c.Email, Password: c.Password}, nil
}

func (keyringStore) SaveCredentials(c Credentials) error {
	b, err := json.Marshal(struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}{c.Email, c.Password})
	if err != nil {
		return err
	}
	if err := keyring.Set(service, entryCredentials, string(b)); err != nil {
		return fmt.Errorf("Schlüsselbund schreiben: %w", err)
	}
	return nil
}

func (keyringStore) LoadTokens() (api.Tokens, bool, error) {
	var vals [4]string
	for i, name := range []string{entryFF, entryWAPI, entryRefresh, entrySignOut} {
		v, err := keyring.Get(service, name)
		if errors.Is(err, keyring.ErrNotFound) {
			return api.Tokens{}, false, nil
		}
		if err != nil {
			return api.Tokens{}, false, fmt.Errorf("Schlüsselbund lesen: %w", err)
		}
		vals[i] = v
	}
	at, err := time.Parse(time.RFC3339, vals[3])
	if err != nil {
		return api.Tokens{}, false, nil
	}
	return api.Tokens{FF: vals[0], WAPI: vals[1], Refresh: vals[2], AutoSignOutAt: at}, true, nil
}

func (keyringStore) SaveTokens(t api.Tokens) error {
	entries := []struct{ name, val string }{
		{entryFF, t.FF},
		{entryWAPI, t.WAPI},
		{entryRefresh, t.Refresh},
		{entrySignOut, t.AutoSignOutAt.Format(time.RFC3339)},
	}
	for _, e := range entries {
		if err := keyring.Set(service, e.name, e.val); err != nil {
			return fmt.Errorf("Schlüsselbund schreiben: %w", err)
		}
	}
	return nil
}

func (keyringStore) DeleteAll() error {
	for _, name := range []string{entryCredentials, entryFF, entryWAPI, entryRefresh, entrySignOut} {
		if err := keyring.Delete(service, name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("Schlüsselbund löschen: %w", err)
		}
	}
	return nil
}

// ---- Speicher ----

type memoryStore struct {
	mu     sync.Mutex
	creds  *Credentials
	tokens *api.Tokens
}

// NewMemory liefert einen reinen Speicher-Store (nebenläufig nutzbar).
func NewMemory() Store { return &memoryStore{} }

func (m *memoryStore) Credentials() (Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.creds == nil {
		return Credentials{}, ErrNoCredentials
	}
	return *m.creds, nil
}

func (m *memoryStore) SaveCredentials(c Credentials) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.creds = &c
	return nil
}

func (m *memoryStore) LoadTokens() (api.Tokens, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tokens == nil {
		return api.Tokens{}, false, nil
	}
	return *m.tokens, true, nil
}

func (m *memoryStore) SaveTokens(t api.Tokens) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens = &t
	return nil
}

func (m *memoryStore) DeleteAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.creds, m.tokens = nil, nil
	return nil
}
