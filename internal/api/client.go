// Package api spricht die interne Finanzfluss-Copilot-API an (nur lesend).
package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponseBytes = 16 << 20

// Client ist ein dünner HTTP-Client für die Finanzfluss-API.
type Client struct {
	BaseURL   string
	UserAgent string
	HTTP      *http.Client
}

// New erzeugt einen Client; baseURL darf mit oder ohne Schrägstrich enden.
// Weiterleitungen werden nie verfolgt: Go würde sonst wapi-authorization, den
// Login-Körper (Passwort) und im Referer die Refresh-URL an das Ziel senden.
// Eine 3xx-Antwort wird zum HTTPError.
func New(baseURL, userAgent string) *Client {
	return &Client{
		BaseURL:   baseURL,
		UserAgent: userAgent,
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// ArrayParam setzt name[]=a&name[]=b.
func ArrayParam(q url.Values, name string, vals ...string) {
	q[name+"[]"] = append([]string(nil), vals...)
}

// do sendet die Anfrage und liefert Status und Körper. Transportfehler werden
// bereinigt zurückgegeben (Go schreibt die volle URL in *url.Error).
func (c *Client) do(ctx context.Context, method, path string, q url.Values, hdr map[string]string, body any) (int, []byte, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("Anfrage nicht kodierbar: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, errors.New("Anfrage nicht erstellbar: " + redact(err.Error()))
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, fmt.Errorf("Anfrage abgebrochen: %w", ctx.Err())
		}
		return 0, nil, errors.New("Anfrage fehlgeschlagen: " + redact(err.Error()))
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return 0, nil, errors.New("Antwort nicht lesbar: " + redact(err.Error()))
	}
	return resp.StatusCode, b, nil
}

// apiError bildet eine Nicht-2xx-Antwort auf einen Fehler ab:
// 401 und 400 mit code 40003 (Authorization-Header fehlt) sind ErrAuth.
// Bei 3xx bleibt der Körper weg (er nennt meist das Weiterleitungsziel).
func apiError(status int, body []byte) error {
	if status >= 300 && status < 400 {
		return &HTTPError{Status: status}
	}
	if status == http.StatusUnauthorized {
		return ErrAuth
	}
	if status == http.StatusBadRequest {
		var e struct {
			Code int `json:"code"`
		}
		if json.Unmarshal(body, &e) == nil && e.Code == 40003 {
			return ErrAuth
		}
	}
	return newHTTPError(status, body)
}

func decode(status int, body []byte, out any) error {
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return newHTTPError(status, body)
	}
	return nil
}

func (c *Client) dataRequest(ctx context.Context, t Tokens, method, path string, q url.Values, body, out any) error {
	hdr := map[string]string{
		"Authorization":      "Bearer " + t.FF,
		"wapi-authorization": "Bearer " + t.WAPI,
	}
	status, b, err := c.do(ctx, method, path, q, hdr, body)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return apiError(status, b)
	}
	return decode(status, b, out)
}

func (c *Client) getJSON(ctx context.Context, t Tokens, path string, q url.Values, out any) error {
	return c.dataRequest(ctx, t, http.MethodGet, path, q, nil, out)
}

func (c *Client) postJSON(ctx context.Context, t Tokens, path string, q url.Values, body, out any) error {
	return c.dataRequest(ctx, t, http.MethodPost, path, q, body, out)
}

// TokenExpiry liest exp aus dem JWT-Payload, ohne die Signatur zu prüfen.
// Ohne exp ist das Ergebnis der Nullwert und kein Fehler.
func TokenExpiry(jwt string) (time.Time, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return time.Time{}, errors.New("kein JWT")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, errors.New("JWT-Payload nicht lesbar")
	}
	var p struct {
		Exp *float64 `json:"exp"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return time.Time{}, errors.New("JWT-Payload nicht lesbar")
	}
	if p.Exp == nil {
		return time.Time{}, nil
	}
	return time.Unix(int64(*p.Exp), 0), nil
}
