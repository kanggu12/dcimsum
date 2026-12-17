// Package webui serves the web interface, which is built into the binary: a server room that
// cannot reach the internet still gets every page, font and icon.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// dist is the built web app (web/ built with Vite, copied here by make web). A build of the
// server alone has only the .gitkeep, and serves the notice below.
//
//go:embed all:dist
var dist embed.FS

// notBuilt is served when the binary was built without the web app.
const notBuilt = `<!doctype html><html lang="en"><meta charset="utf-8"><title>dcimsum</title>
<body style="font:15px/1.5 system-ui,sans-serif;max-width:40em;margin:15vh auto;padding:0 1em">
<h1 style="font-size:20px">dcimsum is running, without its web pages</h1>
<p>This binary was built without the web interface. The API works at <code>/api/v1</code>.
Build the pages with <code>make web</code> and then the binary again, or use a release build.</p></body></html>`

// Handler serves the web app. Paths that are not files are the app's own pages, so they get
// index.html and the app shows the page; a missing asset is a real 404.
func Handler() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	_, err := fs.Stat(sub, "index.html")
	built := err == nil
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		secure(w.Header())
		if !built {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(notBuilt))
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && p != "index.html" {
			if _, err := fs.Stat(sub, p); err == nil {
				// Files under assets/ have a hash of their content in the name, so they can be
				// kept for a year; a new build has new names.
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
			// Something that looks like a file and is not there is a 404, not the app: a
			// missing script must not come back as HTML.
			if strings.HasPrefix(p, "assets/") || path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
		}
		// index.html is asked for again every time, so that a new version reaches open
		// browsers at their next load.
		w.Header().Set("Cache-Control", "no-cache")
		b, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "the web interface is missing from this build", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
}

// secure sets the headers that keep the pages from being framed or fed foreign scripts.
func secure(h http.Header) {
	// Everything the app loads comes from dcimsum itself. Styles allow inline attributes because
	// the plan and rack drawings set sizes and positions on elements.
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Frame-Options", "DENY")
}
