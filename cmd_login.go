package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Ariazonaa/finanzfluss-mcp/internal/api"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/creds"
	"github.com/Ariazonaa/finanzfluss-mcp/internal/session"
)

// cmdLogin liest E-Mail und Passwort vom Terminal (oder aus stdin, wenn
// dieses kein Terminal ist) und speichert sie nach erfolgreicher Anmeldung im Schlüsselbund.
func cmdLogin() int {
	br := bufio.NewReader(os.Stdin)
	readPassword := passwordReader(os.Stdin, br, os.Stderr)
	client := api.New(baseURL, userAgent())
	return runLogin(br, os.Stdout, readPassword, client, creds.NewKeyring())
}

// passwordReader liest das Passwort ohne Echo, wenn in ein Terminal ist,
// sonst als Zeile aus br. Im zweiten Fall steht vorab ein Hinweis auf errOut.
func passwordReader(in *os.File, br *bufio.Reader, errOut io.Writer) func() (string, error) {
	fd := int(in.Fd())
	if term.IsTerminal(fd) {
		return func() (string, error) {
			b, err := term.ReadPassword(fd)
			fmt.Fprintln(errOut)
			return string(b), err
		}
	}
	fmt.Fprintln(errOut, "Hinweis: Eingabe ist sichtbar, weil kein Terminal erkannt wurde.")
	return func() (string, error) {
		line, err := br.ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		return line, nil
	}
}

// runLogin führt die Anmeldung aus. Eingabeaufforderungen und Fehler gehen nach stderr,
// die Erfolgsmeldung nach out.
func runLogin(in io.Reader, out io.Writer, readPassword func() (string, error), a session.Authenticator, s creds.Store) int {
	br := bufio.NewReader(in)
	fmt.Fprint(os.Stderr, "E-Mail: ")
	line, err := br.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "E-Mail und Passwort angeben")
		return 1
	}
	email := strings.TrimSpace(line)
	fmt.Fprint(os.Stderr, "Passwort: ")
	pw, err := readPassword()
	if err != nil {
		pw = ""
	}
	// Nur das Zeilenende entfernen: Leerzeichen können Teil des Passworts sein.
	pw = strings.TrimRight(pw, "\r\n")
	if email == "" || strings.TrimSpace(pw) == "" {
		fmt.Fprintln(os.Stderr, "E-Mail und Passwort angeben")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tokens, err := a.Login(ctx, email, pw)
	if err != nil {
		if errors.Is(err, api.ErrOTPRequired) || errors.Is(err, api.ErrBadCredentials) {
			fmt.Fprintln(os.Stderr, err)
		} else {
			fmt.Fprintln(os.Stderr, "Anmeldung fehlgeschlagen:", err)
		}
		return 1
	}
	if err := s.SaveCredentials(creds.Credentials{Email: email, Password: pw}); err != nil {
		fmt.Fprintln(os.Stderr, "Zugangsdaten konnten nicht gespeichert werden:", err)
		return 1
	}
	if err := s.SaveTokens(tokens); err != nil {
		fmt.Fprintln(os.Stderr, "Tokens konnten nicht gespeichert werden:", err)
		return 1
	}
	fmt.Fprintf(out, "Angemeldet als %s. Zugangsdaten im Schlüsselbund gespeichert.\n", email)
	return 0
}

func cmdLogout() int { return runLogout(os.Stdout, creds.NewKeyring()) }

func runLogout(out io.Writer, s creds.Store) int {
	if err := s.DeleteAll(); err != nil {
		fmt.Fprintln(os.Stderr, "Zugangsdaten konnten nicht entfernt werden:", err)
		return 1
	}
	fmt.Fprintln(out, "Zugangsdaten entfernt.")
	return 0
}
