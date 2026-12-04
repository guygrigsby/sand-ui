// sand-ui serves a page on the box that shows every assignment and agent run sand started, what
// each one is doing now, and its log, from the files under ~/.sand. It reads them, and writes
// only one thing: a Jira CSV uploaded into a repo's inbox for the Mac to take.
package main

import (
	"embed"
	"encoding/json"
	"errors"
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
	"syscall"
	"time"
)

//go:embed all:web/dist
var dist embed.FS

// segment is what an owner, repo or run id may be in a URL: one path element sand would make.
var segment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func main() {
	home, _ := os.UserHomeDir()
	addr := flag.String("addr", "127.0.0.1:7345", "listen address, or unix:<path> for a socket only this user can open; the logs hold whatever the agents read, so keep it private")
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
		Handler:           allowedHosts(allowedLogins(handler, list(*login)...), list(*hosts)...),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := listen(*addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(srv.Serve(ln))
}

// allowedHosts refuses any request whose Host is a name not given in names, wherever it
// listens. The listener alone does not keep a page on another site out: DNS rebinding points
// that site's name at this server, and the browser then lets its script read the logs and post
// to the inbox as if it were this page. An IP literal or localhost cannot be rebound, so those
// always pass; a name, such as the box's tailnet name, has to be given with -host.
// listen opens addr: a TCP address, or unix:<path> for a socket only this user can open. The
// socket is what tailscale serve proxies to. On loopback TCP anything on the box that can make a
// request with headers of its choosing, a proxy run for someone else included, could claim any
// Tailscale login; a 0600 socket is reachable only by this user and by tailscaled, as root.
func listen(addr string) (net.Listener, error) {
	sock, ok := strings.CutPrefix(addr, "unix:")
	if !ok {
		return net.Listen("tcp", addr)
	}
	if err := os.Remove(sock); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("removing the old socket: %w", err)
	}
	old := syscall.Umask(0o177) // created 0600, never briefly wider
	ln, err := net.Listen("unix", sock)
	syscall.Umask(old)
	return ln, err
}

func allowedHosts(next http.Handler, names ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		if h != "localhost" && net.ParseIP(h) == nil && !slices.Contains(names, h) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedLogins refuses any request that does not carry one of logins as its
// Tailscale-User-Login, the header tailscale serve sets to the caller's identity and strips from
// what the caller sent. Exposed on a shared tailnet, the Host check alone would let everyone the
// ACLs allow read every agent's log and queue tickets. With no logins it serves only requests
// that came straight to it, so a reinstall that lost -login while serve still forwards fails
// closed: serve, like any proxy, sets X-Forwarded-For.
func allowedLogins(next http.Handler, logins ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowed := r.Header.Get("X-Forwarded-For") == ""
		if len(logins) > 0 {
			allowed = slices.Contains(logins, r.Header.Get("Tailscale-User-Login"))
		}
		if !allowed {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func routes(root string, changes *Changes, web fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/board", func(w http.ResponseWriter, r *http.Request) {
		runs := Runs(root, units())
		writeJSON(w, map[string]any{
			"runs": runs, "assignments": Assignments(root, runs), "inbox": Inbox(root), "repos": Repos(root),
		})
	})
	// The CSV is the body, its file name the name parameter. With check set it is only parsed,
	// so the page can show the tickets before anything lands where the Mac will act on it. keys,
	// comma-separated, keeps only those tickets in what is stored.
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
		// keys, when given, picks the tickets to keep; given and empty means none were picked.
		var keys []string
		if q := r.URL.Query(); q.Has("keys") {
			keys = append([]string{}, list(q.Get("keys"))...)
		}
		picked, tickets, err := PickTickets(b, keys)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		res := map[string]any{"tickets": tickets}
		if r.URL.Query().Get("check") == "" {
			name, err := CommitUpload(root, owner, repo, r.URL.Query().Get("name"), picked)
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			res["file"] = name
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("POST /api/task/{owner}/{repo}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		var task struct{ Requirements, Key string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*requirements)).Decode(&task); err != nil {
			http.Error(w, "send the task as JSON: requirements, and key if it has one", http.StatusBadRequest)
			return
		}
		key, file, err := AddTask(root, owner, repo, task.Requirements, task.Key)
		if err != nil {
			answer(w, err)
			return
		}
		writeJSON(w, map[string]string{"key": key, "file": file})
	})
	mux.HandleFunc("POST /api/withdraw/{owner}/{repo}/{key}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		reason, err := io.ReadAll(http.MaxBytesReader(w, r.Body, recordLimit))
		if err != nil {
			http.Error(w, "the reason is too long", http.StatusRequestEntityTooLarge)
			return
		}
		answer(w, Withdraw(root, owner, repo, r.PathValue("key"), string(reason)))
	})
	mux.HandleFunc("POST /api/publish/{owner}/{repo}/{key}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		answer(w, RequestPublish(root, owner, repo, r.PathValue("key")))
	})
	mux.HandleFunc("POST /api/retry/{owner}/{repo}/{key}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		answer(w, RequestRetry(root, owner, repo, r.PathValue("key"), Runs(root, units())))
	})
	mux.HandleFunc("POST /api/reinstate/{owner}/{repo}/{key}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		answer(w, Reinstate(root, owner, repo, r.PathValue("key")))
	})
	mux.HandleFunc("POST /api/help/{owner}/{repo}/{id}/answer", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, recordLimit))
		if err != nil {
			http.Error(w, "the answer is too long", http.StatusRequestEntityTooLarge)
			return
		}
		answer(w, AnswerHelp(root, owner, repo, r.PathValue("id"), string(text)))
	})
	mux.HandleFunc("POST /api/inbox/{owner}/{repo}/{file}/remove", func(w http.ResponseWriter, r *http.Request) {
		owner, repo := r.PathValue("owner"), r.PathValue("repo")
		if !segment.MatchString(owner) || !segment.MatchString(repo) {
			http.Error(w, "bad repo", http.StatusBadRequest)
			return
		}
		answer(w, RemoveFromInbox(root, owner, repo, r.PathValue("file"), r.URL.Query().Get("key")))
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
	// An audit run's directory also holds the diff and commits sand's dispatcher gave the auditor.
	// They are the audited agent's work, so they go out as plain text the browser will not sniff.
	mux.HandleFunc("GET /api/runs/{owner}/{repo}/{id}/{file}", func(w http.ResponseWriter, r *http.Request) {
		owner, repo, id, file := r.PathValue("owner"), r.PathValue("repo"), r.PathValue("id"), r.PathValue("file")
		if !segment.MatchString(owner) || !segment.MatchString(repo) || !segment.MatchString(id) || (file != "diff.patch" && file != "commits.txt") {
			http.NotFound(w, r)
			return
		}
		rt, err := os.OpenRoot(root)
		if err != nil {
			http.Error(w, "cannot read runs", http.StatusInternalServerError)
			return
		}
		defer rt.Close()
		b, ok := readTail(rt, path.Join(owner, repo, "runs", id, file), logLimit)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(b)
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

// answer replies to an action: ok, the refusal's own status and words, or a failure logged here
// and reported without the paths in it.
func answer(w http.ResponseWriter, err error) {
	var no Refusal
	switch {
	case err == nil:
		writeJSON(w, map[string]bool{"ok": true})
	case errors.As(err, &no):
		http.Error(w, no.Why, no.Code)
	default:
		log.Printf("action: %v", err)
		http.Error(w, "it did not work; the server log says why", http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write: %v", err)
	}
}
