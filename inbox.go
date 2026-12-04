package main

// The inbox is where a Jira CSV uploaded on the page waits for the Mac: sand new runs there,
// because the box has no sand, no gh and no way to reach the Mac. Nothing is sent anywhere: the
// Mac comes and gets it with sand new --inbox, which lists the tickets and asks before any start. The page writes
// <owner>/<repo>/inbox/<UTC yyyymmdd-hhmmss>-<name>.csv byte for byte, through a .tmp and a
// rename so the Mac never reads half a file. The Mac moves what it took to inbox/done/, and what
// it could not parse to inbox/rejected/ with <name>.error beside it. Shape agreed with sand.

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Ticket is one row of a Jira CSV, as sand new will read it.
type Ticket struct {
	Key         string `json:"key"`
	Summary     string `json:"summary"`
	Description string `json:"description,omitempty"`
}

// ParseTickets reads a Jira CSV the way sand's ParseTicketsCSV does, so the page refuses what
// the Mac would: by header name, the first of a repeated header, a BOM allowed, Issue key and
// Summary required, and one bad row fails the file, naming the row. Keep the two in step.
func ParseTickets(r io.Reader) ([]Ticket, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	_, rows, err := parseRows(b)
	tickets := make([]Ticket, len(rows))
	for i, row := range rows {
		tickets[i] = row.ticket
	}
	return tickets, err
}

// PickTickets is the CSV cut down to the tickets keyed in keys: the header and those rows,
// each byte for byte as uploaded, in the file's order. nil keys keeps every ticket.
func PickTickets(b []byte, keys []string) ([]byte, []Ticket, error) {
	header, rows, err := parseRows(b)
	if err != nil {
		return nil, nil, err
	}
	if keys == nil {
		tickets := make([]Ticket, len(rows))
		for i, row := range rows {
			tickets[i] = row.ticket
		}
		return b, tickets, nil
	}
	if len(keys) == 0 {
		return nil, nil, errors.New("pick at least one ticket")
	}
	in := map[string]bool{}
	for _, row := range rows {
		in[row.ticket.Key] = true
	}
	for _, k := range keys {
		if !in[k] {
			return nil, nil, fmt.Errorf("%s is not in the CSV", k)
		}
	}
	out := append([]byte(nil), b[:header]...)
	var tickets []Ticket
	for _, row := range rows {
		if slices.Contains(keys, row.ticket.Key) {
			out = append(out, b[row.start:row.end]...)
			tickets = append(tickets, row.ticket)
		}
	}
	return out, tickets, nil
}

// row is one ticket and where its record sits in the uploaded bytes.
type row struct {
	ticket     Ticket
	start, end int64
}

// parseRows parses b and returns where the header ends and every ticket row with its byte span.
func parseRows(b []byte) (int64, []row, error) {
	rows := csv.NewReader(bytes.NewReader(b))
	rows.FieldsPerRecord = -1
	header, err := rows.Read()
	if err != nil {
		return 0, nil, fmt.Errorf("reading the CSV header: %w", err)
	}
	headerEnd := rows.InputOffset()
	col := map[string]int{}
	for i, h := range header {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		if _, seen := col[h]; !seen {
			col[h] = i
		}
	}
	for _, need := range []string{"issue key", "summary"} {
		if _, ok := col[need]; !ok {
			return 0, nil, fmt.Errorf("the CSV has no %q column; it needs Issue key and Summary, and reads Description when there is one", need)
		}
	}
	field := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	var out []row
	start := headerEnd
	for n := 2; ; n++ {
		rec, err := rows.Read()
		if errors.Is(err, io.EOF) {
			if len(out) == 0 {
				return 0, nil, errors.New("no ticket rows under the header")
			}
			return headerEnd, out, nil
		}
		if err != nil {
			return 0, nil, fmt.Errorf("CSV row %d: %w", n, err)
		}
		t := Ticket{
			Key:         strings.TrimSpace(field(rec, "issue key")),
			Summary:     strings.TrimSpace(field(rec, "summary")),
			Description: strings.TrimSpace(field(rec, "description")),
		}
		if !ticketKey.MatchString(t.Key) {
			return 0, nil, fmt.Errorf("CSV row %d: %q is not a Jira key like PLAT-123 or a task number", n, t.Key)
		}
		if t.Summary == "" || strings.ContainsAny(t.Summary, "\r\n") {
			return 0, nil, fmt.Errorf("CSV row %d: %s needs a one-line summary", n, t.Key)
		}
		end := rows.InputOffset()
		out = append(out, row{t, start, end})
		start = end
	}
}

