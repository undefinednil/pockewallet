package main

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	HTTPAddress       string
	SQLitePath        string
	StaticPath        string
	OAuthIssuer       string
	OAuthBaseURL      string
	OAuthClientID     string
	OAuthClientSecret string
	CORSOrigins       []string
}

func LoadConfig() (*Config, error) {
	cfg := &Config{
		HTTPAddress:       envOrDefault("HTTP_ADDRESS", ":8080"),
		SQLitePath:        envOrDefault("SQLITE_PATH", "./data/pockewallet.db"),
		StaticPath:        envOrDefault("STATIC_PATH", "./dist"),
		OAuthIssuer:       trimURL(os.Getenv("OAUTH_ISSUER")),
		OAuthBaseURL:      trimURL(os.Getenv("OAUTH_BASE_URL")),
		OAuthClientID:     os.Getenv("OAUTH_CLIENT_ID"),
		OAuthClientSecret: os.Getenv("OAUTH_CLIENT_SECRET"),
	}
	if cfg.OAuthBaseURL == "" {
		cfg.OAuthBaseURL = cfg.OAuthIssuer
	}
	if cfg.OAuthIssuer == "" {
		return nil, errors.New("OAUTH_ISSUER is required")
	}
	if cfg.OAuthClientID == "" {
		return nil, errors.New("OAUTH_CLIENT_ID is required")
	}
	if cfg.OAuthClientSecret == "" {
		return nil, errors.New("OAUTH_CLIENT_SECRET is required")
	}
	for _, origin := range strings.Split(os.Getenv("CORS_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.CORSOrigins = append(cfg.CORSOrigins, origin)
		}
	}
	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func trimURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}
