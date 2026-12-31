package main

import (
	"embed"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
)

//go:embed app
var tmpldir embed.FS

// appFS returns the embedded web assets rooted at app/.
func appFS() (fs.FS, error) {
	return fs.Sub(tmpldir, "app")
}

// pageInfo tells the browser pages which station this is and where its
// topics live.
type pageInfo struct {
	Station string `json:"station"`
	Prefix  string `json:"prefix"`
	Root    string `json:"root"`
}

// newMux builds the station's HTTP handlers: its own page, the page that
// shows every station on the broker, and the info the pages' scripts need.
func newMux(app fs.FS) *http.ServeMux {
	tmpl, err := template.ParseFS(app, "index.html")
	if err != nil {
		slog.Error("failed to parse templates", "error", err)
	}

	files := http.FileServer(http.FS(app))
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if tmpl == nil {
			http.Error(w, "page unavailable", http.StatusInternalServerError)
			return
		}
		if err := tmpl.Execute(w, nil); err != nil {
			slog.Error("template execution failed", "error", err)
		}
	})
	// The page listing every station on the broker.
	mux.Handle("/stations.html", files)
	mux.Handle("/css/", files)
	mux.Handle("/js/", files)
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(pageInfo{
			Station: config.StationName,
			Prefix:  topicPrefix(),
			Root:    topicRoot,
		})
	})
	return mux
}

// InitApp serves the web pages on config.HTTPAddr in the background.
func (g *Gardener) InitApp() {
	app, err := appFS()
	if err != nil {
		slog.Error("failed to sub embed FS", "error", err)
		return
	}
	addr := config.HTTPAddr

	go func() {
		slog.Info("web server listening", "addr", addr)
		if err := http.ListenAndServe(addr, newMux(app)); err != nil {
			slog.Error("web server failed", "addr", addr, "error", err)
		}
	}()
}