// InboxFile is one CSV in a repo's inbox, where it is in the Mac's hands.
type InboxFile struct {
	Owner   string   `json:"owner"`
	Repo    string   `json:"repo"`
	Name    string   `json:"name"`
	State   string   `json:"state"`           // waiting, taking, done or rejected
	Error   string   `json:"error,omitempty"` // sand's words, for a rejected one
	Tickets []Ticket `json:"tickets"`         // key and summary of each, so they stay in sight once added
}

// Inbox lists every CSV in every repo's inbox, newest first.
func Inbox(root string) []InboxFile {
	out := []InboxFile{}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return out
	}
	defer rt.Close()
	// taking is a CSV sand new --inbox has claimed, F.taking, by a run still going or one that died;
	// the next sand new --inbox takes it either way. It is named here as the F it was.
	for state, pat := range map[string]string{"waiting": "inbox/*.csv", "taking": "inbox/*.csv.taking", "done": "inbox/done/*.csv", "rejected": "inbox/rejected/*.csv"} {
		for _, p := range glob(rt, pat) {
			parts := strings.Split(p, "/")
			f := InboxFile{Owner: parts[0], Repo: parts[1], Name: strings.TrimSuffix(path.Base(p), ".taking"), State: state}
			if state == "rejected" {
				if b, ok := readTail(rt, p+".error", recordLimit); ok {
					f.Error = strings.TrimSpace(string(b))
				}
			}
			// A file over the upload limit was not written by the page, and is read as holding none.
			if b, ok := readTail(rt, p, uploadLimit); ok {
				if tickets, err := ParseTickets(bytes.NewReader(b)); err == nil {
					for _, t := range tickets {
						f.Tickets = append(f.Tickets, Ticket{Key: t.Key, Summary: t.Summary})
					}
				}
			}
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// uploadLimit is the largest CSV taken. A few hundred Jira tickets is well under 1 MB, and each
// upload in flight costs many times its size to parse.
const uploadLimit = 2 << 20

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// inboxName is the file an upload is stored as: when, then the uploaded name made safe.
func inboxName(now time.Time, upload string) string {
	n := strings.TrimSuffix(path.Base(strings.ReplaceAll(upload, `\`, "/")), ".csv")
	n = strings.Trim(unsafeName.ReplaceAllString(n, "-"), ".-")
	if len(n) > 100 { // the file system's name limit is 255 bytes
		n = n[:100]
	}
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
	// Lstat, not Stat: a repo or an inbox that is a link would put the CSV in another repo's
	// inbox while the page said this one's. Repos lists only real directories for the same reason.
	repoDir := path.Join(owner, repo)
	if st, err := rt.Lstat(repoDir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("sand has no %s on this box", repoDir)
	}
	dir := path.Join(repoDir, "inbox")
	if err := rt.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("cannot make the %s inbox", repoDir)
	}
	if st, err := rt.Lstat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("the %s inbox is not a directory", repoDir)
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
	// The CSV is in the inbox whether or not the Mac hears of it: sand new --inbox takes it either way.
	if err := WriteEvent(root, Event{Type: "inbox.waiting", Repo: owner + "/" + repo, File: path.Base(final)}); err != nil {
		log.Printf("telling the Mac %s is waiting: %v", path.Base(final), err)
	}
	return path.Base(final), nil
}

// Repos is every owner/repo directory sand has made under root, the places an upload can go.
func Repos(root string) []string {
	rt, err := os.OpenRoot(root)
	if err != nil {
		return []string{}
	}
	defer rt.Close()
	return repoDirs(rt)
}

// repoDirs is every owner/repo under rt that is a directory and not a link to one. Everything
// is listed per repo from these, so a repo linked to another does not show its runs, tickets
// and inbox twice under two names.
func repoDirs(rt *os.Root) []string {
	out := []string{}
	dirs, _ := fs.Glob(rt.FS(), "*/*")
	for _, d := range dirs {
		owner, err := rt.Lstat(path.Dir(d))
		if err != nil || !owner.IsDir() {
			continue
		}
		if st, err := rt.Lstat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// glob is every match of pat under each real repo directory.
func glob(rt *os.Root, pat string) []string {
	var out []string
	for _, repo := range repoDirs(rt) {
		m, _ := fs.Glob(rt.FS(), path.Join(repo, pat))
		out = append(out, m...)
	}
	return out
}
