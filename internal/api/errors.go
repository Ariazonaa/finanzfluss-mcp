package api

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// ErrBadCredentials wird zurückgegeben, wenn die Anmeldung abgelehnt wurde.
	ErrBadCredentials = errors.New("Zugangsdaten falsch, `finanzfluss-mcp login` ausführen")
	// ErrAuth bedeutet: Tokens fehlen, sind ungültig oder abgelaufen.
	ErrAuth = errors.New("nicht angemeldet oder Sitzung abgelaufen")
	// ErrOTPRequired bedeutet: das Konto verlangt eine Zwei-Faktor-Anmeldung.
	ErrOTPRequired = errors.New("Zwei-Faktor-Anmeldung wird noch nicht unterstützt")
)

const maxSnippet = 200

// HTTPError beschreibt eine unerwartete HTTP-Antwort. Snippet ist bereinigt
// (ohne Tokens, einzeilig) und höchstens 200 Zeichen lang.
type HTTPError struct {
	Status  int
	Snippet string
}

func (e *HTTPError) Error() string {
	if e.Snippet == "" {
		return fmt.Sprintf("unerwartete Antwort der API (HTTP %d)", e.Status)
	}
	return fmt.Sprintf("unerwartete Antwort der API (HTTP %d): %s", e.Status, e.Snippet)
}

var (
	jwtRe          = regexp.MustCompile(`eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	refreshParamRe = regexp.MustCompile(`refresh_token=[^&\s"']*`)
)

// redact entfernt JWTs und den Wert von refresh_token= aus s.
func redact(s string) string {
	s = refreshParamRe.ReplaceAllString(s, "refresh_token=[entfernt]")
	return jwtRe.ReplaceAllString(s, "[Token entfernt]")
}

// newHTTPError bereinigt den Antwortkörper zu einem kurzen Snippet.
func newHTTPError(status int, body []byte) *HTTPError {
	s := strings.Join(strings.Fields(redact(string(body))), " ")
	if len(s) > maxSnippet {
		s = s[:maxSnippet]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return &HTTPError{Status: status, Snippet: s}
}
