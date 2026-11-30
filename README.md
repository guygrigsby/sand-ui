# sand-ui

A page on the box that shows what every [sand](https://github.com/guygrigsby/sand) agent is
doing: each assignment by agent name with its Jira ticket, branch, state and PR, and every run
with its log as it grows. It reads the files sand already writes under
`~/.sand/<owner>/<repo>/` (`tickets/<KEY>/`, `runs/<id>/`) and derives every state the way
sand's tickets spec does. A run with no `end.md` is running while its systemd unit is up and lost
when the unit is gone.

It writes one thing. A Jira CSV uploaded on the page is checked against the same rules
`sand new` applies, shown ticket by ticket, and on Send goes byte for byte to
`<owner>/<repo>/inbox/<UTC time>-<name>.csv`. The Mac takes it from there and moves it to
`inbox/done/`, or `inbox/rejected/` with an `.error` beside it, and the page shows which. The Mac
half is sand's, and not built yet: until it is, a CSV waits in the inbox.

    make install        # builds, installs, starts a systemd --user unit with linger,
                        # and puts it on the tailnet with tailscale serve
    make redeploy       # the same, then restarts the unit onto the new binary

Then open `https://<box>.<tailnet>.ts.net`. `tailscale serve` gives it HTTPS on the tailnet only,
and sand-ui answers only the Tailscale logins given with `-login`, read from the header serve
sets and a caller cannot forge through it. `make install` takes the box's tailnet name and your
login from tailscaled; `TS_HOST=` and `TS_LOGIN=` override them, both empty for localhost only.

Behind serve it listens on `/run/user/<uid>/sand-ui.sock`, mode 0600, rather than loopback TCP:
anything on the box can send a request to loopback with whatever `Tailscale-User-Login` it likes,
and only this user and tailscaled can open the socket. With no tailnet it is `127.0.0.1:7345`.
A log holds whatever the agent read. `-addr` moves it,
and answers only to `localhost` and IP addresses unless `-host` names more (the box's tailnet
name, say), so a rebound DNS name cannot reach it on any address.
`-root` points it at a different sand `remote_dir`. Updates come from file events (fsnotify),
pushed to the page over SSE.

Development: `make check` is the gate. `cd web && npm run dev` serves the page with hot reload
and proxies `/api` to a running `sand-ui`.
