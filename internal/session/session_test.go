package session

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
)

var base = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func fakeJWT(exp time.Time, id int) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"jti":%d}`, exp.Unix(), id)))
	return h + "." + p + ".sig"
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type fakeAuth struct {
	mu        sync.Mutex
	clk       *clock
	logins    int
	refreshes int
	loginErr  error
	used      map[string]bool
	seq       int
}

func (f *fakeAuth) issue() api.Tokens {
	f.seq++
	now := f.clk.Now()
	return api.Tokens{
		FF:            fakeJWT(now.Add(time.Hour), f.seq),
		WAPI:          fakeJWT(now.Add(time.Hour), f.seq),
		Refresh:       fmt.Sprintf("refresh-%d", f.seq),
		AutoSignOutAt: now.Add(24 * time.Hour),
	}
}

func (f *fakeAuth) Login(ctx context.Context, email, password string) (api.Tokens, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins++
	if f.loginErr != nil {
		return api.Tokens{}, f.loginErr
	}
	return f.issue(), nil
}

func (f *fakeAuth) Refresh(ctx context.Context, r string) (api.Tokens, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes++
	if f.used == nil {
		f.used = map[string]bool{}
	}
	if f.used[r] {
		return api.Tokens{}, api.ErrAuth
	}
	f.used[r] = true
	return f.issue(), nil
}

func setup(t *testing.T) (*fakeAuth, creds.Store, *clock, *Manager) {
	t.Helper()
	clk := &clock{t: base}
	fa := &fakeAuth{clk: clk}
	st := creds.NewMemory()
	if err := st.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	return fa, st, clk, New(fa, st, clk.Now)
}

func noop(api.Tokens) error { return nil }

func TestFirstCallLogsIn(t *testing.T) {
	fa, st, _, m := setup(t)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if fa.logins != 1 {
		t.Fatalf("logins = %d", fa.logins)
	}
	if _, ok, _ := st.LoadTokens(); !ok {
		t.Fatal("Tokens nicht gespeichert")
	}
}

func TestUsesCachedTokens(t *testing.T) {
	fa, st, clk, m := setup(t)
	_ = st.SaveTokens(fa.issue())
	_ = clk
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if fa.logins != 0 || fa.refreshes != 0 {
		t.Fatalf("logins=%d refreshes=%d", fa.logins, fa.refreshes)
	}
}

func TestRefreshWhenWAPIExpires(t *testing.T) {
	fa, _, clk, m := setup(t)
	_ = m.Do(context.Background(), noop)
	clk.Add(59 * time.Minute)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if fa.logins != 1 || fa.refreshes != 1 {
		t.Fatalf("logins=%d refreshes=%d", fa.logins, fa.refreshes)
	}
}

func TestLoginAfterAutoSignOut(t *testing.T) {
	fa, _, clk, m := setup(t)
	_ = m.Do(context.Background(), noop)
	clk.Add(24*time.Hour + time.Minute)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if fa.logins != 2 || fa.refreshes != 0 {
		t.Fatalf("logins=%d refreshes=%d", fa.logins, fa.refreshes)
	}
}

func TestRetryOnceOnErrAuth(t *testing.T) {
	fa, _, _, m := setup(t)
	calls := 0
	err := m.Do(context.Background(), func(api.Tokens) error {
		calls++
		if calls == 1 {
			return api.ErrAuth
		}
		return nil
	})
	if err != nil || calls != 2 || fa.logins != 2 {
		t.Fatalf("err=%v calls=%d logins=%d", err, calls, fa.logins)
	}

	calls = 0
	err = m.Do(context.Background(), func(api.Tokens) error { calls++; return api.ErrAuth })
	if !errors.Is(err, api.ErrAuth) || calls != 2 || fa.logins != 3 {
		t.Fatalf("err=%v calls=%d logins=%d", err, calls, fa.logins)
	}
}

func TestBadCredentialsLocks(t *testing.T) {
	fa, _, _, m := setup(t)
	fa.loginErr = api.ErrBadCredentials
	for i := 0; i < 3; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrBadCredentials) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 1 {
		t.Fatalf("logins = %d", fa.logins)
	}
}

func TestOTPRequiredDoesNotLock(t *testing.T) {
	fa, _, clk, m := setup(t)
	fa.loginErr = api.ErrOTPRequired
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrOTPRequired) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 1 { // zweiter Aufruf innerhalb der Wartezeit
		t.Fatalf("logins = %d", fa.logins)
	}
	clk.Add(loginBackoff)
	if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrOTPRequired) {
		t.Fatalf("nach Wartezeit: %v", err)
	}
	if fa.logins != 2 {
		t.Fatalf("logins = %d, nicht gesperrt erwartet", fa.logins)
	}
}

func TestNoCredentialsPassedThrough(t *testing.T) {
	clk := &clock{t: base}
	fa := &fakeAuth{clk: clk}
	m := New(fa, creds.NewMemory(), clk.Now)
	if err := m.Do(context.Background(), noop); !errors.Is(err, creds.ErrNoCredentials) {
		t.Fatalf("err = %v", err)
	}
	if fa.logins != 0 {
		t.Fatalf("logins = %d", fa.logins)
	}
}

func TestConcurrentProcessRefresh(t *testing.T) {
	fa, st, clk, a := setup(t)
	b := New(fa, st, clk.Now)
	if err := b.Do(context.Background(), noop); err != nil { // B hat Stand im Speicher
		t.Fatal(err)
	}
	clk.Add(59 * time.Minute)
	if err := a.Do(context.Background(), noop); err != nil { // A refresht
		t.Fatal(err)
	}
	var got api.Tokens
	if err := b.Do(context.Background(), func(tk api.Tokens) error { got = tk; return nil }); err != nil {
		t.Fatal(err)
	}
	stored, _, _ := st.LoadTokens()
	if got.Refresh != stored.Refresh {
		t.Fatalf("B nutzt nicht die Tokens aus dem Store")
	}
	if fa.logins != 1 || fa.refreshes != 1 {
		t.Fatalf("logins=%d refreshes=%d", fa.logins, fa.refreshes)
	}
}

func TestConcurrentErrAuthSingleLogin(t *testing.T) {
	fa, _, _, m := setup(t)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	var failed sync.WaitGroup
	failed.Add(2)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			first := true
			errs[i] = m.Do(context.Background(), func(api.Tokens) error {
				if first {
					first = false
					failed.Done()
					failed.Wait() // beide scheitern, bevor einer wiederholt
					return api.ErrAuth
				}
				return nil
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Do %d: %v", i, err)
		}
	}
	if fa.logins != 2 {
		t.Fatalf("logins = %d, erwartet 2 (1 erster + 1 zusätzlicher)", fa.logins)
	}
}

func TestNewCredentialsUnlock(t *testing.T) {
	fa, st, _, m := setup(t)
	fa.loginErr = api.ErrBadCredentials
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrBadCredentials) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	// Unveränderte Zugangsdaten (z. B. Umgebungsvariablen): gesperrt, kein Login.
	_ = st.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "pw"})
	if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrBadCredentials) || fa.logins != 1 {
		t.Fatalf("err=%v logins=%d", err, fa.logins)
	}

	// Wieder falsch: genau ein Versuch, dann erneut gesperrt.
	_ = st.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "pw2"})
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrBadCredentials) {
			t.Fatalf("pw2 Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 2 {
		t.Fatalf("logins = %d, erwartet 2", fa.logins)
	}

	// login mit neuem Passwort: genau ein weiterer Login, Erfolg.
	fa.loginErr = nil
	_ = st.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "pw3"})
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); err != nil {
			t.Fatalf("pw3 Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 3 {
		t.Fatalf("logins = %d, erwartet 3", fa.logins)
	}
}

func TestLockedStoreWithoutCredentials(t *testing.T) {
	fa, st, _, m := setup(t)
	fa.loginErr = api.ErrBadCredentials
	_ = m.Do(context.Background(), noop)
	_ = st.DeleteAll()
	if err := m.Do(context.Background(), noop); !errors.Is(err, creds.ErrNoCredentials) || fa.logins != 1 {
		t.Fatalf("err=%v logins=%d", err, fa.logins)
	}
}

func TestLogin403DoesNotLock(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`<html><body>Attention Required</body></html>`))
	}))
	defer srv.Close()
	clk := &clock{t: base}
	st := creds.NewMemory()
	_ = st.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "pw"})
	m := New(api.New(srv.URL, "ua"), st, clk.Now)

	err := m.Do(context.Background(), noop)
	var he *api.HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusForbidden || errors.Is(err, api.ErrBadCredentials) {
		t.Fatalf("err = %v", err)
	}
	clk.Add(loginBackoff)
	err = m.Do(context.Background(), noop)
	if !errors.As(err, &he) || errors.Is(err, api.ErrBadCredentials) || hits.Load() != 2 {
		t.Fatalf("err=%v hits=%d (gesperrt?)", err, hits.Load())
	}
}

func TestLoginBackoffOnPersistentErrAuth(t *testing.T) {
	fa, _, clk, m := setup(t)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	reject := func(api.Tokens) error { return api.ErrAuth }
	for i := 0; i < 5; i++ {
		if err := m.Do(context.Background(), reject); !errors.Is(err, api.ErrAuth) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
		clk.Add(time.Minute - time.Second)
	}
	if fa.logins != 2 {
		t.Fatalf("logins = %d, erwartet 2 (1 erster + 1 zusätzlicher)", fa.logins)
	}
	clk.Add(loginBackoff)
	for i := 0; i < 3; i++ {
		if err := m.Do(context.Background(), reject); !errors.Is(err, api.ErrAuth) {
			t.Fatalf("nach Wartezeit, Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 3 {
		t.Fatalf("logins = %d, erwartet 3", fa.logins)
	}
}

func TestLoginBackoffAfterFailedLogin(t *testing.T) {
	fa, _, clk, m := setup(t)
	fa.loginErr = &api.HTTPError{Status: 503}
	for i := 0; i < 4; i++ {
		var he *api.HTTPError
		if err := m.Do(context.Background(), noop); !errors.As(err, &he) || he.Status != 503 {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 1 {
		t.Fatalf("logins = %d", fa.logins)
	}
	clk.Add(loginBackoff - time.Second)
	_ = m.Do(context.Background(), noop)
	if fa.logins != 1 {
		t.Fatalf("logins = %d vor Ablauf der Wartezeit", fa.logins)
	}
	clk.Add(time.Second)
	fa.loginErr = nil
	if err := m.Do(context.Background(), noop); err != nil || fa.logins != 2 {
		t.Fatalf("err=%v logins=%d", err, fa.logins)
	}
}

func TestLogoutStopsRunningServer(t *testing.T) {
	fa, st, clk, m := setup(t)
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	_ = st.DeleteAll() // logout aus einem anderen Prozess
	clk.Add(59 * time.Minute)
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, creds.ErrNoCredentials) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	if fa.refreshes != 0 || fa.logins != 1 {
		t.Fatalf("refreshes=%d logins=%d", fa.refreshes, fa.logins)
	}
	if _, ok, _ := st.LoadTokens(); ok {
		t.Fatal("Tokens wieder in den Store geschrieben")
	}
	if _, err := st.Credentials(); !errors.Is(err, creds.ErrNoCredentials) {
		t.Fatalf("Credentials: %v", err)
	}
}

type failingStore struct {
	creds.Store
	saveErr, loadErr error
}

func (f failingStore) SaveTokens(api.Tokens) error { return f.saveErr }
func (f failingStore) LoadTokens() (api.Tokens, bool, error) {
	if f.loadErr != nil {
		return api.Tokens{}, false, f.loadErr
	}
	return f.Store.LoadTokens()
}

func TestStoreErrorsAreLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	clk := &clock{t: base}
	fa := &fakeAuth{clk: clk}
	inner := creds.NewMemory()
	_ = inner.SaveCredentials(creds.Credentials{Email: "a@example.invalid", Password: "geheim-pw"})
	st := failingStore{Store: inner, saveErr: errors.New("schreiben kaputt"), loadErr: errors.New("lesen kaputt")}
	m := New(fa, st, clk.Now)
	var got api.Tokens
	if err := m.Do(context.Background(), func(tk api.Tokens) error { got = tk; return nil }); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "schreiben kaputt") || !strings.Contains(out, "lesen kaputt") {
		t.Fatalf("Log = %q", out)
	}
	for _, s := range []string{got.FF, got.WAPI, got.Refresh, "geheim-pw"} {
		if strings.Contains(out, s) {
			t.Fatalf("Log enthält Geheimnis: %q", out)
		}
	}
}

func TestLockLiftedByNewStoredTokens(t *testing.T) {
	fa, st, _, m := setup(t)
	fa.loginErr = api.ErrBadCredentials
	_ = m.Do(context.Background(), noop)
	// login mit denselben Zugangsdaten war erfolgreich und hat Tokens abgelegt.
	fa.loginErr = nil
	_ = st.SaveTokens(fa.issue())
	if err := m.Do(context.Background(), noop); err != nil {
		t.Fatal(err)
	}
	if fa.logins != 1 {
		t.Fatalf("logins = %d", fa.logins)
	}
}
