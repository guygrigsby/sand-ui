// sand-ui serves a page on the box that shows every assignment and agent run sand started, what
// each one is doing now, and its log, from the files under ~/.sand. It reads them, and writes
// only one thing: a Jira CSV uploaded into a repo's inbox for the Mac to take.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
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
	// Cross-origin protection because the page now writes: without it any site open in the
	// browser could POST a CSV to localhost, and the Mac would start agents on its tickets.
	handler := http.NewCrossOriginProtection().Handler(routes(*root, changes, web))
	log.Fatal(http.ListenAndServe(*addr, localOnly(*addr, handler)))
}

// localOnly refuses, on a loopback listener, any request not addressed to a loopback name. The
// listener alone does not keep a page on another site out: DNS rebinding points that site's
// name at 127.0.0.1, and the browser then lets its script read the logs. A non-loopback addr
// is the operator choosing who can reach it, so it passes as is.
func localOnly(addr string, next http.Handler) http.Handler {
	if !loopback(addr) {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "sand-ui answers only to localhost", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loopback reports whether a host, with or without its port, names this machine's loopback.
func loopback(hostport string) bool {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	ip := net.ParseIP(h)
	return h == "localhost" || ip != nil && ip.IsLoopback()
}

func routes(root string, changes *Changes, web fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/board", func(w http.ResponseWriter, r *http.Request) {
		runs := Runs(root, Units())
		writeJSON(w, map[string]any{
			"runs": runs, "assignments": Assignments(root, runs), "inbox": Inbox(root), "repos": Repos(root),
		})
	})
	// The CSV is the body, its file name the name parameter. With check set it is only parsed,
	// so the page can show the tickets before anything lands where the Mac will act on it.
	mux.HandleFunc("POST /api/inbox/{owner}/{repo}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, uploadLimit))
		if err != nil {
			http.Error(w, fmt.Sprintf("the CSV is over %d MB", uploadLimit>>20), http.StatusRequestEntityTooLarge)
			return
		}
		tickets, err := ParseTickets(bytes.NewReader(b))
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		res := map[string]any{"tickets": tickets}
		if r.URL.Query().Get("check") == "" {
			name, err := CommitUpload(root, owner, repo, r.URL.Query().Get("name"), b)
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			res["file"] = name
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("GET /api/runs/{owner}/{repo}/{id}/log", func(w http.ResponseWriter, r *http.Request) {
		owner, repo, id := r.PathValue("owner"), r.PathValue("repo"), r.PathValue("id")
		if !segment.MatchString(owner) || !segment.MatchString(repo) || !segment.MatchString(id) {
			http.Error(w, "bad run", http.StatusBadRequest)
			return
		}
		rt, err := os.OpenRoot(root)
		if err != nil {
			http.Error(w, "cannot read runs", http.StatusInternalServerError)
			return
		}
		defer rt.Close()
		// ponytail: re-renders the last logLimit bytes per request; serve from an offset if that gets slow.
		b, _ := readTail(rt, path.Join(owner, repo, "runs", id, "log"), logLimit)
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
