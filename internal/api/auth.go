package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Tokens sind die Sitzungstokens der Anmeldung.
type Tokens struct {
	FF, WAPI, Refresh string
	AutoSignOutAt     time.Time
}

type tokenResponse struct {
	FF            string `json:"ffAccessToken"`
	WAPI          string `json:"wapiAccessToken"`
	Refresh       string `json:"refreshToken"`
	AutoSignOutAt string `json:"autoSignOutAt"`
}

func parseTokens(status int, body []byte) (Tokens, error) {
	var r tokenResponse
	if err := json.Unmarshal(body, &r); err != nil {
		// Kein Körper im Fehler: er enthält die Tokens.
		return Tokens{}, &HTTPError{Status: status, Snippet: "Anmeldeantwort nicht lesbar"}
	}
	if r.FF == "" {
		if strings.Contains(strings.ToLower(string(body)), "otp") {
			return Tokens{}, ErrOTPRequired
		}
		return Tokens{}, errors.New("Anmeldeantwort ohne Zugriffstoken")
	}
	t := Tokens{FF: r.FF, WAPI: r.WAPI, Refresh: r.Refresh}
	if r.AutoSignOutAt != "" {
		at, err := time.Parse(time.RFC3339, r.AutoSignOutAt)
		if err != nil {
			return Tokens{}, errors.New("Anmeldeantwort mit ungültigem autoSignOutAt")
		}
		t.AutoSignOutAt = at
	}
	return t, nil
}

// Login meldet mit E-Mail und Passwort an (POST v3/auth/login).
func (c *Client) Login(ctx context.Context, email, password string) (Tokens, error) {
	body := map[string]string{"email": email, "password": password}
	status, b, err := c.do(ctx, http.MethodPost, "v3/auth/login", nil, nil, body)
	if err != nil {
		return Tokens{}, err
	}
	if status == http.StatusOK || status == http.StatusCreated {
		return parseTokens(status, b)
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
		return Tokens{}, ErrBadCredentials
	}
	return Tokens{}, newHTTPError(status, b)
}

// Refresh erneuert die Tokens (POST v2/auth/refreshAuth?refresh_token=...).
// Der Token steht nur in der Query, es gibt keinen Authorization-Header.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	q := url.Values{"refresh_token": {refreshToken}}
	status, b, err := c.do(ctx, http.MethodPost, "v2/auth/refreshAuth", q, nil, nil)
	if err != nil {
		return Tokens{}, err
	}
	if status < 200 || status > 299 {
		return Tokens{}, apiError(status, b)
	}
	return parseTokens(status, b)
}
