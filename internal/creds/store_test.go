package creds

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/zalando/go-keyring"
)

func sampleTokens() api.Tokens {
	return api.Tokens{
		FF:            "ff-" + strings.Repeat("a", 1500),
		WAPI:          "wapi-" + strings.Repeat("b", 1500),
		Refresh:       "refresh-" + strings.Repeat("c", 1500),
		AutoSignOutAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestKeyringRoundTrip(t *testing.T) {
	keyring.MockInit()
	s := NewKeyring()
	c := Credentials{Email: "test@example.invalid", Password: "geheim"}
	tk := sampleTokens()
	if err := s.SaveCredentials(c); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTokens(tk); err != nil {
		t.Fatal(err)
	}
	got, err := s.Credentials()
	if err != nil || got != c {
		t.Fatalf("Credentials = %v, %v", got, err)
	}
	gt, ok, err := s.LoadTokens()
	if err != nil || !ok {
		t.Fatalf("LoadTokens ok=%v err=%v", ok, err)
	}
	if gt.FF != tk.FF || gt.WAPI != tk.WAPI || gt.Refresh != tk.Refresh || !gt.AutoSignOutAt.Equal(tk.AutoSignOutAt) {
		t.Fatalf("tokens differ")
	}
	for _, k := range []string{"credentials", "token-ff", "token-wapi", "token-refresh", "token-signout"} {
		if _, err := keyring.Get("finanzfluss-mcp", k); err != nil {
			t.Errorf("entry %s: %v", k, err)
		}
	}
}

func TestEachEntryUnder2560Bytes(t *testing.T) {
	keyring.MockInit()
	s := NewKeyring()
	_ = s.SaveCredentials(Credentials{Email: "a@example.invalid", Password: "x"})
	if err := s.SaveTokens(sampleTokens()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"credentials", "token-ff", "token-wapi", "token-refresh", "token-signout"} {
		v, err := keyring.Get("finanzfluss-mcp", k)
		if err != nil {
			t.Fatal(err)
		}
		if len(v) >= 2560 {
			t.Errorf("%s: %d bytes", k, len(v))
		}
	}
}

func TestNoCredentials(t *testing.T) {
	keyring.MockInit()
	s := NewKeyring()
	if _, err := s.Credentials(); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v", err)
	}
	_, ok, err := s.LoadTokens()
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestPartialAndMalformedTokensAreMissing(t *testing.T) {
	keyring.MockInit()
	s := NewKeyring()
	_ = keyring.Set("finanzfluss-mcp", "token-ff", "x")
	if _, ok, err := s.LoadTokens(); ok || err != nil {
		t.Fatalf("partial: ok=%v err=%v", ok, err)
	}
	_ = s.SaveTokens(sampleTokens())
	_ = keyring.Set("finanzfluss-mcp", "token-signout", "kein-datum")
	if _, ok, err := s.LoadTokens(); ok || err != nil {
		t.Fatalf("malformed: ok=%v err=%v", ok, err)
	}
}

func TestEnvWins(t *testing.T) {
	keyring.MockInit()
	t.Setenv("FINANZFLUSS_EMAIL", "env@example.invalid")
	t.Setenv("FINANZFLUSS_PASSWORD", "envpw")
	s := FromEnvOrKeyring()
	c, err := s.Credentials()
	if err != nil || c.Email != "env@example.invalid" || c.Password != "envpw" {
		t.Fatalf("got %v %v", c, err)
	}
	if err := s.SaveTokens(sampleTokens()); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get("finanzfluss-mcp", "token-ff"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("keyring touched: %v", err)
	}
	if _, ok, _ := s.LoadTokens(); !ok {
		t.Fatal("memory tokens missing")
	}
	if err := s.DeleteAll(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.LoadTokens(); ok {
		t.Fatal("tokens survived DeleteAll")
	}
}

func TestOnlyOneEnvFallsBackToKeyring(t *testing.T) {
	keyring.MockInit()
	t.Setenv("FINANZFLUSS_EMAIL", "env@example.invalid")
	t.Setenv("FINANZFLUSS_PASSWORD", "")
	if _, err := FromEnvOrKeyring().Credentials(); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteAll(t *testing.T) {
	keyring.MockInit()
	s := NewKeyring()
	_ = s.SaveCredentials(Credentials{Email: "a@example.invalid", Password: "x"})
	_ = s.SaveTokens(sampleTokens())
	if err := s.DeleteAll(); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAll(); err != nil {
		t.Fatalf("second DeleteAll: %v", err)
	}
	if _, err := s.Credentials(); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v", err)
	}
	if _, ok, _ := s.LoadTokens(); ok {
		t.Fatal("tokens remain")
	}
}

func TestMemoryStore(t *testing.T) {
	s := NewMemory()
	if _, err := s.Credentials(); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v", err)
	}
	_ = s.SaveCredentials(Credentials{Email: "a@example.invalid", Password: "x"})
	if c, err := s.Credentials(); err != nil || c.Email != "a@example.invalid" {
		t.Fatalf("%v %v", c, err)
	}
}
