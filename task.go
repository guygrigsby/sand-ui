package main

// A one-off task is work typed on the page rather than exported from Jira. It goes to the inbox as
// a one-row CSV, so sand new --inbox lists it, asks and assigns it like any other ticket. A task
// with a Jira issue keeps that key; one without gets the next task number, from 10000 up, so its
// branch and its directory under tickets/ have a key like every other.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	firstTask    = 10000
	taskNumber   = "task-number" // under root: the next number to hand out
	requirements = 64 << 10      // the most a task's requirements may say
	summaryRunes = 200
)

// ponytail: one lock in one process; a second writer of task-number would need a file lock.
var taskMu sync.Mutex

// AddTask writes a one-off task into owner/repo's inbox and returns its key and the inbox file.
func AddTask(root, owner, repo, text, key string) (string, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", Refusal{http.StatusUnprocessableEntity, "say what the task is"}
	}
	if len(text) > requirements {
		return "", "", Refusal{http.StatusRequestEntityTooLarge, fmt.Sprintf("the requirements are over %d KB", requirements>>10)}
	}
	summary, _, _ := strings.Cut(text, "\n")
	summary = strings.TrimSpace(summary)
	if utf8.RuneCountInString(summary) > summaryRunes {
		summary = string([]rune(summary)[:summaryRunes-1]) + "…"
	}

	taskMu.Lock()
	defer taskMu.Unlock()
	if key = strings.TrimSpace(key); !jiraKey.MatchString(key) {
		n, err := nextTask(root)
		if err != nil {
			return "", "", err
		}
		key = strconv.Itoa(n)
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.WriteAll([][]string{{"Issue key", "Summary", "Description"}, {key, summary, text}})
	if err := w.Error(); err != nil {
		return "", "", err
	}
	name, err := CommitUpload(root, owner, repo, "task-"+key+".csv", b.Bytes())
	if err != nil {
		return "", "", Refusal{http.StatusConflict, err.Error()}
	}
	return key, name, nil
}

// nextTask hands out the next task number and records the one after it. The number is above every
// task key already in use anywhere under root, in an assignment or an inbox CSV, so a lost or edited
// task-number file never makes two tasks share a key and a branch.
func nextTask(root string) (int, error) {
	rt, err := os.OpenRoot(root)
	if err != nil {
		return 0, err
	}
	defer rt.Close()
	n := firstTask
	if b, ok := readTail(rt, taskNumber, 64); ok {
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && v > n {
			n = v
		}
	}
	for _, k := range taskKeysInUse(rt) {
		if k >= n {
			n = k + 1
		}
	}
	if err := replace(rt, taskNumber, []byte(strconv.Itoa(n+1)+"\n")); err != nil {
		return 0, err
	}
	return n, nil
}

// taskKeysInUse is every numeric ticket key under rt: assignments, and tickets in any inbox CSV.
func taskKeysInUse(rt *os.Root) []int {
	var keys []int
	add := func(k string) {
		if taskKey.MatchString(k) {
			if v, err := strconv.Atoi(k); err == nil {
				keys = append(keys, v)
			}
		}
	}
	for _, d := range glob(rt, "tickets/*") {
		add(path.Base(d))
	}
	for _, pat := range []string{"inbox/*.csv", "inbox/*.csv.taking", "inbox/done/*.csv", "inbox/rejected/*.csv"} {
		for _, p := range glob(rt, pat) {
			if b, ok := readTail(rt, p, uploadLimit); ok {
				if tickets, err := ParseTickets(bytes.NewReader(b)); err == nil {
					for _, t := range tickets {
						add(t.Key)
					}
				}
			}
		}
	}
	return keys
}
