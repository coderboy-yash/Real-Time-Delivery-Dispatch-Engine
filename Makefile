# One-word commands for everything you do in this repo. Run `make help`.

SHELL := /bin/bash
.DEFAULT_GOAL := help

# Tool versions. CI installs exactly these, so generated code is identical
# everywhere.
PROTOC_GEN_GO_VERSION      := v1.36.12
PROTOC_GEN_GO_GRPC_VERSION := v1.6.2

VALHALLA_URL := http://localhost:8012

.PHONY: help
help: ## List all commands
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

# ---- Setup ------------------------------------------------------------------

.PHONY: tools
tools: ## Install Go code generators at pinned versions
	go install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)

.PHONY: tiles
tiles: ## Download OpenStreetMap data and build Valhalla routing tiles
	./scripts/build-tiles.sh

.PHONY: basemap
basemap: ## Download the background map (PMTiles, fonts, sprites) for the UI
	./scripts/build-basemap.sh

# ---- Infrastructure ---------------------------------------------------------

.PHONY: up
up: ## Start PostgreSQL, Valkey, Kafka and Valhalla; wait until healthy
	docker compose up -d --wait

.PHONY: down
down: ## Stop all containers (data is kept)
	docker compose down

.PHONY: reset
reset: ## Stop all containers AND delete their data
	docker compose down -v

.PHONY: ps
ps: ## Show containers, health and memory use
	@docker compose ps --format 'table {{.Service}}\t{{.Status}}'
	@docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}' | grep -E 'NAME|realtime-delivery-dispatch'

.PHONY: check-valhalla
check-valhalla: ## Ask Valhalla for a real route and a time matrix in Bengaluru
	./scripts/check-valhalla.sh $(VALHALLA_URL)

# ---- Code -------------------------------------------------------------------

.PHONY: proto
proto: ## Lint .proto files and regenerate Go code into gen/
	buf lint
	rm -rf gen
	buf generate

.PHONY: lint
lint: ## Run Go linters
	golangci-lint run ./...

.PHONY: test
test: ## Run all Go tests with the race detector
	# -p 2: many packages start their own Postgres/Valkey/Kafka containers;
	# all at once overload a laptop's Docker VM and timing-based tests flake.
	go test -race -p 2 ./...

.PHONY: build
build: ## Build all Go services into bin/
	go build -o bin/ ./cmd/...

.PHONY: scenarios
scenarios: ## Real-life and load scenarios against the running stack (make dev first)
	go run ./cmd/scenarios

.PHONY: measure
measure: ## Measure the location pipeline at 200, 600 and 1,000 riders
	./scripts/measure-locations.sh

# ---- Demo -------------------------------------------------------------------

.PHONY: demo-api
demo-api: ## Run the demo API on 127.0.0.1:8090
	DEMO_MODE=true go run ./cmd/demo-api

.PHONY: web
web: ## Run the demo UI dev server on http://localhost:5173
	cd web && npm run dev

.PHONY: web-install
web-install: ## Install UI dependencies (console + BiteRush demo shop)
	cd web && npm ci
	cd examples/biterush/web && npm ci
	cd examples/ordernow/web && npm ci

.PHONY: demo
demo: ## Run demo API and UI together (Ctrl+C stops both)
	@trap 'kill 0' INT TERM; \
	DEMO_MODE=true go run ./cmd/demo-api & \
	(cd web && npm run dev) & \
	wait

.PHONY: dev
dev: build ## Run EVERYTHING: all services (3 dispatch instances), simulator, demo API, UI (Ctrl+C stops all)
	@mkdir -p logs; \
	trap 'kill 0' INT TERM; \
	bin/jobs      > logs/jobs.log      2>&1 & \
	bin/gateway   > logs/gateway.log   2>&1 & \
	bin/location  > logs/location.log  2>&1 & \
	sleep 2; \
	./scripts/run-dispatch.sh 1 & \
	./scripts/run-dispatch.sh 2 & \
	./scripts/run-dispatch.sh 3 & \
	bin/simulator > logs/simulator.log 2>&1 & \
	DEMO_MODE=true bin/demo-api > logs/demo-api.log 2>&1 & \
	(cd web && npm run dev) & \
	node examples/biterush/server/server.mjs > logs/biterush.log 2>&1 & \
	(cd examples/biterush/web && npm run dev -- --clearScreen false > ../../../logs/biterush-web.log 2>&1) & \
	node examples/ordernow/server/server.mjs > logs/ordernow.log 2>&1 & \
	(cd examples/ordernow/web && npm run dev -- --clearScreen false > ../../../logs/ordernow-web.log 2>&1) & \
	echo "Logs in logs/. Console: http://localhost:5173 · BiteRush (food): http://localhost:5175 · OrderNow (groceries): http://localhost:5176"; \
	wait
