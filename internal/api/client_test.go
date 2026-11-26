package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fakeJWT(payload string) string {
	enc := base64.RawURLEncoding
	return "eyJhbGciOiJIUzI1NiJ9." + enc.EncodeToString([]byte(payload)) + ".c2lnbmF0dXI"
}

func TestDataRequestHeaders(t *testing.T) {
	var got http.Header
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "test-agent/1")
	q := url.Values{}
	ArrayParam(q, "accountId", "1")
	var out struct{ OK bool }
	err := c.getJSON(context.Background(), Tokens{FF: "ff1", WAPI: "wapi1"}, "v4/accounts", q, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Error("Antwort nicht dekodiert")
	}
	if gotPath != "/v4/accounts" {
		t.Errorf("Pfad = %q", gotPath)
	}
	if gotQuery != "accountId%5B%5D=1" {
		t.Errorf("Query = %q", gotQuery)
	}
	if got.Get("Authorization") != "Bearer ff1" || got.Get("wapi-authorization") != "Bearer wapi1" {
		t.Errorf("Auth-Header falsch: %v", got)
	}
	if got.Get("User-Agent") != "test-agent/1" || got.Get("Accept") != "application/json" {
		t.Errorf("UA/Accept falsch: %v", got)
	}
}

func TestPostJSONSendsBody(t *testing.T) {
	var body, ct string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		ct = r.Header.Get("Content-Type")
		if r.Method != http.MethodPost {
			t.Errorf("Methode = %s", r.Method)
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"n":3}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/", "ua")
	var out struct{ N int }
	if err := c.postJSON(context.Background(), Tokens{FF: "a", WAPI: "b"}, "v1/performance", nil, map[string]int{"x": 1}, &out); err != nil {
		t.Fatal(err)
	}
	if body != `{"x":1}` || ct != "application/json" || out.N != 3 {
		t.Errorf("body=%q ct=%q out=%v", body, ct, out)
	}
}

func TestArrayParamEncoding(t *testing.T) {
	q := url.Values{}
	ArrayParam(q, "accountId", "1", "2")
	if got := q.Encode(); got != "accountId%5B%5D=1&accountId%5B%5D=2" {
		t.Errorf("Encode = %q", got)
	}
}

func TestAuthFailureMapsToErrAuth(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		auth   bool
	}{
		{"jwt", 401, `{"code":40109,"title":"Invalid JWT Token","message":"m"}`, true},
		{"wapi", 401, `{"code":40112,"title":"WAPI Unauthorized","message":"m"}`, true},
		{"header fehlt", 400, `{"code":40003,"title":"Authorization Header Missing","message":"m"}`, true},
		{"bad request", 400, `{"code":40000,"title":"Bad Request","message":"m"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := New(srv.URL, "ua")
			err := c.getJSON(context.Background(), Tokens{FF: "a", WAPI: "b"}, "v4/accounts", nil, &struct{}{})
			if tc.auth {
				if !errors.Is(err, ErrAuth) {
					t.Fatalf("err = %v, erwartet ErrAuth", err)
				}
				return
			}
			var he *HTTPError
			if errors.Is(err, ErrAuth) || !errors.As(err, &he) || he.Status != 400 {
				t.Fatalf("err = %v, erwartet *HTTPError 400", err)
			}
		})
	}
}

func TestNonJSONResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte("<html>" + strings.Repeat("x", 494)))
	}))
	defer srv.Close()
	c := New(srv.URL, "ua")
	err := c.getJSON(context.Background(), Tokens{}, "v4/accounts", nil, &struct{}{})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 403 {
		t.Fatalf("err = %v", err)
	}
	if len(he.Snippet) > 200 || he.Snippet == "" {
		t.Errorf("Snippet-Länge = %d", len(he.Snippet))
	}
}

func TestSnippetIsRedacted(t *testing.T) {
	jwt := fakeJWT(`{"exp":1}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, "oops "+jwt)
	}))
	defer srv.Close()
	c := New(srv.URL, "ua")
	err := c.getJSON(context.Background(), Tokens{}, "x", nil, &struct{}{})
	if err == nil || strings.Contains(err.Error(), "eyJ") {
		t.Fatalf("err = %v", err)
	}
}

func TestRefreshNetworkErrorIsRedacted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := srv.URL
	srv.Close()
	c := New(base, "ua")
	tok := "eyJhbGciOi.eyJzdWIi.c2ln"
	_, err := c.Refresh(context.Background(), tok)
	if err == nil {
		t.Fatal("Fehler erwartet")
	}
	if strings.Contains(err.Error(), "eyJ") || strings.Contains(err.Error(), tok) {
		t.Errorf("Fehler enthält Token: %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	got, err := TokenExpiry(fakeJWT(`{"sub":"x","exp":1795712366}`))
	if err != nil || !got.Equal(time.Unix(1795712366, 0)) {
		t.Errorf("got %v, %v", got, err)
	}
	got, err = TokenExpiry(fakeJWT(`{"sub":"x"}`))
	if err != nil || !got.IsZero() {
		t.Errorf("ohne exp: %v, %v", got, err)
	}
	if _, err := TokenExpiry("kein-jwt"); err == nil {
		t.Error("Fehler für Müll erwartet")
	}
}

func TestRedact(t *testing.T) {
	jwt := fakeJWT(`{"exp":1}`)
	s := redact("a " + jwt + " b https://x/y?refresh_token=abc.def&z=1 end")
	if strings.Contains(s, "eyJ") || strings.Contains(s, "abc.def") || !strings.Contains(s, "z=1") {
		t.Errorf("redact = %q", s)
	}
}

// redirectPair startet ein Ziel, das keine Anfrage bekommen darf, und einen
// Server, der jede Anfrage per 307 dorthin umleitet.
func redirectPair(t *testing.T) (src *httptest.Server, hits *atomic.Int32) {
	t.Helper()
	hits = &atomic.Int32{}
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(dst.Close)
	src = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL+"/stolen?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(src.Close)
	return src, hits
}

func checkRedirectErr(t *testing.T, name string, err error, hits *atomic.Int32) {
	t.Helper()
	if n := hits.Load(); n != 0 {
		t.Errorf("%s: Weiterleitung wurde gefolgt (%d Anfragen am Ziel)", name, n)
	}
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusTemporaryRedirect {
		t.Fatalf("%s: err = %v, erwartet HTTPError 307", name, err)
	}
	if errors.Is(err, ErrBadCredentials) || errors.Is(err, ErrAuth) {
		t.Errorf("%s: err = %v", name, err)
	}
	for _, s := range []string{"stolen", "refresh_token", "geheim-ref", "127.0.0.1"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("%s: Fehler enthält %q: %v", name, s, err)
		}
	}
}

func TestRedirectNotFollowedForDataGet(t *testing.T) {
	src, hits := redirectPair(t)
	err := New(src.URL, "ua").getJSON(context.Background(), Tokens{FF: "ff", WAPI: "wapi"}, "v4/accounts", nil, &struct{}{})
	checkRedirectErr(t, "GET", err, hits)
}

func TestRedirectNotFollowedForLogin(t *testing.T) {
	src, hits := redirectPair(t)
	_, err := New(src.URL, "ua").Login(context.Background(), "a@example.invalid", "geheim")
	checkRedirectErr(t, "Login", err, hits)
}

func TestRedirectNotFollowedForRefresh(t *testing.T) {
	src, hits := redirectPair(t)
	_, err := New(src.URL, "ua").Refresh(context.Background(), "geheim-ref")
	checkRedirectErr(t, "Refresh", err, hits)
}
