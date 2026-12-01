package main

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAssignments(t *testing.T) {
	root := t.TempDir()
	tickets := filepath.Join(root, "guygrigsby", "sand", "tickets")
	ticket := func(key, agent, at string) {
		writeFile(t, filepath.Join(tickets, key, "ticket.md"), "---\nkey: "+key+"\nsummary: do "+key+
			"\nsource: csv\nagent: "+agent+"\nbranch: guy/"+key+"-x\nworktree: /w\nbase: origin/main\nbase_commit: abc\ncreated_at: "+at+"\n---\n\nthe body\n")
	}
	ticket("PLAT-1", "baal", "2026-11-30T01:00:00Z")
	// sand's triage picks a model tier for each ticket and says why.
	if b, err := os.ReadFile(filepath.Join(tickets, "PLAT-1", "ticket.md")); err == nil {
		os.WriteFile(filepath.Join(tickets, "PLAT-1", "ticket.md"), []byte(strings.Replace(string(b), "agent: baal\n", "agent: baal\ntier: opus\ntier_reason: cross-cutting auth change\n", 1)), 0o644)
	}
	ticket("PLAT-2", "grendel", "2026-11-30T02:00:00Z")
	ticket("PLAT-3", "hydra", "2026-11-30T03:00:00Z")
	ticket("PLAT-4", "kraken", "2026-11-30T04:00:00Z")
	writeFile(t, filepath.Join(tickets, "PLAT-4", "withdrawn.md"), "---\nreason: dup\nwithdrawn_at: x\n---\n")
	writeFile(t, filepath.Join(tickets, "PLAT-1", "pr-title.txt"), "Do one\n")
	writeFile(t, filepath.Join(tickets, "notakey", "ticket.md"), "---\nkey: x\n---\n")

	runs := []Run{ // newest first, as Runs returns them
		{ID: "3", Owner: "guygrigsby", Repo: "sand", Ticket: "PLAT-2", State: "running", Activity: "Edit a.go"},
		{ID: "2", Owner: "guygrigsby", Repo: "sand", Ticket: "PLAT-1", State: "finished"},
		{ID: "1", Owner: "guygrigsby", Repo: "sand", Ticket: "PLAT-2", State: "failed"},
		{ID: "0", Owner: "other", Repo: "sand", Ticket: "PLAT-3", State: "running"},
	}
	got := Assignments(root, runs)
	want := []struct{ key, agent, state, lastRun string }{
		{"PLAT-4", "kraken", "withdrawn", ""},
		{"PLAT-3", "hydra", "queued", ""},
		{"PLAT-2", "grendel", "running", "3"},
		{"PLAT-1", "baal", "idle", "2"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d assignments: %+v", len(got), got)
	}
	for i, w := range want {
		a := got[i]
		if a.Key != w.key || a.Agent != w.agent || a.State != w.state || a.LastRun != w.lastRun {
			t.Errorf("%d = %s %s %s run %q, want %+v", i, a.Key, a.Agent, a.State, a.LastRun, w)
		}
	}
	if got[3].Tier != "opus" || got[3].TierReason != "cross-cutting auth change" {
		t.Errorf("tier = %q %q", got[3].Tier, got[3].TierReason)
	}
	if got[3].PRTitle != "Do one" || got[3].Description != "the body" || got[3].Branch != "guy/PLAT-1-x" {
		t.Errorf("PLAT-1 = %+v", got[3])
	}
	if got[0].Withdrawal == nil || got[0].Withdrawal.Reason != "dup" {
		t.Errorf("withdrawal = %+v", got[0].Withdrawal)
	}
}

func TestParseTickets(t *testing.T) {
	ok := "\ufeffSummary,Issue key,Labels,Description,Labels\n\"Fix, it\",PLAT-12,a,\"line one\n\nline two\",b\nAdd,OPS-3,,,\n"
	got, err := ParseTickets(strings.NewReader(ok))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Ticket{"PLAT-12", "Fix, it", "line one\n\nline two"}) || got[1].Key != "OPS-3" {
		t.Errorf("got %+v", got)
	}
	for csv, want := range map[string]string{
		"Summary,Description\nx,y\n":          `no "issue key" column`,
		"Issue key,Summary\nplat-1,x\n":       "row 2",
		"Issue key,Summary\nPLAT-1,x\nP-2,\n": "row 3",
		"Issue key,Summary\n":                 "no ticket rows under the header",
	} {
		if _, err := ParseTickets(strings.NewReader(csv)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want %q", csv, err, want)
		}
	}
}

