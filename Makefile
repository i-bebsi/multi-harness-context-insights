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

.PHONY: docker docker-run docker-down

docker:            ## build the Docker image
	docker build -t harness-insights:latest .

docker-run:        ## run the container (mounts ./data, port 9120)
	docker compose up -d

docker-down:       ## stop & remove the container (volumes stay)
	docker compose down