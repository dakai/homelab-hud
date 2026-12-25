package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const uiNotBuiltHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>homelab-hud</title></head>
<body style="font-family:system-ui,sans-serif;background:#0b1220;color:#e2e8f0;padding:2rem">
<h1>homelab-hud</h1>
<p>The web UI has not been built yet.</p>
<pre style="background:#111827;padding:1rem;border-radius:8px">cd web &amp;&amp; npm install &amp;&amp; npm run build</pre>
<p>Then restart the agent or pass <code>-static /path/to/web/dist</code>.</p>
</body></html>`

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.staticDir == "" {
		serveUINotBuilt(w)
		return
	}
	root, err := filepath.Abs(s.staticDir)
	if err != nil {
		serveUINotBuilt(w)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		rel = "index.html"
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	if !within(root, target) {
		http.NotFound(w, r)
		return
	}

	fi, statErr := os.Stat(target)
	if statErr == nil && fi.IsDir() {
		target = filepath.Join(target, "index.html")
		fi, statErr = os.Stat(target)
	}
	if statErr != nil || fi.IsDir() {
		// SPA fallback: extension-less paths get index.html.
		if path.Ext(rel) == "" {
			idx := filepath.Join(root, "index.html")
			if _, e := os.Stat(idx); e == nil {
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeFile(w, r, idx)
				return
			}
			serveUINotBuilt(w)
			return
		}
		http.NotFound(w, r)
		return
	}

	if rel == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.HasPrefix(rel, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFile(w, r, target)
}

func within(root, target string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(os.PathSeparator))
}

func serveUINotBuilt(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(uiNotBuiltHTML))
}
