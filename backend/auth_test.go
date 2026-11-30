package main

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestHealth(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	resp := app.request(t, http.MethodGet, "/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body := decodeBody(t, resp)
	if body["ok"] != true {
		t.Fatalf("body = %v, want ok:true", body)
	}
}

func TestAuthMiddlewareMissingCookie(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	resp := app.request(t, http.MethodGet, "/api/check", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	body := decodeBody(t, resp)
	if body["ok"] != false || body["msg"] != "unauthorized" {
		t.Fatalf("body = %v", body)
	}
	if !hasClearedCookie(resp, cookieAccessToken) || !hasClearedCookie(resp, cookieUsername) {
		t.Fatal("expected accessToken and oauthUsername cookies to be cleared")
	}
	if hasClearedCookie(resp, cookieRefreshToken) {
		t.Fatal("refreshToken cookie must be kept when access token is missing")
	}
}

func TestAuthMiddlewareNotReady(t *testing.T) {
	oauth := newTestOAuth(t)
	provider := NewProvider(oauth.server.URL, oauth.server.URL, testClientID, testClientSecret, oauth.server.Client())
	app := newTestAppWithProvider(t, oauth, provider, t.TempDir())
	resp := app.request(t, http.MethodGet, "/api/check", nil, &http.Cookie{Name: cookieAccessToken, Value: "token"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	body := decodeBody(t, resp)
	if body["msg"] != "server is starting up" {
		t.Fatalf("body = %v", body)
	}
}

func TestAuthMiddlewareValidToken(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	token := app.oauth.accessToken(t, "user-42")

	resp := app.request(t, http.MethodGet, "/api/check", nil, &http.Cookie{Name: cookieAccessToken, Value: token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/check status = %d, want 200", resp.StatusCode)
	}
	if body := decodeBody(t, resp); body["ok"] != true {
		t.Fatalf("body = %v", body)
	}

	me := app.request(t, http.MethodGet, "/api/me", nil,
		&http.Cookie{Name: cookieAccessToken, Value: token},
		&http.Cookie{Name: cookieUsername, Value: "alice"})
	if me.StatusCode != http.StatusOK {
		t.Fatalf("/api/me status = %d, want 200", me.StatusCode)
	}
	body := decodeBody(t, me)
	if body["sub"] != "user-42" || body["username"] != "alice" {
		t.Fatalf("body = %v", body)
	}
	if _, wrapped := body["ok"]; wrapped {
		t.Fatal("/api/me must not include ok/msg wrapper")
	}

	anonymous := app.request(t, http.MethodGet, "/api/me", nil, &http.Cookie{Name: cookieAccessToken, Value: token})
	if body := decodeBody(t, anonymous); body["username"] != "unknown" {
		t.Fatalf("username fallback = %v, want unknown", body["username"])
	}
}

func TestAuthMiddlewareRejections(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	base := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss":       app.oauth.server.URL,
			"aud":       testClientID,
			"sub":       "user-1",
			"exp":       time.Now().Add(time.Hour).Unix(),
			"iat":       time.Now().Unix(),
			"token_use": "access",
		}
	}
	cases := []struct {
		name   string
		mutate func(jwt.MapClaims)
		msg    string
	}{
		{"expired", func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }, "token is expired"},
		{"wrong token_use", func(c jwt.MapClaims) { c["token_use"] = "id" }, "invalid token_use"},
		{"wrong audience", func(c jwt.MapClaims) { c["aud"] = "other-client" }, "audience"},
		{"wrong issuer", func(c jwt.MapClaims) { c["iss"] = "https://evil.example.com" }, "issuer"},
		{"missing subject", func(c jwt.MapClaims) { delete(c, "sub") }, "subject"},
		{"missing exp", func(c jwt.MapClaims) { delete(c, "exp") }, "exp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := base()
			tc.mutate(claims)
			token, err := app.oauth.sign(app.oauth.key, app.oauth.kid, claims)
			if err != nil {
				t.Fatal(err)
			}
			resp := app.request(t, http.MethodGet, "/api/check", nil, &http.Cookie{Name: cookieAccessToken, Value: token})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
			body := decodeBody(t, resp)
			if body["ok"] != false {
				t.Fatalf("body = %v", body)
			}
			msg, _ := body["msg"].(string)
			if !strings.Contains(strings.ToLower(msg), strings.ToLower(tc.msg)) {
				t.Fatalf("msg = %q, want to contain %q", msg, tc.msg)
			}
			if !hasClearedCookie(resp, cookieAccessToken) || hasClearedCookie(resp, cookieRefreshToken) {
				t.Fatal("expected access cookies cleared and refresh token kept")
			}
		})
	}
}

func TestAuthMiddlewareRefreshesJWKSOnUnknownKid(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	rotatedKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	app.oauth.mu.Lock()
	app.oauth.extraKeys["rotated-key"] = &rotatedKey.PublicKey
	app.oauth.mu.Unlock()

	if app.provider.key("rotated-key") != nil {
		t.Fatal("provider should not know the rotated key yet")
	}
	token, err := app.oauth.sign(rotatedKey, "rotated-key", app.oauth.accessClaims("user-9"))
	if err != nil {
		t.Fatal(err)
	}
	resp := app.request(t, http.MethodGet, "/api/check", nil, &http.Cookie{Name: cookieAccessToken, Value: token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 after JWKS refresh", resp.StatusCode)
	}
}

func TestAuthorize(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	t.Run("missing fields", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/api/authorize", strings.NewReader(`{"code":"x"}`))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", resp.StatusCode)
		}
		body := decodeBody(t, resp)
		if body["msg"] != "missing fields" {
			t.Fatalf("body = %v", body)
		}
	})

	t.Run("success sets cookies", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/api/authorize", strings.NewReader(
			`{"code":"the-code","codeVerifier":"verifier","redirectUri":"https://app.example.com/","state":"st"}`))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if body := decodeBody(t, resp); body["ok"] != true || body["msg"] != "ok" {
			t.Fatalf("body = %v", body)
		}
		access := cookieValue(t, resp, cookieAccessToken)
		refresh := cookieValue(t, resp, cookieRefreshToken)
		username := cookieValue(t, resp, cookieUsername)
		if access == "" || refresh == "" || username != "alice" {
			t.Fatalf("cookies access=%q refresh=%q username=%q", access, refresh, username)
		}
		for _, cookie := range resp.Cookies() {
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
				t.Fatalf("cookie %q has wrong attributes: %+v", cookie.Name, cookie)
			}
			if cookie.MaxAge != cookieMaxAge {
				t.Fatalf("cookie %q MaxAge = %d, want %d", cookie.Name, cookie.MaxAge, cookieMaxAge)
			}
		}

		form := app.oauth.lastForm
		if form.Get("grant_type") != "authorization_code" || form.Get("code") != "the-code" ||
			form.Get("code_verifier") != "verifier" || form.Get("redirect_uri") != "https://app.example.com/" {
			t.Fatalf("token request form = %v", form)
		}

		check := app.request(t, http.MethodGet, "/api/check", nil, &http.Cookie{Name: cookieAccessToken, Value: access})
		if check.StatusCode != http.StatusOK {
			t.Fatalf("issued token rejected: %d", check.StatusCode)
		}
	})

	t.Run("token exchange failure clears cookies", func(t *testing.T) {
		app.oauth.mu.Lock()
		app.oauth.tokenStatus = http.StatusBadRequest
		app.oauth.tokenErr = "bad code"
		app.oauth.mu.Unlock()
		t.Cleanup(func() {
			app.oauth.mu.Lock()
			app.oauth.tokenStatus = 0
			app.oauth.tokenErr = ""
			app.oauth.mu.Unlock()
		})
		resp := app.request(t, http.MethodPost, "/api/authorize", strings.NewReader(
			`{"code":"bad","codeVerifier":"v","redirectUri":"https://app.example.com/","state":"st"}`))
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", resp.StatusCode)
		}
		body := decodeBody(t, resp)
		if !strings.Contains(body["msg"].(string), "invalid_grant") {
			t.Fatalf("body = %v", body)
		}
		for _, name := range []string{cookieAccessToken, cookieRefreshToken, cookieUsername} {
			if !hasClearedCookie(resp, name) {
				t.Fatalf("cookie %q not cleared", name)
			}
		}
	})
}

