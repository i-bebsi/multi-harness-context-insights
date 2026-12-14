GO ?= go
WEB_DIR := web
BIN := bin/agent-context-insights
DIST := dist

.PHONY: all build web test race cross clean

all: build

web:
	cd $(WEB_DIR) && npm install && npm run build

build: web
	$(GO) build -trimpath -o $(BIN) ./cmd/auditd

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

cross: build
	mkdir -p $(DIST)
	@for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do \
		os=$${t%/*}; arch=$${t#*/}; ext=; \
		if [ "$$os" = "windows" ]; then ext=.exe; fi; \
		echo "building $$t"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 $(GO) build -trimpath \
			-o $(DIST)/agent-context-insights-$$os-$$arch$$ext ./cmd/auditd; \
	done

clean:
	rm -f $(BIN)
	rm -rf $(DIST)

.PHONY: lint smoke docker docker-run docker-down

# Lint/format gate across all languages and the three build paths.
# Requires Go, Node, Rust (cargo/rustfmt/clippy), and shellcheck on PATH.
# (Rust tooling lives in ~/.cargo/bin on macOS; exported here for convenience.)
lint:
	@export PATH="$$HOME/.cargo/bin:$$PATH"; \
	echo "==> go vet"; go vet ./... && \
	echo "==> gofmt (must be empty)"; test -z "$$(gofmt -l cmd internal)" && echo "   gofmt clean" && \
	echo "==> shellcheck"; shellcheck scripts/*.sh desktop/*.sh desktop/src-tauri/*.sh && echo "   shellcheck clean" && \
	echo "==> cargo fmt --check"; (cd desktop/src-tauri && cargo fmt --check) && echo "   cargo fmt clean" && \
	echo "==> cargo clippy (-D warnings)"; (cd desktop/src-tauri && cargo clippy -- -D warnings) && echo "   clippy clean" && \
	echo "==> web tsc --noEmit"; (cd web && npx tsc --noEmit) && echo "   tsc clean" && \
	echo "==> lint clean"

smoke:            ## smoke test per run mode (script + docker; desktop engine)
	@bash scripts/smoke-test.sh

changelog-check:  ## validate CHANGELOG has an entry for the current VERSION/tag
	@bash scripts/changelog-check.sh

docker:            ## build the Docker image
	docker build -t harness-insights:latest .

docker-run:        ## run the container (mounts ./data, port 9120)
	docker compose up -d

docker-down:       ## stop & remove the container (volumes stay)
	docker compose down