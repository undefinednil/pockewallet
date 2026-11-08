package main

import (
	"context"
	"encoding/json"
	"net/http"
)

const (
	cookieAccessToken  = "accessToken"
	cookieRefreshToken = "refreshToken"
	cookieUsername     = "oauthUsername"
	cookieMaxAge       = 30 * 24 * 60 * 60
)

type userIDKey struct{}

func userIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey{}).(string)
	return id
}

func (s *Server) setAuthCookie(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   cookieMaxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearAccessCookies(w http.ResponseWriter) {
	clearCookie(w, cookieAccessToken)
	clearCookie(w, cookieUsername)
}

func (s *Server) clearAuthCookies(w http.ResponseWriter) {
	clearCookie(w, cookieAccessToken)
	clearCookie(w, cookieRefreshToken)
	clearCookie(w, cookieUsername)
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieAccessToken)
		if err != nil || cookie.Value == "" {
			s.clearAccessCookies(w)
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !s.provider.Ready() {
			writeError(w, http.StatusServiceUnavailable, "server is starting up")
			return
		}
		sub, err := s.provider.VerifyAccessToken(r.Context(), cookie.Value)
		if err != nil {
			s.clearAccessCookies(w)
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, sub)))
	})
}

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"codeVerifier"`
		RedirectURI  string `json:"redirectUri"`
		State        string `json:"state"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Code == "" || req.CodeVerifier == "" || req.RedirectURI == "" || req.State == "" {
		writeError(w, http.StatusBadRequest, "missing fields")
		return
	}
	tokens, err := s.provider.ExchangeCode(r.Context(), req.Code, req.CodeVerifier, req.RedirectURI)
	if err != nil {
		s.clearAuthCookies(w)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setAuthCookie(w, cookieAccessToken, tokens.AccessToken)
	if tokens.RefreshToken != "" {
		s.setAuthCookie(w, cookieRefreshToken, tokens.RefreshToken)
	}
	username := IDTokenName(tokens.IDToken)
	if username == "" {
		username = "unknown"
	}
	s.setAuthCookie(w, cookieUsername, username)
	writeOK(w)
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(cookieRefreshToken)
	if err != nil || cookie.Value == "" {
		s.clearAuthCookies(w)
		writeError(w, http.StatusUnauthorized, "refresh token missing")
		return
	}
	tokens, err := s.provider.ExchangeRefresh(r.Context(), cookie.Value)
	if err != nil {
		s.clearAuthCookies(w)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setAuthCookie(w, cookieAccessToken, tokens.AccessToken)
	refreshToken := tokens.RefreshToken
	if refreshToken == "" {
		refreshToken = cookie.Value
	}
	s.setAuthCookie(w, cookieRefreshToken, refreshToken)
	if username := IDTokenName(tokens.IDToken); username != "" {
		s.setAuthCookie(w, cookieUsername, username)
	}
	writeOK(w)
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	writeOK(w)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	username := "unknown"
	if cookie, err := r.Cookie(cookieUsername); err == nil && cookie.Value != "" {
		username = cookie.Value
	}
	writeJSON(w, http.StatusOK, struct {
		Sub      string `json:"sub"`
		Username string `json:"username"`
	}{Sub: userIDFrom(r.Context()), Username: username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.clearAuthCookies(w)
	writeOK(w)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{OK: true})
}

func decodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}
