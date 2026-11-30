// sand-ui serves a page on the box that shows every agent run sand started, what each one is
// doing now, and its log, from the files under ~/.sand. It only reads them.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

//go:embed all:web/dist
var dist embed.FS

// segment is what an owner, repo or run id may be in a URL: one path element sand would make.
var segment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func main() {
	home, _ := os.UserHomeDir()
	addr := flag.String("addr", "127.0.0.1:7345", "listen address; the logs hold whatever the agents read, so keep it private")
	root := flag.String("root", filepath.Join(home, ".sand"), "sand's remote_dir on this box")
	flag.Parse()

	changes, err := Watch(*root)
	if err != nil {
		log.Fatalf("watch %s: %v", *root, err)
	}
	web, err := fs.Sub(dist, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("sand-ui on http://%s reading %s", *addr, *root)
	log.Fatal(http.ListenAndServe(*addr, localOnly(*addr, routes(*root, changes, web))))
}

// localOnly refuses, on a loopback listener, any request not addressed to a loopback name. The
// listener alone does not keep a page on another site out: DNS rebinding points that site's
// name at 127.0.0.1, and the browser then lets its script read the logs. A non-loopback addr
// is the operator choosing who can reach it, so it passes as is.
func localOnly(addr string, next http.Handler) http.Handler {
	host, _, err := net.SplitHostPort(addr)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		if ip := net.ParseIP(h); h != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "sand-ui answers only to localhost", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func routes(root string, changes *Changes, web fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, Runs(root, Units()))
	})
	mux.HandleFunc("GET /api/runs/{owner}/{repo}/{id}/log", func(w http.ResponseWriter, r *http.Request) {
		owner, repo, id := r.PathValue("owner"), r.PathValue("repo"), r.PathValue("id")
		if !segment.MatchString(owner) || !segment.MatchString(repo) || !segment.MatchString(id) {
			http.Error(w, "bad run", http.StatusBadRequest)
			return
		}
		// ponytail: renders the whole log per request; serve from an offset if logs outgrow it.
		b, err := os.ReadFile(filepath.Join(root, owner, repo, "runs", id, "log"))
		if err != nil && !os.IsNotExist(err) {
			http.Error(w, "cannot read log", http.StatusInternalServerError)
			return
		}
		lines := RenderLog(b)
		if lines == nil {
			lines = []LogLine{}
		}
		writeJSON(w, lines)
	})
	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no streaming", http.StatusInternalServerError)
			return
		}
		ch, done := changes.Subscribe()
		defer done()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		fmt.Fprint(w, ": connected\n\n")
		flusher.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ch:
				fmt.Fprint(w, "data: changed\n\n")
				flusher.Flush()
			}
		}
	})
	mux.Handle("GET /", http.FileServerFS(web))
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write: %v", err)
	}
}
