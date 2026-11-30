package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const maxBodyBytes = 10 << 20

type Server struct {
	cfg      *Config
	store    *Store
	provider *Provider
	static   http.Handler
	logger   *log.Logger
}

func newServer(cfg *Config, store *Store, provider *Provider, logger *log.Logger) *Server {
	return &Server{
		cfg:      cfg,
		store:    store,
		provider: provider,
		static:   newStaticHandler(cfg.StaticPath, logger),
		logger:   logger,
	}
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	auth := s.authMiddleware

	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("/health", methodNotAllowed(http.MethodGet))

	// allowedMethods drives the wrong-method handlers below: without them a
	// request like GET /authorize falls through to the "/" catch-all and gets
	// the SPA index instead of a 405.
	allowedMethods := map[string]string{
		"/authorize":              http.MethodPost,
		"/refresh":                http.MethodPost,
		"/check":                  http.MethodGet,
		"/me":                     http.MethodGet,
		"/logout":                 http.MethodGet,
		"/wallet/info":            http.MethodGet,
		"/wallet/expenses/pull":   http.MethodGet,
		"/wallet/expenses/push":   http.MethodPost,
		"/wallet/expenses/backup": http.MethodPost,
		"/wallet/other/pull":      http.MethodGet,
		"/wallet/other/push":      http.MethodPost,
		"/wallet/other/backup":    http.MethodPost,
	}

	for _, prefix := range []string{"", "/api"} {
		mux.HandleFunc("POST "+prefix+"/authorize", s.handleAuthorize)
		mux.HandleFunc("POST "+prefix+"/refresh", s.handleRefresh)
		mux.Handle("GET "+prefix+"/check", auth(http.HandlerFunc(s.handleCheck)))
		mux.Handle("GET "+prefix+"/me", auth(http.HandlerFunc(s.handleMe)))
		mux.HandleFunc("GET "+prefix+"/logout", s.handleLogout)
		mux.Handle("GET "+prefix+"/wallet/info", auth(http.HandlerFunc(s.handleWalletInfo)))
		mux.Handle("GET "+prefix+"/wallet/expenses/pull", auth(http.HandlerFunc(s.handleExpensesPull)))
		mux.Handle("POST "+prefix+"/wallet/expenses/push", auth(http.HandlerFunc(s.handleExpensesPush)))
		mux.Handle("POST "+prefix+"/wallet/expenses/backup", auth(http.HandlerFunc(s.handleExpensesBackup)))
		mux.Handle("GET "+prefix+"/wallet/other/pull", auth(http.HandlerFunc(s.handleOtherPull)))
		mux.Handle("POST "+prefix+"/wallet/other/push", auth(http.HandlerFunc(s.handleOtherPush)))
		mux.Handle("POST "+prefix+"/wallet/other/backup", auth(http.HandlerFunc(s.handleOtherBackup)))
		for path, method := range allowedMethods {
			mux.HandleFunc(prefix+path, methodNotAllowed(method))
		}
	}

	notFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.Handle("/api", notFound)
	mux.Handle("/api/", notFound)
	mux.Handle("/wallet", notFound)
	mux.Handle("/wallet/", notFound)
	mux.Handle("/", s.static)

	return s.logRequests(securityHeaders(corsMiddleware(mux, s.cfg.CORSOrigins)))
}

// methodNotAllowed answers requests whose method does not match the route with
// a JSON 405 instead of letting them fall through to the SPA catch-all.
func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// securityHeaders applies hardening headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(recorder, r)
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		s.logger.Printf("%s %s %d %s", r.Method, r.URL.Path, status, time.Since(start).Round(time.Microsecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach the underlying writer (flushing,
// deadlines) through the recorder.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(body []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(body)
}

func corsMiddleware(next http.Handler, origins []string) http.Handler {
	allowed := map[string]bool{}
	for _, origin := range origins {
		if origin != "" {
			allowed[origin] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		// Same-origin requests are not CORS requests; adding CORS headers (and
		// Vary: Origin) to them only pollutes shared caches. Comparing Origin
		// to r.Host is only a fallback: when a reverse proxy does not forward
		// the original Host header, the browser's Sec-Fetch-Site signal is the
		// reliable way to recognize the app's own module and API requests
		// (browsers control that header, page scripts cannot forge it).
		crossOrigin := origin != "" &&
			!sameSiteRequest(r) &&
			origin != requestOrigin(r)
		if crossOrigin {
			if !allowed[origin] {
				writeError(w, http.StatusForbidden, "origin not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			// Only real CORS preflights are answered here; any other OPTIONS
			// request belongs to the mux, which reports 405/404.
			if !crossOrigin || r.Header.Get("Access-Control-Request-Method") == "" {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
			if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
				w.Header().Set("Access-Control-Allow-Headers", requested)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameSiteRequest reports whether the browser marks the request as coming
// from this same origin ("none" is a user-initiated navigation, where no
// Origin header is sent anyway). Only browsers set Sec-Fetch-Site, and page
// scripts cannot forge it, so it may be trusted for same-origin detection.
func sameSiteRequest(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	default:
		return false
	}
}

// requestOrigin returns the origin the request was addressed to, honoring the
// forwarded protocol when running behind a reverse proxy.
func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		scheme = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	return scheme + "://" + r.Host
}

type commonResponse struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// API responses can contain user data and must not be stored by any cache.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeJSONRaw(w http.ResponseWriter, status int, raw json.RawMessage) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(raw)
}

// writeDecodeError maps a request body decode failure to its status: bodies
// over the limit get 413, everything else is a 400.
func writeDecodeError(w http.ResponseWriter, err error) {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid request")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, commonResponse{OK: false, Msg: msg})
}

func writeOK(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, commonResponse{OK: true, Msg: "ok"})
}

func writeMsg(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, struct {
		Msg string `json:"msg"`
	}{Msg: msg})
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("fatal: %v", err)
	}
}

func run() error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	logger := log.New(os.Stdout, "", log.LstdFlags)

	store, err := OpenStore(cfg.SQLitePath)
	if err != nil {
		return fmt.Errorf("open database %s: %w (is its directory writable by the server user?)", cfg.SQLitePath, err)
	}
	defer store.Close()

	provider := NewProvider(cfg.OAuthIssuer, cfg.OAuthBaseURL, cfg.OAuthClientID, cfg.OAuthClientSecret, nil)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		for {
			if err := provider.Refresh(ctx); err == nil {
				logger.Printf("oauth discovery loaded from %s", cfg.OAuthIssuer)
				return
			} else if ctx.Err() != nil {
				return
			} else {
				logger.Printf("oauth discovery unavailable, retrying: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()

	app := newServer(cfg, store, provider, logger)
	httpServer := &http.Server{
		Addr:              cfg.HTTPAddress,
		Handler:           app.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// Generous bounds: slow mobile connections must be able to finish
		// uploading/downloading wallet payloads, but a hung connection cannot
		// hold a server slot forever.
		ReadTimeout:  2 * time.Minute,
		WriteTimeout: 2 * time.Minute,
		IdleTimeout:  60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() { errCh <- httpServer.ListenAndServe() }()
	logger.Printf("listening on %s", cfg.HTTPAddress)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Print("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}
	return nil
}
