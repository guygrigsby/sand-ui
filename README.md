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

    make install        # builds, installs, starts a systemd --user unit with linger
    ssh -L 7345:localhost:7345 box    # then http://localhost:7345 on the Mac

It listens on `127.0.0.1:7345` because a log holds whatever the agent read. `-addr` moves it,
and answers only to `localhost` and IP addresses unless `-host` names more (the box's tailnet
name, say), so a rebound DNS name cannot reach it on any address.
`-root` points it at a different sand `remote_dir`. Updates come from file events (fsnotify),
pushed to the page over SSE.

Development: `make check` is the gate. `cd web && npm run dev` serves the page with hot reload
and proxies `/api` to a running `sand-ui`.
