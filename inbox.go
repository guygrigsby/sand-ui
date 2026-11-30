package main

// The inbox is where a Jira CSV uploaded on the page waits for the Mac: sand new runs there,
// because the box has no sand, no gh and no way to reach the Mac. The page writes
// <owner>/<repo>/inbox/<UTC yyyymmdd-hhmmss>-<name>.csv byte for byte, through a .tmp and a
// rename so the Mac never reads half a file. The Mac moves what it took to inbox/done/, and what
// it could not parse to inbox/rejected/ with <name>.error beside it. Shape agreed with sand.

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Ticket is one row of a Jira CSV, as sand new will read it.
type Ticket struct {
	Key         string `json:"key"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
}

// ParseTickets reads a Jira CSV the way sand's ParseTicketsCSV does, so the page refuses what
// the Mac would: by header name, the first of a repeated header, a BOM allowed, Issue key and
// Summary required, and one bad row fails the file, naming the row. Keep the two in step.
func ParseTickets(r io.Reader) ([]Ticket, error) {
	rows := csv.NewReader(r)
	rows.FieldsPerRecord = -1
	header, err := rows.Read()
	if err != nil {
		return nil, fmt.Errorf("reading the CSV header: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		if _, seen := col[h]; !seen {
			col[h] = i
		}
	}
	for _, need := range []string{"issue key", "summary"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("the CSV has no %q column; it needs Issue key and Summary, and reads Description when there is one", need)
		}
	}
	field := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	tickets := []Ticket{}
	for n := 2; ; n++ {
		rec, err := rows.Read()
		if errors.Is(err, io.EOF) {
			if len(tickets) == 0 {
				return nil, errors.New("the CSV has a header and no tickets")
			}
			return tickets, nil
		}
		if err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", n, err)
		}
		t := Ticket{
			Key:         strings.TrimSpace(field(rec, "issue key")),
			Summary:     strings.TrimSpace(field(rec, "summary")),
			Description: strings.TrimSpace(field(rec, "description")),
		}
		if !ticketKey.MatchString(t.Key) {
			return nil, fmt.Errorf("CSV row %d: %q is not a Jira key like PLAT-123", n, t.Key)
		}
		if t.Summary == "" || strings.ContainsAny(t.Summary, "\r\n") {
			return nil, fmt.Errorf("CSV row %d: %s needs a one-line summary", n, t.Key)
		}
		tickets = append(tickets, t)
	}
}

// InboxFile is one CSV in a repo's inbox, where it is in the Mac's hands.
type InboxFile struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	Name  string `json:"name"`
	State string `json:"state"`           // waiting, done or rejected
	Error string `json:"error,omitempty"` // sand's words, for a rejected one
}

// Inbox lists every CSV in every repo's inbox, newest first.
func Inbox(root string) []InboxFile {
	out := []InboxFile{}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return out
	}
	defer rt.Close()
	for state, pat := range map[string]string{"waiting": "*/*/inbox/*.csv", "done": "*/*/inbox/done/*.csv", "rejected": "*/*/inbox/rejected/*.csv"} {
		paths, _ := fs.Glob(rt.FS(), pat)
		for _, p := range paths {
			parts := strings.Split(p, "/")
			f := InboxFile{Owner: parts[0], Repo: parts[1], Name: path.Base(p), State: state}
			if state == "rejected" {
				if b, ok := readTail(rt, p+".error", recordLimit); ok {
					f.Error = strings.TrimSpace(string(b))
				}
			}
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// uploadLimit is the largest CSV taken. A Jira export of a few hundred tickets is well under it.
const uploadLimit = 10 << 20

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// inboxName is the file an upload is stored as: when, then the uploaded name made safe.
func inboxName(now time.Time, upload string) string {
	n := strings.TrimSuffix(path.Base(strings.ReplaceAll(upload, `\`, "/")), ".csv")
	n = strings.Trim(unsafeName.ReplaceAllString(n, "-"), ".-")
	if n == "" {
		n = "tickets"
	}
	return now.UTC().Format("20060102-150405") + "-" + n + ".csv"
}

// CommitUpload writes a CSV into owner/repo's inbox under root and returns its name. The repo
// has to exist under root already: the page offers only repos sand has used here, and an
// upload is never what creates one.
func CommitUpload(root, owner, repo, name string, csv []byte) (string, error) {
	rt, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer rt.Close()
	repoDir := path.Join(owner, repo)
	if st, err := rt.Stat(repoDir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("sand has no %s on this box", repoDir)
	}
	dir := path.Join(repoDir, "inbox")
	if err := rt.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	final := path.Join(dir, inboxName(time.Now(), name))
	if _, err := rt.Lstat(final); err == nil {
		return "", fmt.Errorf("%s is already in the inbox; upload again in a second", path.Base(final))
	}
	f, err := rt.OpenFile(final+".tmp", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, werr := f.Write(csv)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		rt.Remove(final + ".tmp")
		return "", werr
	}
	if err := rt.Rename(final+".tmp", final); err != nil {
		rt.Remove(final + ".tmp")
		return "", err
	}
	return path.Base(final), nil
}

// Repos is every owner/repo directory sand has made under root, the places an upload can go.
func Repos(root string) []string {
	out := []string{}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return out
	}
	defer rt.Close()
	dirs, _ := fs.Glob(rt.FS(), "*/*")
	for _, d := range dirs {
		if st, err := rt.Lstat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}
