package main

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
}

type Provider struct {
	issuer       string
	baseURL      string
	clientID     string
	clientSecret string
	httpClient   *http.Client

	mu        sync.RWMutex
	discovery *Discovery
	jwksURI   string
	keys      map[string]*rsa.PublicKey
}

func NewProvider(issuer, baseURL, clientID, clientSecret string, client *http.Client) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if baseURL == "" {
		baseURL = issuer
	}
	return &Provider{
		issuer:       strings.TrimRight(issuer, "/"),
		baseURL:      strings.TrimRight(baseURL, "/"),
		clientID:     clientID,
		clientSecret: clientSecret,
		httpClient:   client,
		keys:         map[string]*rsa.PublicKey{},
	}
}

func (p *Provider) ClientID() string {
	return p.clientID
}

func (p *Provider) Ready() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.discovery != nil && len(p.keys) > 0
}

func (p *Provider) Issuer() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.discovery == nil {
		return ""
	}
	return p.discovery.Issuer
}

func (p *Provider) Refresh(ctx context.Context) error {
	discovery, err := p.fetchDiscovery(ctx)
	if err != nil {
		return err
	}
	if err := p.fetchJWKS(ctx, discovery.JWKSURI); err != nil {
		return err
	}
	p.mu.Lock()
	p.discovery = discovery
	p.jwksURI = discovery.JWKSURI
	p.mu.Unlock()
	return nil
}

func (p *Provider) RefreshJWKS(ctx context.Context) error {
	p.mu.RLock()
	uri := p.jwksURI
	p.mu.RUnlock()
	if uri == "" {
		return errors.New("jwks uri not loaded")
	}
	return p.fetchJWKS(ctx, uri)
}

func (p *Provider) fetchDiscovery(ctx context.Context) (*Discovery, error) {
	endpoint := p.baseURL + "/.well-known/openid-configuration"
	body, err := p.get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("fetch discovery: %w", err)
	}
	var discovery Discovery
	if err := json.Unmarshal(body, &discovery); err != nil {
		return nil, fmt.Errorf("decode discovery: %w", err)
	}
	if discovery.Issuer == "" || discovery.AuthorizationEndpoint == "" || discovery.TokenEndpoint == "" || discovery.JWKSURI == "" {
		return nil, errors.New("incomplete oauth discovery document")
	}
	if p.baseURL != p.issuer {
		issuerOrigin := originOf(p.issuer)
		baseOrigin := originOf(p.baseURL)
		discovery.AuthorizationEndpoint = rewriteOrigin(discovery.AuthorizationEndpoint, issuerOrigin, baseOrigin)
		discovery.TokenEndpoint = rewriteOrigin(discovery.TokenEndpoint, issuerOrigin, baseOrigin)
		discovery.JWKSURI = rewriteOrigin(discovery.JWKSURI, issuerOrigin, baseOrigin)
	}
	return &discovery, nil
}

func (p *Provider) fetchJWKS(ctx context.Context, jwksURI string) error {
	body, err := p.get(ctx, jwksURI)
	if err != nil {
		return fmt.Errorf("fetch jwks: %w", err)
	}
	var document struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("decode jwks: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, key := range document.Keys {
		if key.Kty != "RSA" || key.N == "" || key.E == "" {
			continue
		}
		modulus, err := base64URLDecode(key.N)
		if err != nil {
			return fmt.Errorf("decode jwks modulus: %w", err)
		}
		exponent, err := base64URLDecode(key.E)
		if err != nil {
			return fmt.Errorf("decode jwks exponent: %w", err)
		}
		keys[key.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(modulus),
			E: int(new(big.Int).SetBytes(exponent).Int64()),
		}
	}
	if len(keys) == 0 {
		return errors.New("no RSA keys in jwks")
	}
	p.mu.Lock()
	p.keys = keys
	p.mu.Unlock()
	return nil
}

func (p *Provider) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("GET %s: status %d", endpoint, resp.StatusCode)
	}
	return body, nil
}

func (p *Provider) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string) (*TokenResponse, error) {
	return p.tokenRequest(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {codeVerifier},
		"redirect_uri":  {redirectURI},
	})
}

func (p *Provider) ExchangeRefresh(ctx context.Context, refreshToken string) (*TokenResponse, error) {
	return p.tokenRequest(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

func (p *Provider) tokenRequest(ctx context.Context, form url.Values) (*TokenResponse, error) {
	p.mu.RLock()
	endpoint := ""
	if p.discovery != nil {
		endpoint = p.discovery.TokenEndpoint
	}
	p.mu.RUnlock()
	if endpoint == "" {
		return nil, errors.New("oauth provider is not ready")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(p.clientID, p.clientSecret)
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		var oauthErr struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		if json.Unmarshal(body, &oauthErr) == nil && oauthErr.Error != "" {
			if oauthErr.Description != "" {
				return nil, fmt.Errorf("%s: %s", oauthErr.Error, oauthErr.Description)
			}
			return nil, errors.New(oauthErr.Error)
		}
		return nil, fmt.Errorf("token endpoint returned status %d", resp.StatusCode)
	}
	var tokens TokenResponse
	if err := json.Unmarshal(body, &tokens); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}
	if tokens.AccessToken == "" {
		return nil, errors.New("token response missing access_token")
	}
	return &tokens, nil
}

type accessClaims struct {
	TokenUse string `json:"token_use"`
	jwt.RegisteredClaims
}

func (p *Provider) VerifyAccessToken(ctx context.Context, raw string) (string, error) {
	issuer := p.Issuer()
	if issuer == "" {
		return "", errors.New("oauth provider is not ready")
	}
	var refreshed bool
	claims := &accessClaims{}
	keyfunc := func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		if key := p.key(kid); key != nil {
			return key, nil
		}
		if !refreshed {
			refreshed = true
			if err := p.RefreshJWKS(ctx); err == nil {
				if key := p.key(kid); key != nil {
					return key, nil
				}
			}
		}
		return nil, fmt.Errorf("unknown signing key %q", kid)
	}
	token, err := jwt.ParseWithClaims(raw, claims, keyfunc,
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(p.clientID),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", err
	}
	if !token.Valid {
		return "", errors.New("invalid token")
	}
	if claims.Subject == "" {
		return "", errors.New("token missing subject")
	}
	if claims.TokenUse != "access" {
		return "", errors.New("invalid token_use")
	}
	return claims.Subject, nil
}

func (p *Provider) key(kid string) *rsa.PublicKey {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if key, ok := p.keys[kid]; ok {
		return key
	}
	if kid == "" && len(p.keys) == 1 {
		for _, key := range p.keys {
			return key
		}
	}
	return nil
}

func IDTokenName(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64URLDecode(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return ""
	}
	return claims.Name
}

func base64URLDecode(value string) ([]byte, error) {
	if decoded, err := base64.RawURLEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return base64.URLEncoding.DecodeString(value)
}

func originOf(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

func rewriteOrigin(endpoint, issuerOrigin, baseOrigin string) string {
	if originOf(endpoint) != issuerOrigin {
		return endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	base, err := url.Parse(baseOrigin)
	if err != nil {
		return endpoint
	}
	parsed.Scheme = base.Scheme
	parsed.Host = base.Host
	return parsed.String()
}
