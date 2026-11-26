package session

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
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
	if !errors.Is(err, api.ErrAuth) || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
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
	fa, _, _, m := setup(t)
	fa.loginErr = api.ErrOTPRequired
	for i := 0; i < 2; i++ {
		if err := m.Do(context.Background(), noop); !errors.Is(err, api.ErrOTPRequired) {
			t.Fatalf("Aufruf %d: %v", i, err)
		}
	}
	if fa.logins != 2 {
		t.Fatalf("logins = %d", fa.logins)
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
