# GearboxCRM — make db | run | test | test-integration | lint | generate | build | build-arm64 | docker
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || date +%Y%m%d)-dev
# Postgres 19 and observability (OTel collector → ClickHouse → Grafana) are shared with other
# projects: ../DataBases (its own compose)
DATABASES_DIR ?= ../DataBases
TEST_DB ?= postgres://gearboxcrm:gearboxcrm@127.0.0.1:5434/gearboxcrm_test?sslmode=disable
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: db run test test-integration lint generate build build-arm64 docker admin deploy restore-check db-explain

db:                 ## shared Postgres 19 + ClickHouse/Grafana (started if not running)
	@$(MAKE) -C $(DATABASES_DIR) up

# logs → shared OTel collector (../DataBases); unset → stderr only
run: export OTEL_EXPORTER_OTLP_ENDPOINT ?= http://127.0.0.1:4318
run: db             ## http://127.0.0.1:8090
	go run -ldflags "-X main.version=$(VERSION)" ./cmd/gearboxcrm

admin: db           ## create the first administrator: make admin LOGIN=boss
	go run ./cmd/gearboxcrm user create --admin --login $(LOGIN)

test:               ## unit tests (no database)
	go test ./...

test-integration: db  ## all tests against gearboxcrm_test (the database is wiped)
	GB_TEST_DATABASE_URL="$(TEST_DB)" go test -count=1 -p 1 -cover ./...

lint:
	golangci-lint run

generate:           ## regenerate sqlc code after editing queries/migrations
	go tool sqlc generate

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/gearboxcrm ./cmd/gearboxcrm

build-arm64:        ## binary for AWS t4g (Graviton)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/gearboxcrm-linux-arm64 ./cmd/gearboxcrm

docker:
	docker build --build-arg VERSION=$(VERSION) -t gearboxcrm:$(VERSION) .

db-explain: db      ## seed ~5 years of data into gearboxcrm_test and EXPLAIN ANALYZE the main queries
	@docker exec -i postgres psql -q -U gearboxcrm -d gearboxcrm_test -v ON_ERROR_STOP=1 < internal/adapters/pg/testdata/seed_volume.sql
	GB_TEST_DATABASE_URL="$(TEST_DB)" go test -tags explain -count=1 -run TestExplain -v ./internal/adapters/pg/ | grep -vE '^(=== RUN|--- PASS|PASS|ok )'

deploy:             ## build linux/arm64, upload to S3, install via SSM (needs AWS CLI + terraform state)
	./deploy/scripts/deploy.sh

restore-check:      ## restore the latest S3 backup into a temp database on the instance
	./deploy/scripts/restore-check.sh
