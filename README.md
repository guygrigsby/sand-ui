# sand-ui

A page on the box that shows every agent run [sand](https://github.com/guygrigsby/sand) started:
which repo, what kind of run, the branch it is on, what it is doing right now, and its log as it
grows. It reads the files sand already writes under `~/.sand/<owner>/<repo>/runs/<id>/`
(`run.md`, `log`, `end.md`) and never writes to them. A run with no `end.md` is running while
its systemd unit is up and lost when the unit is gone.

    make install        # builds, installs, starts a systemd --user unit with linger
    ssh -L 7345:localhost:7345 box    # then http://localhost:7345 on the Mac

It listens on `127.0.0.1:7345` because a log holds whatever the agent read. `-addr` moves it,
`-root` points it at a different sand `remote_dir`. Updates come from file events (fsnotify),
pushed to the page over SSE.

Development: `make check` is the gate. `cd web && npm run dev` serves the page with hot reload
and proxies `/api` to a running `sand-ui`.
