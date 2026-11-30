BIN := sand-ui
GO ?= go
UNIT := $(HOME)/.config/systemd/user/$(BIN).service
ADDR := 127.0.0.1:7345

# The page is reached through tailscale serve at this box's tailnet name, and answers only the
# logins named here. Both come from tailscaled, so the repo names nobody; override either, or
# set both empty for a page on localhost alone.
TS_HOST ?= $(shell tailscale status --json 2>/dev/null | jq -r '.Self.DNSName | rtrimstr(".")')
TS_LOGIN ?= $(shell tailscale status --json 2>/dev/null | jq -r '.User[.Self.UserID|tostring].LoginName')

.PHONY: build web test lint check install redeploy

build: web
	$(GO) build -o build/$(BIN) .

# The page is embedded in the binary, so every Go target needs it built first.
web: web/node_modules
	cd web && npm run build

web/node_modules: web/package-lock.json
	cd web && npm ci
	touch $@

test: web
	$(GO) test ./...

lint: web
	$(GO) vet ./...
	@out=$$(gofmt -l *.go); [ -z "$$out" ] || { echo "gofmt wants:"; echo "$$out"; exit 1; }
	cd web && npm run lint

check: lint test build

# A --user unit with linger, so the page outlives the login and comes back after a reboot.
# tailscale serve --bg is kept by tailscaled across reboots, so it needs no unit of its own.
install: web
	$(GO) install .
	mkdir -p $(dir $(UNIT))
	sed -e "s#@BIN@#$$($(GO) env GOPATH)/bin/$(BIN)#" \
	    -e "s#@ARGS@#-addr $(ADDR)$(if $(TS_HOST), -host $(TS_HOST))$(if $(TS_LOGIN), -login $(TS_LOGIN))#" \
	    sand-ui.service >$(UNIT)
	systemctl --user daemon-reload
	systemctl --user enable --now $(BIN)
	loginctl enable-linger $$(id -un)
	$(if $(TS_HOST),tailscale serve --bg --https=443 http://$(ADDR) && echo "https://$(TS_HOST)")

redeploy: install
	systemctl --user restart $(BIN)
