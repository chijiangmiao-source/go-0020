package httpapi

import (
	"embed"
	"net/http"
)

//go:embed ui/index.html ui/app.js ui/styles.css
var frontend embed.FS

func serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	serveEmbedded(w, "ui/index.html", "text/html; charset=utf-8")
}

func serveApp(w http.ResponseWriter, _ *http.Request) {
	serveEmbedded(w, "ui/app.js", "text/javascript; charset=utf-8")
}

func serveStyles(w http.ResponseWriter, _ *http.Request) {
	serveEmbedded(w, "ui/styles.css", "text/css; charset=utf-8")
}

func serveEmbedded(w http.ResponseWriter, name, contentType string) {
	content, err := frontend.ReadFile(name)
	if err != nil {
		http.Error(w, "frontend unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}
