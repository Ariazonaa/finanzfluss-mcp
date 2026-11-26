package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
	"github.com/zalando/go-keyring"
)

type fakeAuth struct {
	tokens   api.Tokens
	err      error
	calls    int
	password string
}

func (f *fakeAuth) Login(ctx context.Context, email, password string) (api.Tokens, error) {
	f.calls++
	f.password = password
	return f.tokens, f.err
}

func (f *fakeAuth) Refresh(ctx context.Context, refresh string) (api.Tokens, error) {
	return api.Tokens{}, errors.New("nicht erwartet")
}

func TestUnknownCommandExit2(t *testing.T) {
	if got := run([]string{"gibtsnicht"}); got != 2 {
		t.Fatalf("Exit-Code = %d, erwartet 2", got)
	}
}

func TestHelpExit0(t *testing.T) {
	for _, a := range []string{"help", "-h", "--help"} {
		if got := run([]string{a}); got != 0 {
			t.Fatalf("%s: Exit-Code = %d, erwartet 0", a, got)
		}
	}
}

func TestLoginBadCredentialsSavesNothing(t *testing.T) {
	keyring.MockInit()
	store := creds.NewKeyring()
	a := &fakeAuth{err: api.ErrBadCredentials}
	var out strings.Builder
	code := runLogin(strings.NewReader("max@example.org\n"), &out, func() (string, error) { return "geheim", nil }, a, store)
	if code != 1 {
		t.Fatalf("Exit-Code = %d, erwartet 1", code)
	}
	if _, err := store.Credentials(); err == nil {
		t.Fatal("Zugangsdaten wurden gespeichert")
	}
	if _, ok, _ := store.LoadTokens(); ok {
		t.Fatal("Tokens wurden gespeichert")
	}
}

func TestLoginOTPSavesNothing(t *testing.T) {
	keyring.MockInit()
	store := creds.NewKeyring()
	a := &fakeAuth{err: api.ErrOTPRequired}
	code := runLogin(strings.NewReader("max@example.org\n"), &strings.Builder{}, func() (string, error) { return "geheim", nil }, a, store)
	if code != 1 {
		t.Fatalf("Exit-Code = %d", code)
	}
	if _, err := store.Credentials(); err == nil {
		t.Fatal("Zugangsdaten wurden gespeichert")
	}
}

func TestLoginEmptyInputNoAttempt(t *testing.T) {
	keyring.MockInit()
	a := &fakeAuth{}
	var out strings.Builder
	code := runLogin(strings.NewReader("  \r\n"), &out, func() (string, error) { return "geheim", nil }, a, creds.NewKeyring())
	if code != 1 || a.calls != 0 {
		t.Fatalf("code=%d calls=%d", code, a.calls)
	}
	code = runLogin(strings.NewReader("a@b.de\n"), &out, func() (string, error) { return " \r", nil }, a, creds.NewKeyring())
	if code != 1 || a.calls != 0 {
		t.Fatalf("code=%d calls=%d", code, a.calls)
	}
}

func TestLoginSuccessSaves(t *testing.T) {
	keyring.MockInit()
	store := creds.NewKeyring()
	tok := api.Tokens{FF: "ff", WAPI: "wapi", Refresh: "r", AutoSignOutAt: time.Now().Add(time.Hour).UTC().Truncate(time.Second)}
	a := &fakeAuth{tokens: tok}
	var out strings.Builder
	code := runLogin(strings.NewReader(" max@example.org \r\n"), &out, func() (string, error) { return "geheim\r", nil }, a, store)
	if code != 0 {
		t.Fatalf("Exit-Code = %d", code)
	}
	want := "Angemeldet als max@example.org. Zugangsdaten im Schlüsselbund gespeichert."
	if !strings.Contains(out.String(), want) {
		t.Fatalf("Ausgabe %q enthält %q nicht", out.String(), want)
	}
	c, err := store.Credentials()
	if err != nil || c.Email != "max@example.org" || c.Password != "geheim" {
		t.Fatalf("Zugangsdaten: %+v %v", c, err)
	}
	got, ok, err := store.LoadTokens()
	if err != nil || !ok || got.FF != "ff" {
		t.Fatalf("Tokens: %+v %v %v", got, ok, err)
	}
}

