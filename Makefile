BIN := sand-ui
GO ?= go
UNIT := $(HOME)/.config/systemd/user/$(BIN).service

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
install: web
	$(GO) install .
	mkdir -p $(dir $(UNIT))
	sed "s#@BIN@#$$($(GO) env GOPATH)/bin/$(BIN)#" sand-ui.service >$(UNIT)
	systemctl --user daemon-reload
	systemctl --user enable --now $(BIN)
	loginctl enable-linger $$(id -un)

redeploy: install
	systemctl --user restart $(BIN)