func TestRefresh(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	t.Run("missing cookie", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/api/refresh", strings.NewReader(`{}`))
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", resp.StatusCode)
		}
		if body := decodeBody(t, resp); body["msg"] != "refresh token missing" {
			t.Fatalf("body = %v", body)
		}
		for _, name := range []string{cookieAccessToken, cookieRefreshToken, cookieUsername} {
			if !hasClearedCookie(resp, name) {
				t.Fatalf("cookie %q not cleared", name)
			}
		}
	})

	t.Run("rotates refresh token", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/api/refresh", strings.NewReader(`{}`),
			&http.Cookie{Name: cookieRefreshToken, Value: "old-refresh"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		newRefresh := cookieValue(t, resp, cookieRefreshToken)
		if newRefresh == "" || newRefresh == "old-refresh" {
			t.Fatalf("refresh token not rotated: %q", newRefresh)
		}
		access := cookieValue(t, resp, cookieAccessToken)
		if access == "" {
			t.Fatal("access token not set")
		}
		if cookieValue(t, resp, cookieUsername) != "alice" {
			t.Fatal("username not updated from id_token")
		}
		if app.oauth.lastForm.Get("grant_type") != "refresh_token" || app.oauth.lastForm.Get("refresh_token") != "old-refresh" {
			t.Fatalf("token request form = %v", app.oauth.lastForm)
		}

		second := app.request(t, http.MethodPost, "/api/refresh", strings.NewReader(`{}`),
			&http.Cookie{Name: cookieRefreshToken, Value: newRefresh})
		if second.StatusCode != http.StatusOK {
			t.Fatalf("second refresh status = %d, want 200", second.StatusCode)
		}
		if cookieValue(t, second, cookieRefreshToken) == newRefresh {
			t.Fatal("second refresh did not rotate")
		}
	})

	t.Run("failure clears cookies", func(t *testing.T) {
		app.oauth.mu.Lock()
		app.oauth.tokenStatus = http.StatusBadRequest
		app.oauth.tokenErr = "expired"
		app.oauth.mu.Unlock()
		t.Cleanup(func() {
			app.oauth.mu.Lock()
			app.oauth.tokenStatus = 0
			app.oauth.tokenErr = ""
			app.oauth.mu.Unlock()
		})
		resp := app.request(t, http.MethodPost, "/api/refresh", strings.NewReader(`{}`),
			&http.Cookie{Name: cookieRefreshToken, Value: "stale"})
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", resp.StatusCode)
		}
		for _, name := range []string{cookieAccessToken, cookieRefreshToken, cookieUsername} {
			if !hasClearedCookie(resp, name) {
				t.Fatalf("cookie %q not cleared", name)
			}
		}
	})
}

