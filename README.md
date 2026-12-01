# sand-ui

A page on the box that shows what every [sand](https://github.com/guygrigsby/sand) agent is
doing: each assignment by agent name with its Jira ticket, branch, state and PR, and every run
with its log as it grows. It reads the files sand already writes under
`~/.sand/<owner>/<repo>/` (`tickets/<KEY>/`, `runs/<id>/`) and derives every state the way
sand's tickets spec does. A run with no `end.md` is running while its systemd unit is up and lost
when the unit is gone.

It writes five things, and stops one. Withdrawing an agent from its inspector stops its run if
one is going: a unit named the way sand names its own and carrying the ticket in its `SAND_TICKET`
environment, which sand sets when it starts the unit and an agent cannot change. Then it writes
`tickets/<KEY>/withdrawn.md` with your reason; the worktree and branch stay. A ticket still
waiting in the inbox can be removed from its CSV, the other rows kept byte for byte. And it adds
CSVs to the inbox: A Jira CSV dropped on the Tickets page is checked against the same rules `sand
new` applies and shown ticket by ticket, each with a checkbox. Adding it writes
`<owner>/<repo>/inbox/<UTC time>-<name>.csv` on the box: the header and the picked rows, each byte
for byte as uploaded, or the whole file when every ticket is picked. Nothing is sent anywhere. The
box cannot reach the Mac, so the Mac takes the inbox: from any directory there, `sand new --inbox`
takes every repo's inbox at once, lists each waiting CSV's tickets, asks, assigns the ones you
confirm, and moves the file to `inbox/done/`, or to `inbox/rejected/` with an `.error` beside it
when you decline it or it does not parse. The page shows which.

An agent can ask you a question with a help request `to: operator`. The page shows it under
Needs you, and your answer is written as the request's `response.md`. The page then starts sand's
dispatcher once, and the dispatcher resumes the agent with your answer. The page answers only a
question from the agent on a ticket that is still assigned, and only the first answer. A withdrawn
ticket can be reinstated from its inspector. This sets `withdrawn.md` aside as
`withdrawn.reinstated-<UTC time>.md`, keeping the record, and starts the dispatcher once.

The Tickets page's One-off task button takes requirements typed on the page instead of a CSV: the
first line is the summary, all of it the description. A Jira key like `APER-123` is kept; with
none, or anything else, the task gets the next number from a counter in `~/.sand/task-number`,
from 10000 up and above every number already in use. It lands in the inbox as
`<UTC time>-task-<key>.csv`, a CSV like any other, so `sand new --inbox` asks about it the same
way.

    make install        # builds, installs, starts a systemd --user unit with linger,
                        # and puts it on the tailnet with tailscale serve
    make redeploy       # the same, then restarts the unit onto the new binary

Then open `https://<box>.<tailnet>.ts.net`. `tailscale serve` gives it HTTPS on the tailnet only,
and sand-ui answers only the Tailscale logins given with `-login`, read from the header serve
sets and a caller cannot forge through it. `make install` takes the box's tailnet name and your
login from tailscaled; `TS_HOST=` and `TS_LOGIN=` override them, both empty for localhost only.

Behind serve it listens on `/run/user/<uid>/sand-ui.sock`, mode 0600, rather than loopback TCP:
anything on the box can send a request to loopback with whatever `Tailscale-User-Login` it likes,
and only this user and tailscaled can open the socket. The agents run as this user, so the
login check keeps out the rest of the tailnet, not them. They can write every file the page reads
or writes anyway. So the page shows what the files say: a forged publish.md or merged.md reads as the Mac's
answer, and a forged retry.md reads as a retry. Nothing opens a PR without the Mac's dialog. With no tailnet it is `127.0.0.1:7345`.
A log holds whatever the agent read. `-addr` moves it,
and answers only to `localhost` and IP addresses unless `-host` names more (the box's tailnet
name, say), so a rebound DNS name cannot reach it on any address.
`-root` points it at a different sand `remote_dir`. Updates come from file events (fsnotify),
pushed to the page over SSE.

Development: `make check` is the gate. `cd web && npm run dev` serves the page with hot reload
and proxies `/api` to a running `sand-ui`.
