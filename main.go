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
	"slices"
	"strings"
	"time"
)

//go:embed all:web/dist
var dist embed.FS

// segment is what an owner, repo or run id may be in a URL: one path element sand would make.
var segment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func main() {
	home, _ := os.UserHomeDir()
	addr := flag.String("addr", "127.0.0.1:7345", "listen address; the logs hold whatever the agents read, so keep it private")
	hosts := flag.String("host", "", "comma-separated names besides localhost and IP addresses the page may be reached by, such as the box's tailnet name")
	login := flag.String("login", "", "comma-separated Tailscale logins allowed in; when set, only requests through tailscale serve from these get an answer")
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
	srv := &http.Server{
		Addr:              *addr,
		Handler:           allowedHosts(allowedLogins(handler, list(*login)...), list(*hosts)...),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

// allowedHosts refuses any request whose Host is a name not given in names, wherever it
// listens. The listener alone does not keep a page on another site out: DNS rebinding points
// that site's name at this server, and the browser then lets its script read the logs and post
// to the inbox as if it were this page. An IP literal or localhost cannot be rebound, so those
// always pass; a name, such as the box's tailnet name, has to be given with -host.
func allowedHosts(next http.Handler, names ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		if h != "localhost" && net.ParseIP(h) == nil && !slices.Contains(names, h) {
			http.Error(w, "sand-ui does not answer to "+h+"; name it with -host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedLogins refuses any request that does not carry one of logins as its
// Tailscale-User-Login, the header tailscale serve sets to the caller's identity and strips from
// what the caller sent. Exposed on a shared tailnet, the Host check alone would let everyone the
// ACLs allow read every agent's log and queue tickets. With no logins it lets everything through,
// for a page reached only on localhost.
func allowedLogins(next http.Handler, logins ...string) http.Handler {
	if len(logins) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(logins, r.Header.Get("Tailscale-User-Login")) {
			http.Error(w, "sand-ui is not yours to read", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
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

// list splits a comma-separated flag, with no empty entries.
func list(flag string) []string {
	var out []string
	for v := range strings.SplitSeq(flag, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write: %v", err)
	}
}
