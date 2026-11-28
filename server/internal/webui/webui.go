// Package webui embeds the compiled DroidShadow Web UI static bundle.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var distFS embed.FS

// Handler returns an HTTP handler serving the embedded SPA and hashed assets.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "embedded web ui unavailable", http.StatusInternalServerError)
		})
	}

	indexBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "embedded index.html missing", http.StatusInternalServerError)
		})
	}

	fileServer := http.FileServer(http.FS(sub))

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(indexBytes))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		reqPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if reqPath == "" || reqPath == "index.html" {
			serveIndex(w, r)
			return
		}

		info, statErr := fs.Stat(sub, reqPath)
		if statErr == nil && !info.IsDir() {
			if strings.HasPrefix(reqPath, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Do not serve SPA HTML for missing asset requests or explicit file extensions.
		if strings.HasPrefix(reqPath, "assets/") || path.Ext(reqPath) != "" {
			http.NotFound(w, r)
			return
		}

		serveIndex(w, r)
	})
}