func TestUpload(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "guygrigsby", "sand"), 0o755)
	srv := httptest.NewServer(http.NewCrossOriginProtection().Handler(routes(root, &Changes{subs: map[chan struct{}]struct{}{}}, os.DirFS(t.TempDir()))))
	defer srv.Close()
	csv := "Issue key,Summary\r\nPLAT-1,Do it\r\n"
	post := func(path string, origin string) int {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(csv))
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	inbox := filepath.Join(root, "guygrigsby", "sand", "inbox")
	if c := post("/api/inbox/guygrigsby/sand?check=1&name=x.csv", ""); c != 200 {
		t.Fatalf("check: %d", c)
	}
	if _, err := os.Stat(inbox); err == nil {
		t.Fatal("check wrote the inbox")
	}
	if c := post("/api/inbox/guygrigsby/sand?name=../../My%20Export.csv", "https://evil.example"); c != 403 {
		t.Errorf("cross-site upload: %d, want 403", c)
	}
	if c := post("/api/inbox/nobody/repo?name=x.csv", ""); c != 409 {
		t.Errorf("unknown repo: %d, want 409", c)
	}
	if c := post("/api/inbox/guygrigsby/sand?name=../../My%20Export.csv", ""); c != 200 {
		t.Fatalf("upload: %d", c)
	}
	// keys keeps only the picked rows; keys with nothing picked stores nothing.
	csv3 := "Issue key,Summary\nPLAT-1,One\nPLAT-2,Two\nPLAT-3,Three\n"
	pick := func(q string) (int, string) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/inbox/guygrigsby/sand?name=pick.csv"+q, strings.NewReader(csv3))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if c, _ := pick("&keys="); c != 422 {
		t.Errorf("nothing picked: %d, want 422", c)
	}
	if c, body := pick("&keys=PLAT-3,PLAT-1"); c != 200 || !strings.Contains(body, "pick.csv") {
		t.Fatalf("pick: %d %s", c, body)
	}
	picked := must(filepath.Glob(filepath.Join(inbox, "*-pick.csv")))
	if len(picked) != 1 {
		t.Fatalf("picked files = %v", picked)
	}
	if b, _ := os.ReadFile(picked[0]); string(b) != "Issue key,Summary\nPLAT-1,One\nPLAT-3,Three\n" {
		t.Errorf("stored %q", b)
	}
	os.Remove(picked[0])

	files, _ := filepath.Glob(filepath.Join(inbox, "*"))
	if len(files) != 1 || !strings.HasSuffix(files[0], "-My-Export.csv") {
		t.Fatalf("inbox = %v", files)
	}
	if b, _ := os.ReadFile(files[0]); !bytes.Equal(b, []byte(csv)) {
		t.Errorf("stored %q, want the upload byte for byte", b)
	}
	if _, err := os.Stat(filepath.Join(root, "nobody")); err == nil {
		t.Error("an upload created a repo directory")
	}

	// A repo or inbox that is a link goes wherever the link does, and the page would say otherwise.
	os.MkdirAll(filepath.Join(root, "guygrigsby", "redir"), 0o755)
	os.Symlink("../sand/inbox", filepath.Join(root, "guygrigsby", "redir", "inbox"))
	os.Symlink("sand", filepath.Join(root, "guygrigsby", "alias"))
	for _, repo := range []string{"redir", "alias"} {
		if c := post("/api/inbox/guygrigsby/"+repo+"?name=x.csv", ""); c != 409 {
			t.Errorf("upload through a linked %s: %d, want 409", repo, c)
		}
	}
	if c := post("/api/inbox/guygrigsby/sand?name="+strings.Repeat("n", 300)+".csv", ""); c != 200 {
		t.Errorf("long name: %d, want 200", c)
	}
	os.RemoveAll(filepath.Join(root, "guygrigsby", "redir"))
	for _, f := range must(filepath.Glob(filepath.Join(inbox, "*-nnnn*"))) {
		os.Remove(f)
	}

	os.MkdirAll(filepath.Join(inbox, "rejected"), 0o755)
	os.WriteFile(filepath.Join(inbox, "rejected", "20261130-000000-bad.csv"), nil, 0o644)
	os.WriteFile(filepath.Join(inbox, "rejected", "20261130-000000-bad.csv.error"), []byte("CSV row 3: bad key\n"), 0o644)
	got := Inbox(root)
	if len(got) != 2 || got[0].State != "waiting" || got[1].State != "rejected" || got[1].Error != "CSV row 3: bad key" {
		t.Errorf("inbox = %+v", got)
	}
	// A file in the inbox says which tickets it holds, so they stay visible once added; one that
	// does not parse holds none.
	if len(got[0].Tickets) != 1 || got[0].Tickets[0] != (Ticket{Key: "PLAT-1", Summary: "Do it"}) || got[1].Tickets != nil {
		t.Errorf("inbox tickets = %+v / %+v", got[0].Tickets, got[1].Tickets)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Picking tickets keeps the header and the picked rows exactly as Jira wrote them, quoting,
// line endings and multi-line descriptions included, so sand reads the same tickets the page
// showed and nothing is re-encoded on the way.
func TestPickTickets(t *testing.T) {
	csv := "Issue key,Summary,Description\r\n" +
		"PLAT-1,\"One, with a comma\",\"line one\r\n\r\nline two\"\r\n" +
		"PLAT-2,Two,\r\n" +
		"PLAT-3,Three,\"\"\"quoted\"\"\""
	got, tickets, err := PickTickets([]byte(csv), []string{"PLAT-3", "PLAT-1"})
	if err != nil {
		t.Fatal(err)
	}
	want := "Issue key,Summary,Description\r\n" +
		"PLAT-1,\"One, with a comma\",\"line one\r\n\r\nline two\"\r\n" +
		"PLAT-3,Three,\"\"\"quoted\"\"\""
	if string(got) != want {
		t.Errorf("picked\n%q\nwant\n%q", got, want)
	}
	if len(tickets) != 2 || tickets[0].Key != "PLAT-1" || tickets[1].Description != `"quoted"` {
		t.Errorf("tickets = %+v", tickets)
	}
	if again, err := ParseTickets(bytes.NewReader(got)); err != nil || len(again) != 2 {
		t.Errorf("picked file does not parse back: %v %+v", err, again)
	}
	for _, c := range []struct {
		keys []string
		want string
	}{{[]string{"PLAT-9"}, "PLAT-9 is not in the CSV"}, {[]string{}, "pick at least one ticket"}} {
		if _, _, err := PickTickets([]byte(csv), c.keys); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("keys %q: err %v, want %q", c.keys, err, c.want)
		}
	}
	if all, _, err := PickTickets([]byte(csv), nil); err != nil || string(all) != csv {
		t.Errorf("no keys should keep the file whole: %v", err)
	}
}