func TestLogout(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	resp := app.request(t, http.MethodGet, "/api/logout", nil,
		&http.Cookie{Name: cookieAccessToken, Value: "x"},
		&http.Cookie{Name: cookieRefreshToken, Value: "y"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if body := decodeBody(t, resp); body["ok"] != true {
		t.Fatalf("body = %v", body)
	}
	for _, name := range []string{cookieAccessToken, cookieRefreshToken, cookieUsername} {
		if !hasClearedCookie(resp, name) {
			t.Fatalf("cookie %q not cleared", name)
		}
	}
}

func TestCORS(t *testing.T) {
	app := newTestApp(t, t.TempDir())

	t.Run("preflight allowed origin", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodOptions, app.server.URL+"/api/authorize", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "content-type")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Fatalf("allow-origin = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Fatalf("allow-credentials = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Methods"); got == "" {
			t.Fatal("allow-methods missing")
		}
		if got := resp.Header.Get("Access-Control-Max-Age"); got == "" {
			t.Fatal("max-age missing")
		}
	})

	t.Run("origin mismatch is tolerated with same-origin fetch metadata", func(t *testing.T) {
		// Simulates a reverse proxy that does not forward Host: r.Host is the
		// loopback test host while the browser says the app origin. Module
		// script and API fetches send Sec-Fetch-Site, so they must not 403.
		req, err := http.NewRequest(http.MethodGet, app.server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://wallet.example.com")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("allow-origin = %q, want none", got)
		}
	})

	t.Run("origin mismatch without fetch metadata is still rejected", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, app.server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://wallet.example.com")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", resp.StatusCode)
		}
	})

	t.Run("plain options is not answered as preflight", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodOptions, app.server.URL+"/sync", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", resp.StatusCode)
		}
		if got := resp.Header.Get("Allow"); got != "GET, HEAD, OPTIONS" {
			t.Fatalf("Allow = %q, want GET, HEAD, OPTIONS", got)
		}
	})

	t.Run("disallowed origin", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, app.server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://evil.example.com")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", resp.StatusCode)
		}
		body := decodeBody(t, resp)
		if body["ok"] != false {
			t.Fatalf("body = %v", body)
		}
	})

	t.Run("no origin allowed", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/health", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	})

	t.Run("allowed origin gets headers", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, app.server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", "https://app.example.com")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Fatalf("allow-origin = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Fatalf("allow-credentials = %q", got)
		}
	})

	t.Run("same-origin request is allowed without listing", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, app.server.URL+"/api/authorize", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", app.server.URL)
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden {
			t.Fatal("same-origin POST must not be rejected")
		}
		// Same-origin requests are not CORS requests: no allow-origin header.
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("allow-origin = %q, want none", got)
		}
		if got := resp.Header.Get("Vary"); got != "" {
			t.Fatalf("Vary = %q, want none", got)
		}
	})

	t.Run("same-origin behind reverse proxy", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, app.server.URL+"/health", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "wallet.example.com"
		req.Header.Set("Origin", "https://wallet.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := app.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("allow-origin = %q, want none for same-origin", got)
		}
	})
}

func TestRequestBodyLimit(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	// Valid JSON that must be read past the limit to be parsed.
	oversized := strings.NewReader(`{"code":"` + strings.Repeat("a", maxBodyBytes) + `"}`)
	resp := app.request(t, http.MethodPost, "/authorize", oversized)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
	body := decodeBody(t, resp)
	if body["ok"] != false {
		t.Fatalf("body = %v", body)
	}
}

func TestIDTokenName(t *testing.T) {
	if got := IDTokenName(idToken("bob")); got != "bob" {
		t.Fatalf("name = %q, want bob", got)
	}
	if got := IDTokenName("garbage"); got != "" {
		t.Fatalf("name = %q, want empty", got)
	}
	if got := IDTokenName("a.!!!.c"); got != "" {
		t.Fatalf("name = %q, want empty", got)
	}
}
