package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStaticTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"index.html":          "<!doctype html><html><body>pockewallet-index</body></html>",
		"sw.js":               "self.addEventListener('install', () => {});",
		"manifest.json":       `{"name":"Pockewallet"}`,
		"favicon.ico":         "icon-bytes",
		"assets/index-abc.js": "console.log('hashed-app');",
	}
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestStaticServing(t *testing.T) {
	dir := newStaticTestDir(t)
	app := newTestApp(t, dir)

	t.Run("index served at root", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if !strings.Contains(readBody(t, resp), "pockewallet-index") {
			t.Fatal("root did not serve index.html")
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("Cache-Control = %q, want no-cache", got)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("Content-Type = %q, want text/html", ct)
		}
	})

	t.Run("spa fallback for unknown route", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/sync", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if !strings.Contains(readBody(t, resp), "pockewallet-index") {
			t.Fatal("unknown route did not fall back to index.html")
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("Cache-Control = %q, want no-cache", got)
		}
	})

	t.Run("hashed asset immutable cache", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/assets/index-abc.js", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if body := readBody(t, resp); !strings.Contains(body, "hashed-app") {
			t.Fatalf("asset body = %q", body)
		}
		if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q", got)
		}
	})

	t.Run("service worker and manifest no-cache", func(t *testing.T) {
		for _, path := range []string{"/sw.js", "/manifest.json"} {
			resp := app.request(t, http.MethodGet, path, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s status = %d, want 200", path, resp.StatusCode)
			}
			if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
				t.Fatalf("%s Cache-Control = %q, want no-cache", path, got)
			}
		}
	})

	t.Run("other real file day cache", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/favicon.ico", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("Cache-Control"); got != "public, max-age=86400" {
			t.Fatalf("Cache-Control = %q, want public, max-age=86400", got)
		}
	})

	t.Run("head request", func(t *testing.T) {
		resp := app.request(t, http.MethodHead, "/", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if body := readBody(t, resp); body != "" {
			t.Fatalf("HEAD body = %q, want empty", body)
		}
	})

	t.Run("unknown api is json 404", func(t *testing.T) {
		for _, path := range []string{"/api/nope", "/api/wallet/nope"} {
			resp := app.request(t, http.MethodGet, path, nil)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404", path, resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("%s Content-Type = %q, want application/json", path, ct)
			}
			body := decodeBody(t, resp)
			if body["ok"] != false || body["msg"] != "not found" {
				t.Fatalf("%s body = %v", path, body)
			}
		}
	})

	t.Run("unknown wallet prefix is json 404", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/wallet/nope", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("Content-Type = %q, want application/json", ct)
		}
	})

	t.Run("post to static path is 405", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/sync", strings.NewReader(`{}`))
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("Content-Type = %q, want application/json", ct)
		}
	})

	t.Run("path traversal does not escape static dir", func(t *testing.T) {
		parent := filepath.Dir(dir)
		if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{
			"/../secret.txt",
			"/assets/../../secret.txt",
			"/%2e%2e/secret.txt",
			"/..%2fsecret.txt",
		} {
			resp := app.request(t, http.MethodGet, path, nil)
			if body := readBody(t, resp); strings.Contains(body, "top-secret") {
				t.Fatalf("%s leaked file outside static root (status %d)", path, resp.StatusCode)
			}
		}
	})
}

func TestStaticMissingDirectoryServesAPIOnly(t *testing.T) {
	app := newTestApp(t, filepath.Join(t.TempDir(), "does-not-exist"))

	resp := app.request(t, http.MethodGet, "/sync", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	resp = app.request(t, http.MethodGet, "/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
}
