package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testClientID     = "test-client"
	testClientSecret = "test-secret"
	testKid          = "test-key"
)

type testOAuth struct {
	server      *httptest.Server
	key         *rsa.PrivateKey
	kid         string
	name        string
	mu          sync.Mutex
	extraKeys   map[string]*rsa.PublicKey
	refreshSeq  int
	lastForm    url.Values
	tokenErr    string
	tokenStatus int
}

func newTestOAuth(t *testing.T) *testOAuth {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	oauth := &testOAuth{key: key, kid: testKid, name: "alice", extraKeys: map[string]*rsa.PublicKey{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", oauth.handleDiscovery)
	mux.HandleFunc("/jwks", oauth.handleJWKS)
	mux.HandleFunc("/token", oauth.handleToken)
	oauth.server = httptest.NewServer(mux)
	t.Cleanup(oauth.server.Close)
	return oauth
}

func (o *testOAuth) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"issuer":                 o.server.URL,
		"authorization_endpoint": o.server.URL + "/authorize",
		"token_endpoint":         o.server.URL + "/token",
		"jwks_uri":               o.server.URL + "/jwks",
	})
}

func (o *testOAuth) handleJWKS(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	keys := []map[string]string{o.publicJWK(o.kid, &o.key.PublicKey)}
	for kid, key := range o.extraKeys {
		keys = append(keys, o.publicJWK(kid, key))
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (o *testOAuth) publicJWK(kid string, key *rsa.PublicKey) map[string]string {
	return map[string]string{
		"kty": "RSA",
		"kid": kid,
		"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(bigEndianInt(key.E)),
	}
}

func (o *testOAuth) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	o.mu.Lock()
	o.lastForm = r.PostForm
	status := o.tokenStatus
	tokenErr := o.tokenErr
	name := o.name
	o.mu.Unlock()
	if status != 0 {
		writeJSON(w, status, map[string]string{"error": "invalid_grant", "error_description": tokenErr})
		return
	}
	if user, pass, ok := r.BasicAuth(); !ok || user != testClientID || pass != testClientSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	var sub string
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if r.PostForm.Get("code") == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "error_description": "missing code"})
			return
		}
		sub = "user-1"
	case "refresh_token":
		sub = "user-1"
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	accessToken, err := o.sign(o.key, o.kid, o.accessClaims(sub))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	o.mu.Lock()
	o.refreshSeq++
	seq := o.refreshSeq
	o.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessToken,
		"refresh_token": "refresh-token-" + strconv.Itoa(seq),
		"id_token":      idToken(name),
		"expires_in":    3600,
		"token_type":    "Bearer",
		"scope":         "openid profile",
	})
}

func (o *testOAuth) accessClaims(sub string) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":       o.server.URL,
		"aud":       testClientID,
		"sub":       sub,
		"exp":       time.Now().Add(time.Hour).Unix(),
		"iat":       time.Now().Unix(),
		"jti":       "test-jti",
		"token_use": "access",
		"scope":     "openid profile",
	}
}

func (o *testOAuth) sign(key *rsa.PrivateKey, kid string, claims jwt.MapClaims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	return token.SignedString(key)
}

func (o *testOAuth) accessToken(t *testing.T, sub string) string {
	t.Helper()
	signed, err := o.sign(o.key, o.kid, o.accessClaims(sub))
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func idToken(name string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload, _ := json.Marshal(map[string]string{"name": name})
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func bigEndianInt(value int) []byte {
	var out []byte
	for value > 0 {
		out = append([]byte{byte(value & 0xff)}, out...)
		value >>= 8
	}
	return out
}

func newReadyProvider(t *testing.T, oauth *testOAuth) *Provider {
	t.Helper()
	provider := NewProvider(oauth.server.URL, oauth.server.URL, testClientID, testClientSecret, oauth.server.Client())
	if err := provider.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return provider
}

type testApp struct {
	server   *httptest.Server
	oauth    *testOAuth
	store    *Store
	provider *Provider
}

func newTestAppWithProvider(t *testing.T, oauth *testOAuth, provider *Provider, staticDir string) *testApp {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	cfg := &Config{
		HTTPAddress:  ":0",
		StaticPath:   staticDir,
		OAuthIssuer:  oauth.server.URL,
		OAuthBaseURL: oauth.server.URL,
		CORSOrigins:  []string{"https://app.example.com"},
	}
	app := newServer(cfg, store, provider, log.New(io.Discard, "", 0))
	server := httptest.NewServer(app.handler())
	t.Cleanup(server.Close)
	return &testApp{server: server, oauth: oauth, store: store, provider: provider}
}

func newTestApp(t *testing.T, staticDir string) *testApp {
	t.Helper()
	oauth := newTestOAuth(t)
	return newTestAppWithProvider(t, oauth, newReadyProvider(t, oauth), staticDir)
}

func (a *testApp) request(t *testing.T, method, path string, body io.Reader, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, a.server.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	resp, err := a.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func decodeBody(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func cookieValue(t *testing.T, resp *http.Response, name string) string {
	t.Helper()
	for _, cookie := range resp.Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	t.Fatalf("cookie %q not set", name)
	return ""
}

func hasClearedCookie(resp *http.Response, name string) bool {
	for _, cookie := range resp.Cookies() {
		if cookie.Name == name && cookie.Value == "" && cookie.MaxAge < 0 {
			return true
		}
	}
	return false
}
