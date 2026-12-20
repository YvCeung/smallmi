package smallmi

import (
	"embed"
	"net/http"
)

//go:embed web/*.html web/*.css web/*.js assets/brand/logo.png
var files embed.FS

func Web() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := r.URL.Path[1:]
		switch name {
		case "":
			name = "web/index.html"
		case "web/style.css", "web/app.js", "web/client.js", "web/studio.js", "assets/brand/logo.png":
		default:
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, files, name)
	})
}
