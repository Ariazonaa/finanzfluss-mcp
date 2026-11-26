package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoginSendsJSONAndParsesTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v3/auth/login" {
			t.Errorf("Request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 2 || body["email"] != "a@example.org" || body["password"] != "pw" {
			t.Errorf("Body = %v", body)
		}
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("User-Agent") != "ua" {
			t.Errorf("Header = %v", r.Header)
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"ffAccessToken":"ff","wapiAccessToken":"wapi","refreshToken":"ref","autoSignOutAt":"2026-11-27T15:59:27Z","extra":1}`))
	}))
	defer srv.Close()
	tok, err := New(srv.URL, "ua").Login(context.Background(), "a@example.org", "pw")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 27, 15, 59, 27, 0, time.UTC)
	if tok.FF != "ff" || tok.WAPI != "wapi" || tok.Refresh != "ref" || !tok.AutoSignOutAt.Equal(want) {
		t.Errorf("tok = %+v", tok)
	}
}

func TestLoginWrongPasswordIsBadCredentials(t *testing.T) {
	for _, status := range []int{400, 401, 422} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"code":40100,"title":"Unauthorized","message":"x"}`))
		}))
		_, err := New(srv.URL, "ua").Login(context.Background(), "a@example.org", "bad")
		srv.Close()
		if !errors.Is(err, ErrBadCredentials) {
			t.Errorf("Status %d: err = %v", status, err)
		}
	}
}

func TestLoginServerErrorsAreHTTPError(t *testing.T) {
	for _, status := range []int{429, 500, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))
		_, err := New(srv.URL, "ua").Login(context.Background(), "a", "b")
		srv.Close()
		var he *HTTPError
		if !errors.As(err, &he) || he.Status != status || errors.Is(err, ErrBadCredentials) {
			t.Errorf("Status %d: err = %v", status, err)
		}
	}
}

func TestLoginOTPHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte(`{"otpRequired":true}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "ua").Login(context.Background(), "a", "b")
	if !errors.Is(err, ErrOTPRequired) {
		t.Errorf("err = %v", err)
	}
}

func TestRefreshPutsTokenInQueryOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/auth/refreshAuth" {
			t.Errorf("Request = %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("refresh_token") != "old-ref" {
			t.Errorf("Query = %q", r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("wapi-authorization") != "" {
			t.Errorf("Auth-Header gesetzt: %v", r.Header)
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"ffAccessToken":"ff2","wapiAccessToken":"wapi2","refreshToken":"ref2","autoSignOutAt":"2026-11-27T16:22:13Z"}`))
	}))
	defer srv.Close()
	tok, err := New(srv.URL, "ua").Refresh(context.Background(), "old-ref")
	if err != nil {
		t.Fatal(err)
	}
	if tok.FF != "ff2" || tok.Refresh != "ref2" || tok.AutoSignOutAt.IsZero() {
		t.Errorf("tok = %+v", tok)
	}
}

func TestRefreshUnauthorizedIsErrAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"code":40112,"title":"WAPI Unauthorized","message":"m"}`))
	}))
	defer srv.Close()
	_, err := New(srv.URL, "ua").Refresh(context.Background(), "x")
	if !errors.Is(err, ErrAuth) {
		t.Errorf("err = %v", err)
	}
}

func TestUnreadableTokenResponseDoesNotLeakBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte(`{"ffAccessToken":"ff","refreshToken":"opaque-secret","autoSignOutAt":123}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "ua")
	_, err := c.Login(context.Background(), "a", "b")
	if err == nil || strings.Contains(err.Error(), "opaque-secret") {
		t.Errorf("Login: err = %v", err)
	}
	_, err = c.Refresh(context.Background(), "x")
	if err == nil || strings.Contains(err.Error(), "opaque-secret") {
		t.Errorf("Refresh: err = %v", err)
	}
}

func TestLoginNonCredentialErrorsAreHTTPError(t *testing.T) {
	cases := []struct {
		status int
		body   string
	}{
		{403, `<html><body>Cloudflare Attention Required</body></html>`},
		{401, `<html>nope</html>`},
		{400, `{"code":"x","message":"kein numerischer Code"}`},
		{422, `{"message":"ohne code"}`},
		{404, `{"code":40400}`},
		{408, ``},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			w.Write([]byte(tc.body))
		}))
		_, err := New(srv.URL, "ua").Login(context.Background(), "a@example.org", "pw")
		srv.Close()
		var he *HTTPError
		if !errors.As(err, &he) || he.Status != tc.status || errors.Is(err, ErrBadCredentials) {
			t.Errorf("Status %d %q: err = %v", tc.status, tc.body, err)
		}
	}
}

func TestAuthErrorsDoNotEchoBody(t *testing.T) {
	echo := `{"email":"a@example.org","password":"geheim-pw"}`
	for _, status := range []int{429, 500, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(echo))
		}))
		c := New(srv.URL, "ua")
		_, lerr := c.Login(context.Background(), "a@example.org", "geheim-pw")
		_, rerr := c.Refresh(context.Background(), "x")
		srv.Close()
		for name, err := range map[string]error{"Login": lerr, "Refresh": rerr} {
			var he *HTTPError
			if !errors.As(err, &he) || he.Status != status {
				t.Errorf("%s %d: err = %v", name, status, err)
				continue
			}
			if he.Snippet != "" || strings.Contains(err.Error(), "geheim-pw") || strings.Contains(err.Error(), "example.org") {
				t.Errorf("%s %d: Körper im Fehler: %v", name, status, err)
			}
		}
	}
}