func TestLogoutDeletes(t *testing.T) {
	keyring.MockInit()
	store := creds.NewKeyring()
	_ = store.SaveCredentials(creds.Credentials{Email: "a@b.de", Password: "x"})
	var out strings.Builder
	if code := runLogout(&out, store); code != 0 {
		t.Fatalf("Exit-Code = %d", code)
	}
	if !strings.Contains(out.String(), "Zugangsdaten entfernt.") {
		t.Fatalf("Ausgabe %q", out.String())
	}
	if _, err := store.Credentials(); err == nil {
		t.Fatal("Zugangsdaten noch vorhanden")
	}
}

func TestServeStdoutOnlyProtocol(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "finanzfluss-mcp-test.exe")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("Build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "serve")
	cmd.Env = append(os.Environ(), "FINANZFLUSS_EMAIL=test@example.org", "FINANZFLUSS_PASSWORD=dummy")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	killed := false
	defer func() {
		if !killed {
			_ = cmd.Process.Kill()
		}
	}()

	msgs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}
	for _, m := range msgs {
		if _, err := stdin.Write([]byte(m + "\n")); err != nil {
			t.Fatal(err)
		}
	}

	type result struct {
		tools int
		err   error
	}
	resCh := make(chan result, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var msg struct {
				JSONRPC string `json:"jsonrpc"`
				ID      *int   `json:"id"`
				Result  struct {
					Tools []json.RawMessage `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
				resCh <- result{err: errors.New("keine JSON-RPC-Zeile auf stdout: " + sc.Text())}
				return
			}
			if msg.ID != nil && *msg.ID == 2 {
				resCh <- result{tools: len(msg.Result.Tools)}
				return
			}
		}
		resCh <- result{err: errors.New("stdout vorzeitig beendet")}
	}()

	select {
	case r := <-resCh:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.tools != 8 {
			t.Fatalf("%d Tools, erwartet 8", r.tools)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Zeitüberschreitung beim Warten auf tools/list")
	}

	_ = stdin.Close()
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		killed = true
		if err != nil {
			t.Fatalf("Prozess endete mit Fehler: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Prozess endet nach stdin-EOF nicht")
	}
}

func TestLoginKeepsPasswordSpaces(t *testing.T) {
	keyring.MockInit()
	store := creds.NewKeyring()
	a := &fakeAuth{tokens: api.Tokens{FF: "ff", WAPI: "wapi", Refresh: "r", AutoSignOutAt: time.Now().Add(time.Hour).UTC().Truncate(time.Second)}}
	code := runLogin(strings.NewReader("max@example.org\n"), &strings.Builder{}, func() (string, error) { return "  geh eim \r\n", nil }, a, store)
	if code != 0 {
		t.Fatalf("Exit-Code = %d", code)
	}
	if a.password != "  geh eim " {
		t.Fatalf("Login mit Passwort %q", a.password)
	}
	if c, err := store.Credentials(); err != nil || c.Password != "  geh eim " {
		t.Fatalf("gespeichert: %q %v", c.Password, err)
	}
}

func TestPasswordReaderWarnsWithoutTerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("geheim\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var errOut strings.Builder
	read := passwordReader(f, bufio.NewReader(f), &errOut)
	if !strings.Contains(errOut.String(), "Hinweis: Eingabe ist sichtbar, weil kein Terminal erkannt wurde.") {
		t.Fatalf("stderr = %q", errOut.String())
	}
	pw, err := read()
	if err != nil || pw != "geheim\n" {
		t.Fatalf("pw=%q err=%v", pw, err)
	}
}
