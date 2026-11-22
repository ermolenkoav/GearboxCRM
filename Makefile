# GearboxCRM — make db | run | test | test-integration | lint | generate | build | build-arm64 | docker
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || date +%Y%m%d)-dev
# Postgres 19 and Prometheus are shared with other projects: ../DataBases (its own compose)
DATABASES_DIR ?= ../DataBases
TEST_DB ?= postgres://gearboxcrm:gearboxcrm@127.0.0.1:5434/gearboxcrm_test?sslmode=disable
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: db run test test-integration lint generate build build-arm64 docker admin deploy restore-check

db:                 ## shared Postgres 19 + Prometheus (started if not running)
	@$(MAKE) -C $(DATABASES_DIR) up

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

deploy:             ## build linux/arm64, upload to S3, install via SSM (needs AWS CLI + terraform state)
	./deploy/scripts/deploy.sh

restore-check:      ## restore the latest S3 backup into a temp database on the instance
	./deploy/scripts/restore-check.sh