// sand new --inbox takes only files named like this, and skips the rest with a warning, so every
// name the page stores has to match it whatever the operator's file was called.
func TestInboxNameIsOneSandTakes(t *testing.T) {
	sandTakes := regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9._-]*\.csv\z`) // sand's tickets.go, inboxName
	at := time.Date(2026, 11, 30, 23, 39, 0, 0, time.UTC)
	for _, upload := range []string{"Sprint 42 (final).csv", "../../etc/passwd", `C:\Users\guy\Jira ✓.CSV`, ".csv", "....csv", "", "-x.csv", strings.Repeat("é", 200) + ".csv"} {
		if n := inboxName(at, upload); !sandTakes.MatchString(n) {
			t.Errorf("%q stored as %q, which sand new --inbox skips", upload, n)
		}
	}
}

// A ticket's help and audit runs are other agents in its worktree: they say what is happening on
// the ticket, not how its own agent stands.
func TestAssignmentStateFollowsItsAgent(t *testing.T) {
	run := func(id, kind, state string) Run {
		return Run{ID: id, Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: kind, State: state, Activity: "doing " + id}
	}
	for _, c := range []struct {
		name  string
		runs  []Run
		state string
	}{
		{"agent finished, audit failed", []Run{run("2", "audit", "failed"), run("1", "work", "finished")}, "idle"},
		{"agent finished, helper running", []Run{run("2", "help", "running"), run("1", "work", "finished")}, "idle"},
		{"agent resumed and running", []Run{run("3", "resume", "running"), run("2", "help", "finished"), run("1", "work", "finished")}, "running"},
		{"agent failed, audit finished", []Run{run("2", "audit", "finished"), run("1", "work", "failed")}, "failed"},
		{"only a helper", []Run{run("1", "help", "running")}, "queued"},
	} {
		a := Assignment{Key: "PLAT-1", Owner: "o", Repo: "r"}
		if got := assignmentState(&a, c.runs); got != c.state {
			t.Errorf("%s: state %q, want %q", c.name, got, c.state)
		}
		if a.LastRun != c.runs[0].ID || a.Activity != c.runs[0].Activity {
			t.Errorf("%s: last run %q %q, want the newest on the ticket", c.name, a.LastRun, a.Activity)
		}
	}
}

// sand's dispatcher audits a finished branch, then resumes the agent with the findings. Its
// markers in tickets/<key>/ move the state on while the agent's own run has ended. The markers are
// the agent's to write, so the state also checks them against the runs, the way sand up does.
func TestAssignmentAudit(t *testing.T) {
	const (
		workID   = "20261201-100000-aaaaaa"
		auditID  = "20261201-110000-bbbbbb"
		resumeID = "20261201-120000-cccccc"
	)
	run := func(id, kind, state string) Run {
		return Run{ID: id, Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: kind, State: state}
	}
	work, audit := run(workID, "work", "finished"), run(auditID, "audit", "finished")
	started := "run: " + auditID
	done := "outcome: done\nrun: " + auditID
	resumed := "run: " + resumeID
	for _, c := range []struct {
		name     string
		markers  map[string]string
		runs     []Run
		auditLog string
		state    string
	}{
		{"no audit yet", nil, []Run{work}, "", "idle"},
		{"audit running", map[string]string{"audit-run.md": started + "\nstarted_at: x"}, []Run{run(auditID, "audit", "running"), work}, "", "auditing"},
		{"audit failed", map[string]string{"audit-run.md": started, "audit.md": "outcome: failed\nrun: " + auditID}, []Run{audit, work}, "no login", "audit-failed"},
		{"report in, resume not started", map[string]string{"audit-run.md": started, "audit.md": done}, []Run{audit, work}, "AUDIT REPORT\n", "answering-audit"},
		{"answering", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": resumed},
			[]Run{run(resumeID, "resume", "running"), audit, work}, "AUDIT REPORT\n", "answering-audit"},
		{"answered", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": resumed},
			[]Run{run(resumeID, "resume", "finished"), audit, work}, "AUDIT REPORT\n", "idle"},
		{"no session to resume", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": "run: none"},
			[]Run{audit, work}, "AUDIT REPORT\n", "idle"},
		{"report from no audit run", map[string]string{"audit-run.md": started, "audit.md": "outcome: done\nrun: " + workID, "audit-resumed.md": "run: none"},
			[]Run{audit, work}, "AUDIT REPORT\n", "audit-forged"},
		{"report not in the audit's log", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": "run: none"},
			[]Run{audit, work}, "error: no login\n", "audit-forged"},
		{"report from another ticket's audit", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": "run: none"},
			[]Run{{ID: auditID, Owner: "o", Repo: "r", Ticket: "PLAT-2", Kind: "audit", State: "finished"}, work}, "AUDIT REPORT\n", "audit-forged"},
		{"report run not a run id", map[string]string{"audit-run.md": started, "audit.md": "outcome: done\nrun: ../x", "audit-resumed.md": "run: none"},
			[]Run{audit, work}, "AUDIT REPORT\n", "audit-forged"},
		{"resumed in the work run", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": "run: " + workID},
			[]Run{audit, work}, "AUDIT REPORT\n", "audit-forged"},
		{"resumed in no run", map[string]string{"audit-run.md": started, "audit.md": done, "audit-resumed.md": resumed},
			[]Run{audit, work}, "AUDIT REPORT\n", "audit-forged"},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
		writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		for name, fm := range c.markers {
			writeFile(t, filepath.Join(dir, name), "---\n"+fm+"\n---\n\nthe report\n")
		}
		writeFile(t, filepath.Join(root, "o", "r", "runs", auditID, "log"), "thinking\n"+c.auditLog)
		got := Assignments(root, c.runs)
		if len(got) != 1 {
			t.Fatalf("%s: %d assignments", c.name, len(got))
		}
		if got[0].State != c.state {
			t.Errorf("%s: state %q, want %q", c.name, got[0].State, c.state)
		}
		if au := check(got[0], "audit"); c.markers["audit.md"] != "" && (au == nil || au.Report != "the report" || au.Run != auditID) {
			t.Errorf("%s: audit %+v", c.name, au)
		}
	}
}

// The log check reads in chunks, so the head can straddle two of them.
func TestLogHas(t *testing.T) {
	root := t.TempDir()
	body := strings.Repeat("x", logChunk-5) + "AUDIT REPORT\n"
	writeFile(t, filepath.Join(root, "log"), body)
	rt, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if !logHas(rt, "log", "AUDIT REPORT") {
		t.Error("missed a head across two chunks")
	}
	if logHas(rt, "log", "AUDIT REPORTS") {
		t.Error("found what is not there")
	}
	// A log past the cap is refused unread: the audited agent can pad its own audit's log, and
	// the board reads it on every fetch.
	writeFile(t, filepath.Join(root, "big"), "AUDIT REPORT\n"+strings.Repeat("x", logLimit))
	if logHas(rt, "big", "AUDIT REPORT") {
		t.Error("read a log past the cap")
	}
}

// An agent asks another for help under help/<id>/, and sand's dispatcher answers it and resumes
// the agent. The request shows on its ticket, and the agent waits on it until it is resumed.
func TestAssignmentHelp(t *testing.T) {
	work := Run{ID: "1", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "work", State: "finished"}
	helper := Run{ID: "2", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "help", State: "running"}
	for _, c := range []struct {
		name    string
		markers map[string]string
		runs    []Run
		state   string
	}{
		{"asked", nil, []Run{work}, "asking-help"},
		{"helper running", map[string]string{"helper.md": "helper: grendel\nrun: 2\nstarted_at: x"}, []Run{helper, work}, "asking-help"},
		{"answered", map[string]string{"helper.md": "helper: grendel\nrun: 2", "response.md": "helper: grendel\noutcome: finished"}, []Run{work}, "asking-help"},
		{"resumed", map[string]string{"helper.md": "helper: grendel\nrun: 2", "response.md": "helper: grendel\noutcome: finished", "resumed.md": "run: 3"},
			[]Run{{ID: "3", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "resume", State: "running"}, work}, "running"},
		{"refused, resumed", map[string]string{"response.md": "helper: none\noutcome: refused", "resumed.md": "run: none"}, []Run{work}, "idle"},
	} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		dir := filepath.Join(root, "o", "r", "help", "h1")
		writeFile(t, filepath.Join(dir, "request.md"), "---\nfrom: baal\nto: opus\nticket: PLAT-1\n---\n\nwhy does it hang?\n")
		writeFile(t, filepath.Join(root, "o", "r", "help", "h2", "request.md"), "---\nfrom: hydra\nto: opus\nticket: PLAT-9\n---\n\nnot this ticket\n")
		for name, fm := range c.markers {
			writeFile(t, filepath.Join(dir, name), "---\n"+fm+"\n---\n\nthe answer\n")
		}
		got := Assignments(root, c.runs)
		if len(got) != 1 {
			t.Fatalf("%s: %d assignments", c.name, len(got))
		}
		if got[0].State != c.state {
			t.Errorf("%s: state %q, want %q", c.name, got[0].State, c.state)
		}
		if len(got[0].Help) != 1 {
			t.Fatalf("%s: help %+v", c.name, got[0].Help)
		}
		h := got[0].Help[0]
		if h.ID != "h1" || h.From != "baal" || h.To != "opus" || h.Question != "why does it hang?" {
			t.Errorf("%s: request %+v", c.name, h)
		}
		if c.markers["response.md"] != "" && h.Answer != "the answer" {
			t.Errorf("%s: answer %q", c.name, h.Answer)
		}
		if c.markers["helper.md"] != "" && (h.Helper != "grendel" || h.HelperRun != "2") {
			t.Errorf("%s: helper %q run %q", c.name, h.Helper, h.HelperRun)
		}
	}
}

// sand's dispatcher leaves dispatch-error.md in a ticket's or a help request's directory when it
// cannot take the next step, and removes it once the step goes through.
func TestAssignmentStuck(t *testing.T) {
	work := Run{ID: "1", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "work", State: "finished"}
	for _, c := range []struct {
		name, file, state string
	}{
		{"ticket", "tickets/PLAT-1/dispatch-error.md", "stuck"},
		{"help request", "help/h1/dispatch-error.md", "stuck"},
		{"neither", "", "asking-help"},
	} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		writeFile(t, filepath.Join(root, "o", "r", "help", "h1", "request.md"), "---\nfrom: baal\nto: opus\nticket: PLAT-1\n---\n\nq\n")
		if c.file != "" {
			writeFile(t, filepath.Join(root, "o", "r", c.file), "---\nat: 2026-12-01T10:00:00Z\n---\n\nno worktree\n")
		}
		got := Assignments(root, []Run{work})
		if got[0].State != c.state {
			t.Errorf("%s: state %q, want %q", c.name, got[0].State, c.state)
		}
		e := got[0].DispatchError
		if h := got[0].Help[0].DispatchError; h != nil {
			e = h
		}
		if c.file != "" && (e == nil || e.Error != "no worktree" || e.At == "") {
			t.Errorf("%s: dispatch error %+v", c.name, e)
		}
	}
}

// After the audit's findings are answered, an Opus peer review runs the same way. sand up opens
// the PR only when both are answered by a resume run that finished, or by none.
func TestAssignmentPeerReview(t *testing.T) {
	const (
		workID   = "20261201-100000-aaaaaa"
		auditID  = "20261201-110000-bbbbbb"
		resumeID = "20261201-120000-cccccc"
		reviewID = "20261201-130000-dddddd"
		answerID = "20261201-140000-eeeeee"
	)
	run := func(id, kind, state string) Run {
		return Run{ID: id, Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: kind, State: state}
	}
	audited := map[string]string{"audit-run.md": "run: " + auditID, "audit.md": "outcome: done\nrun: " + auditID, "audit-resumed.md": "run: " + resumeID}
	with := func(m map[string]string) map[string]string {
		out := map[string]string{}
		maps.Copy(out, audited)
		maps.Copy(out, m)
		return out
	}
	base := []Run{run(resumeID, "resume", "finished"), run(auditID, "audit", "finished"), run(workID, "work", "finished")}
	for _, c := range []struct {
		name    string
		markers map[string]string
		runs    []Run
		state   string
	}{
		{"audit answered, no review yet", audited, base, "idle"},
		{"audit resume stopped", audited, []Run{run(resumeID, "resume", "stopped"), base[1], base[2]}, "failed"},
		{"review running", with(map[string]string{"peer-review-run.md": "run: " + reviewID}),
			append([]Run{run(reviewID, "peer-review", "running")}, base...), "peer-reviewing"},
		{"review failed", with(map[string]string{"peer-review-run.md": "run: " + reviewID, "peer-review.md": "outcome: failed\nrun: " + reviewID}),
			append([]Run{run(reviewID, "peer-review", "finished")}, base...), "peer-review-failed"},
		{"review in, not answered", with(map[string]string{"peer-review-run.md": "run: " + reviewID, "peer-review.md": "outcome: done\nrun: " + reviewID}),
			append([]Run{run(reviewID, "peer-review", "finished")}, base...), "answering-peer-review"},
		{"answering review", with(map[string]string{"peer-review-run.md": "run: " + reviewID, "peer-review.md": "outcome: done\nrun: " + reviewID, "peer-review-resumed.md": "run: " + answerID}),
			append([]Run{run(answerID, "resume", "running"), run(reviewID, "peer-review", "finished")}, base...), "answering-peer-review"},
		{"review answered", with(map[string]string{"peer-review-run.md": "run: " + reviewID, "peer-review.md": "outcome: done\nrun: " + reviewID, "peer-review-resumed.md": "run: " + answerID}),
			append([]Run{run(answerID, "resume", "finished"), run(reviewID, "peer-review", "finished")}, base...), "idle"},
		{"review from the audit run", with(map[string]string{"peer-review-run.md": "run: " + reviewID, "peer-review.md": "outcome: done\nrun: " + auditID, "peer-review-resumed.md": "run: none"}),
			append([]Run{run(reviewID, "peer-review", "finished")}, base...), "peer-review-forged"},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
		writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		for name, fm := range c.markers {
			writeFile(t, filepath.Join(dir, name), "---\n"+fm+"\n---\n\nthe report\n")
		}
		writeFile(t, filepath.Join(root, "o", "r", "runs", auditID, "log"), "AUDIT REPORT\n")
		writeFile(t, filepath.Join(root, "o", "r", "runs", reviewID, "log"), `{"type":"result","result":"PEER REVIEW\nfine"}`+"\n")
		got := Assignments(root, c.runs)
		if got[0].State != c.state {
			t.Errorf("%s: state %q, want %q", c.name, got[0].State, c.state)
		}
		if pr := check(got[0], "peer-review"); c.markers["peer-review.md"] != "" && (pr == nil || pr.Report != "the report") {
			t.Errorf("%s: peer review %+v", c.name, pr)
		}
	}
}

// check is the assignment's branch check named name, or nil.
func check(a Assignment, name string) *BranchCheck {
	for i := range a.Checks {
		if a.Checks[i].Name == name {
			return &a.Checks[i]
		}
	}
	return nil
}

// The Mac records merged.md when the ticket's PR merges and it has removed the worktree and
// branch: the assignment is over, and its agent is free.
func TestAssignmentMerged(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	writeFile(t, filepath.Join(dir, "merged.md"), "---\npr: https://github.com/o/r/pull/7\nhead: abc\nmerged_at: 2026-12-01T18:00:00Z\n---\n")
	writeFile(t, filepath.Join(root, "o", "r", "help", "h1", "request.md"), "---\nfrom: baal\nto: operator\nticket: PLAT-1\n---\n\nq\n")
	writeFile(t, filepath.Join(root, "o", "r", "help", "h1", "asked.md"), "---\nevent: question.asked\n---\n")
	got := Assignments(root, []Run{{ID: "1", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "work", State: "finished"}})
	if got[0].State != "merged" {
		t.Errorf("state %q, want merged", got[0].State)
	}
	if m := got[0].Merge; m == nil || m.PR != "https://github.com/o/r/pull/7" || m.MergedAt == "" {
		t.Errorf("merge %+v", m)
	}
	if got[0].LastRun != "1" {
		t.Errorf("last run %q: a merged ticket still shows the run it had", got[0].LastRun)
	}
	if !got[0].Help[0].Notified {
		t.Error("asked.md not read")
	}
}

// A running agent stays running on the page whatever its ticket's files say: merged.md and
// withdrawn.md are the agent's to write, and calling a working agent finished would hide it and
// its stop command from the operator.
func TestRunningOutranksFinalFiles(t *testing.T) {
	for _, name := range []string{"merged.md", "withdrawn.md"} {
		root := t.TempDir()
		dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
		writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		writeFile(t, filepath.Join(dir, name), "---\npr: https://github.com/o/r/pull/1\nreason: x\n---\n")
		got := Assignments(root, []Run{{ID: "1", Owner: "o", Repo: "r", Ticket: "PLAT-1", Kind: "work", State: "running"}})
		if got[0].State != "running" {
			t.Errorf("%s with a running run: state %q, want running", name, got[0].State)
		}
	}
}

// An agent can write any number of retried-* files, and the board reads them on every fetch, so
// only the newest are read.
func TestRetriesCapped(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	for i := range maxRetries + 10 {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("retried-20261201-%06d.md", i)), "---\noutcome: x\nretried_at: y\n---\n")
	}
	got := Assignments(root, nil)[0]
	if len(got.Retries) != maxRetries {
		t.Errorf("read %d retries, want %d", len(got.Retries), maxRetries)
	}
}
