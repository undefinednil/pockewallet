package main

import (
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type staticHandler struct {
	fsys   fs.FS
	logger *log.Logger
}

func newStaticHandler(staticPath string, logger *log.Logger) *staticHandler {
	info, err := os.Stat(staticPath)
	if err != nil || !info.IsDir() {
		abs, _ := filepath.Abs(staticPath)
		logger.Printf("static path %q (%s) is not available, serving API only", staticPath, abs)
		return &staticHandler{logger: logger}
	}
	return &staticHandler{fsys: os.DirFS(staticPath), logger: logger}
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.fsys == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		h.serveIndex(w, r)
		return
	}
	info, err := fs.Stat(h.fsys, name)
	if err != nil || info.IsDir() {
		// The SPA fallback is only for client-side routes. A missing file
		// (e.g. an old hashed bundle requested by a stale page after a deploy)
		// must 404: serving index.html with 200 makes the browser execute
		// HTML as a module and caches the HTML poison at every cache layer.
		if isFileRequest(name) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		h.serveIndex(w, r)
		return
	}
	w.Header().Set("Cache-Control", cacheControlFor(name))
	http.ServeFileFS(w, r, h.fsys, name)
}

func (h *staticHandler) serveIndex(w http.ResponseWriter, r *http.Request) {
	if _, err := fs.Stat(h.fsys, "index.html"); err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, h.fsys, "index.html")
}

// isFileRequest reports whether the path looks like a static file (an
// extension such as .js/.css/.png, anything under assets/, or a .well-known
// platform file) rather than a client-side route like /settings.
func isFileRequest(name string) bool {
	if name == "assets" || strings.HasPrefix(name, "assets/") ||
		name == ".well-known" || strings.HasPrefix(name, ".well-known/") {
		return true
	}
	return path.Ext(name) != ""
}

func cacheControlFor(name string) string {
	switch {
	case strings.HasPrefix(name, "assets/"):
		return "public, max-age=31536000, immutable"
	case name == "index.html" || name == "sw.js" || name == "manifest.json":
		return "no-cache"
	default:
		return "public, max-age=86400"
	}
}
