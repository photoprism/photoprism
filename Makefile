# Copyright © 2018 - 2026 PhotoPrism UG. All rights reserved.
#
# Questions? Email us at hello@photoprism.app or visit our website to learn
# more about our team, products and services: https://www.photoprism.app/

# Database of the TestCafe acceptance targets, set on the command line, e.g. "make acceptance-run-chromium DB=sqlite".
# DB is validated before any shell runs and replaced with the supported value, or with nothing if it is not supported.
override TESTCAFE_DBS := sqlite mariadb postgres
override TESTCAFE_DB := $(if $(filter command line,$(origin DB)),$(value DB),sqlite)
override TESTCAFE_DB := $(if $(filter 1,$(words $(TESTCAFE_DB))),$(filter $(TESTCAFE_DBS),$(TESTCAFE_DB)))
override DB := $(TESTCAFE_DB)
override TESTCAFE_CONFIG := config-$(TESTCAFE_DB)$(if $(filter-out sqlite,$(TESTCAFE_DB)),-generated)

export GO111MODULE=on
export NPM_CONFIG_IGNORE_SCRIPTS ?= true

ifneq (,$(wildcard .telemetry))
include .telemetry
export $(shell sed -n 's/^[[:space:]]*\([A-Z_][A-Z0-9_]*\)=.*/\1/p' .telemetry)
endif

-include .semver

# Binary file names.
BINARY_NAME=photoprism
GOIMPORTS=goimports

# Build version string.
SEMVER_MAJOR ?= 1
export SEMVER_MAJOR
SEMVER_MINOR ?= $(shell date -u +%y%m)
export SEMVER_MINOR
SEMVER_PATCH ?= $(shell date -u +%d)
SEMVER_VERSION ?= $(SEMVER_MAJOR).$(SEMVER_MINOR).$(SEMVER_PATCH)
export SEMVER_VERSION

# Build parameters.
BUILD_PATH ?= $(shell realpath "./build")
BUILD_DATE ?= $(shell date -u +%y%m%d)
REPORT_DATE ?= $(shell date -u +%Y-%m-%d)
BUILD_VERSION ?= $(shell git describe --always)
BUILD_TAG ?= $(BUILD_DATE)-$(BUILD_VERSION)
export BUILD_TAG
BUILD_OS ?= $(shell uname -s)
BUILD_ARCH ?= $(shell ./scripts/dist/arch.sh)
export BUILD_ARCH
JS_BUILD_PATH ?= $(shell realpath "./assets/static/build")
TF_VERSION ?= 2.18.0
WORKING_DIR ?= /go/src/github.com/photoprism/photoprism

# Install parameters.
INSTALL_PATH ?= $(BUILD_PATH)/photoprism-ce_$(BUILD_TAG)-$(shell echo $(BUILD_OS) | tr '[:upper:]' '[:lower:]')-$(BUILD_ARCH)
DESTDIR ?= $(INSTALL_PATH)
DESTUID ?= 1000
DESTGID ?= 1000
INSTALL_USER ?= $(DESTUID):$(DESTGID)
INSTALL_MODE ?= u+rwX,a+rX,go-w
INSTALL_MODE_BIN ?= 755

# Evaluates the defaults above once, since $(shell) passes the exported variables to its command and would
# otherwise expand them again, with their own $(shell) calls, every time it runs. Values from the environment
# or the command line are left as they are.
$(foreach v,BUILD_VERSION SEMVER_MINOR SEMVER_PATCH BUILD_PATH BUILD_DATE REPORT_DATE BUILD_OS \
	BUILD_ARCH JS_BUILD_PATH SEMVER_VERSION BUILD_TAG INSTALL_PATH DESTDIR INSTALL_USER,$(if $(filter file,$(origin $(v))),$(eval $(v) := $$($(v)))))

UID := $(shell id -u)
GID := $(shell id -g)
HASRICHGO := $(shell which richgo)

# Client for the development database, which runs MariaDB.
MARIADB ?= mariadb

# Client and URIs for the optional PostgreSQL service ("docker compose --profile postgres up -d"). The trailing
# dot makes the host name absolute, so that it resolves to the compose service only.
PSQL ?= psql
POSTGRES_ADMIN_URI ?= postgres://photoprism:photoprism@postgres.:$${POSTGRES_PORT:-4002}/postgres
POSTGRES_TEST_DSN ?= postgres://photoprism:photoprism@postgres.:$${POSTGRES_PORT:-4002}/testdb?sslmode=disable&TimeZone=UTC

# Records a video of each failed TestCafe test in "frontend/tests/acceptance/videos/" if TC_USE_VIDEO is set.
ifneq ($(filter-out 0 false no off,$(value TC_USE_VIDEO)),)
TESTCAFE_VIDEO = --video tests/acceptance/videos/ --video-options singleFile=false,failedOnly=true
endif

# Starts the TestCafe servers in test mode, which shows and logs notifications without animation and reduces motion
# by default. Add "TESTCAFE_TEST_MODE=" to the make command line to start them without it.
TESTCAFE_TEST_MODE := --test

# acceptance-env sets the database, folder and port options of a TestCafe server to the fixture in the given folder,
# so that they also apply if the server cannot load its options file, and removes other paths and cluster options.
acceptance-env = env -u PHOTOPRISM_DATABASE_SERVER -u PHOTOPRISM_DATABASE_NAME -u PHOTOPRISM_DATABASE_USER \
	-u PHOTOPRISM_DATABASE_PASSWORD -u PHOTOPRISM_SIDECAR_PATH -u PHOTOPRISM_CACHE_PATH -u PHOTOPRISM_USERS_PATH \
	-u PHOTOPRISM_TEMP_PATH -u PHOTOPRISM_BACKUP_PATH -u PHOTOPRISM_PID_FILENAME -u PHOTOPRISM_LOG_FILENAME \
	-u PHOTOPRISM_DEFAULTS_YAML -u PHOTOPRISM_PORTAL_URL -u PHOTOPRISM_JOIN_TOKEN -u PHOTOPRISM_NODE_CLIENT_ID \
	-u PHOTOPRISM_NODE_CLIENT_SECRET -u PHOTOPRISM_CONNECT PHOTOPRISM_DATABASE_DRIVER=sqlite \
	PHOTOPRISM_DATABASE_DSN="$(1)/index.db" PHOTOPRISM_STORAGE_PATH="$(1)" PHOTOPRISM_ORIGINALS_PATH="$(1)/originals" \
	PHOTOPRISM_IMPORT_PATH="$(1)/import" PHOTOPRISM_HTTP_PORT=2343
# acceptance-stage runs the given TestCafe targets in order, then the stop target, also if one of them fails,
# and exits with the first failure.
acceptance-stage = $(MAKE) -j1 -S $(1); status=$$?; $(MAKE) -j1 $(2) || [ $$status -ne 0 ] || status=1; exit $$status

ifdef HASRICHGO
    GOTEST=richgo test
else
    GOTEST=go test
endif

# Optional integration matrices can be enabled with "make <target> GOTEST_TAGS=slow,develop,integration".
# The environment is not read, so an exported GOTEST_TAGS cannot drop the default tags.
GOTEST_TAGS := slow,develop

# Per-package go test timeouts, set on the make command line like GOTEST_TAGS; piped or logged runs
# of the timed test targets warn about packages that take more than half.
GOTEST_TIMEOUT := 20m
GOTEST_SHORT_TIMEOUT := 10m

# Ensure compatibility with "docker compose" (new) and "docker-compose" (old),
# preferring the plugin wherever it is available.
HAS_DOCKER_COMPOSE_PLUGIN := $(shell docker compose version 2>/dev/null)
HAS_DOCKER_COMPOSE_WITH_DASH := $(shell which docker-compose)

ifdef HAS_DOCKER_COMPOSE_PLUGIN
    DOCKER_COMPOSE=docker compose
else ifdef HAS_DOCKER_COMPOSE_WITH_DASH
    DOCKER_COMPOSE=docker-compose
else
    DOCKER_COMPOSE=docker compose
endif

# Overview of the most commonly used targets, shown by "make help".
# Keep this in sync when renaming or adding an important target; "make list" shows all of them.
define HELP_TEXT
PhotoPrism Development Makefile

Usage: make <target> [target ...]

Development Environment (run on the host):
  docker-build             Build the local development image
  up                       Start the development environment in the background
  terminal                 Open a terminal in the development container
  logs                     Follow the log output of the development environment
  down                     Stop the development environment and remove orphans

Dependencies (run in the development container):
  dep                      Install the TensorFlow, ONNX, and NPM dependencies
  dep-models               Install the TensorFlow and ONNX models only
  dep-js                   Install the NPM dependencies only
  cuda                     Install NVIDIA CUDA runtime libraries and cuDNN
  upgrade                  Upgrade the Go and NPM dependencies
  tidy                     Add missing and remove unused Go modules

Workspace Tools (run in a newly built or recreated development container):
  tools                    Upgrade the system packages, configure MCP, and install the tools below
  apt-upgrade              Upgrade the system packages, including Chrome and Node.js
  gh                       Install or update the GitHub CLI
  claude                   Install or update Claude Code and link its skills
  codex                    Install or update the Codex CLI and link its skills
  agy                      Install or update the optional Antigravity CLI

Build:
  build                    Build the "photoprism" binary in develop mode
  build-all                Build the backend and the frontend
  build-js                 Build the frontend for production
  watch-js                 Rebuild the frontend when source files change
  clean                    Remove the build artifacts and installed dependencies

Run:
  start                    Start the server in the background
  stop                     Stop the server
  migrate                  Run the pending database migrations
  users                    Create a test user and list all user accounts

Test:
  test                     Run the JS, Go, and shell script tests
  test-short               Run the short Go tests in parallel
  test-go                  Run the default Go suite, including slow tests
  test-integration         Run the Go suite with the optional integration matrices
  test-js                  Run the frontend unit tests with Vitest
  test-mariadb             Run the default Go suite against MariaDB
                           Add GOTEST_TAGS=slow,develop,integration for Insta360 matrices
  test-postgres            Run the default Go suite against PostgreSQL (experimental)
                           Piped or logged Go test runs warn about packages taking over
                           half their -timeout; terminal runs show no warning
  reset-testdb             Reset the SQLite and MariaDB test databases
  acceptance-run-chromium  Run the TestCafe acceptance tests in Chrome
                           Add DB=mariadb or DB=postgres to run them on that database
                           Add TC_USE_VIDEO=1 to record videos of failed tests
                           Add TESTCAFE_TEST_MODE= to start the servers without test mode
  Package subsets: test-pkg, test-api, test-entity, test-commands, test-photoprism, test-ai

Format, Lint & Docs:
  fmt                      Format the JS, Go, and Swagger sources
  lint                     Run JS, Go, shell, and repository checks
  swag                     Regenerate the Swagger API documentation
  format-tables            Format the Markdown tables in README and CODEMAP files
  notice                   Regenerate the NOTICE files for all dependencies
  audit                    Check the dependencies for known vulnerabilities

Checks (also run by lint):
  check-api-failure-codes   Check that API handlers document their 413 responses
  check-api-request-limits  Check request-body limit coverage in API handlers
  check-audit-events        Check audit-event formatting against its baseline
  check-libheif-install     Check libheif installer selection and version handling
  check-cuda-install        Check CUDA installation recovery without a GPU
  check-buildignore         Check that packages bundle exactly the listed models
  check-make-help           Check that advertised Makefile targets exist
  check-migrations          Check that generated migration files match their SQL
  check-scripts-copy-mode   Check container script ownership and modes
  check-sql-dumps           Check that SQL dumps are only in the expected directories

Translations:
  gettext-extract          Extract the translation strings into the catalogs
  gettext-compile          Compile the frontend translation catalogs
  gettext-lint             Check the translation catalogs for errors

Git (main repository and cloned sub-repositories):
  git-pull                 Pull the latest changes into every repository
  git-develop              Switch every repository to "develop" and fast-forward it
  git-checkout BRANCH=...  Switch every repository to the given branch
  git-rebase [BRANCH=...]  Like git-develop, but rebase unpushed local commits
  git-status               Show the branch and changes of every repository

Other:
  show-build               Show the build tag of the current revision
  list                     List all targets, including those not shown here
endef
export HELP_TEXT

# Declare "make" targets.
all: dep build-js
dep: dep-models dep-js
biuld: build
build: build-go
watch: watch-js
build-all: build-go build-js
pull: docker-pull
test: test-js test-go test-sh
test-go:
	+@bash scripts/test/time.sh --timeout=$(GOTEST_TIMEOUT) $@ $(MAKE) -j1 dep-models run-test-go
test-integration:
	+@bash scripts/test/time.sh --timeout=$(GOTEST_TIMEOUT) $@ $(MAKE) -j1 dep-models run-test-go GOTEST_TAGS="$(GOTEST_TAGS),integration"
test-hub: run-test-hub
test-pkg: run-test-pkg
test-ai: dep-models run-test-ai
test-api: run-test-api
test-video: run-test-video
test-entity: run-test-entity
test-commands: run-test-commands
test-photoprism: run-test-photoprism
test-short:
	+@bash scripts/test/time.sh --timeout=$(GOTEST_SHORT_TIMEOUT) $@ $(MAKE) -j1 dep-models run-test-short
test-mariadb:
	+@bash scripts/test/time.sh --timeout=$(GOTEST_TIMEOUT) $@ $(MAKE) -j1 reset-mariadb-testdb run-test-mariadb
test-postgres:
	+@bash scripts/test/time.sh --timeout=$(GOTEST_TIMEOUT) $@ $(MAKE) -j1 reset-postgres-testdb run-test-postgres
acceptance-run-chromium: acceptance-check-db storage/acceptance
	+$(call acceptance-stage,acceptance-restart-1 wait-1 acceptance-api,acceptance-stop-1)
	+$(call acceptance-stage,acceptance-auth-restart wait-2 acceptance-auth,acceptance-auth-stop)
	+$(call acceptance-stage,acceptance-restart-3 wait-3 acceptance,acceptance-stop-3)
acceptance-run-chromium-short: acceptance-check-db storage/acceptance
	+$(call acceptance-stage,acceptance-auth-restart wait-1 acceptance-auth-short,acceptance-auth-stop)
	+$(call acceptance-stage,acceptance-restart-2 wait-2 acceptance-short,acceptance-stop-2)
acceptance-auth-run-chromium: acceptance-check-db storage/acceptance
	+$(call acceptance-stage,acceptance-auth-restart wait-1 acceptance-auth,acceptance-auth-stop)
acceptance-public-run-chromium: acceptance-check-db storage/acceptance
	+$(call acceptance-stage,acceptance-restart-1 wait-1 acceptance,acceptance-stop-1)
acceptance-api-run-chromium: acceptance-check-db storage/acceptance
	+$(call acceptance-stage,acceptance-restart-1 wait-1 acceptance-api,acceptance-stop-1)
help:
	@printf '%s\n' "$$HELP_TEXT"
list:
	@awk '/^define /{skip=1} /^endef/{skip=0;next} skip{next} /^[[:alnum:]]+[^[:space:]]+:/ {printf "%s",substr($$1,1,length($$1)-1); if (match($$0,/#/)) {desc=substr($$0,RSTART+1); sub(/^[[:space:]]+/,"",desc); printf " - %s\n",desc} else printf "\n" }' "$(firstword $(MAKEFILE_LIST))"
wait-%:
	sleep 20
show-rev:
	@git rev-parse HEAD
show-build:
	@echo "$(BUILD_TAG)"
test-all: test acceptance-run-chromium
fmt: fmt-js fmt-go fmt-swag
format: format-tables fmt-go fmt-swag
format-tables: # Format Markdown tables in README.md, AGENTS.md, and CODEMAP.md files.
	@set -eu; \
	tmp="$$(mktemp)"; \
	trap 'rm -f "$$tmp"' EXIT INT TERM; \
	find "$(CURDIR)" -maxdepth 1 -type f \( -name 'README.md' -o -name 'AGENTS.md' -o -name 'CODEMAP.md' \) -print0 >> "$$tmp"; \
	for dir in internal pkg docker setup; do \
		if [ -d "$$dir" ]; then \
			find "$$dir" -type f \( -name 'README.md' -o -name 'AGENTS.md' -o -name 'CODEMAP.md' \) -print0 >> "$$tmp"; \
		fi; \
	done; \
	if [ ! -s "$$tmp" ]; then \
		echo "No markdown files found for table formatting."; \
		exit 0; \
	fi; \
	xargs -0 npx --yes markdown-table-formatter < "$$tmp"
clean-local: clean-local-config clean-local-cache
upgrade: dep-upgrade-js dep-upgrade
devtools: install-go dep-npm
.SILENT: help;
logs:
	$(DOCKER_COMPOSE) logs -f
up:
	$(DOCKER_COMPOSE) up -d
down: docker-down
docker-down:
	$(DOCKER_COMPOSE) --profile=all down --remove-orphans
docs: swag
swag: swag-json
swag-json:
	@echo "Generating ./internal/api/swagger.json..."
	swag init --ot json --parseDependency --parseDepth 1 --dir internal/api -g api.go -o ./internal/api
	@echo "Fixing unstable time.Duration enums in swagger.json..."
	@GO111MODULE=on go run scripts/tools/swaggerfix/main.go internal/api/swagger.json || { echo "swaggerfix failed"; exit 1; }
swag-yaml:
	@echo "Generating ./internal/api/swagger.yaml..."
	swag init --ot yaml --parseDependency --parseDepth 1 --dir internal/api -g api.go -o ./internal/api
swag-clean:
	@echo "Removing Swagger API documentation..."
	rm -rf ./assets/docs/api
	rm -f ./internal/api/swagger.json
	rm -f ./internal/api/swagger.yaml
swag-fmt:
	@echo "Formatting Swagger API annotations..."
	swag fmt --dir internal/api
swag-go:
	swag init --ot json --generatedTime --parseDependency --parseDepth 1 --dir internal/api -g api.go -o ./assets/docs/api/v1
	docker run --rm -u $(UID) --pull always -v ./assets/docs:/assets/docs swaggerapi/swagger-codegen-cli generate -i /assets/docs/api/v1/swagger.json -l go -o /assets/docs/api/v1/go
swag-html:
	swag init --ot json --generatedTime --parseDependency --parseDepth 1 --dir internal/api -g api.go -o ./assets/docs/api/v1
	docker run --rm -u $(UID) --pull always -v ./assets/docs:/assets/docs swaggerapi/swagger-codegen-cli generate -i /assets/docs/api/v1/swagger.json -l html2 -o /assets/docs/api/v1/html
notice:
	@echo "Creating license report for Go dependencies..."
	go-licenses report ./internal/... ./pkg/... --template=.report.tmpl > NOTICE
	sed -i "s/YYYY-MM-DD/$(REPORT_DATE)/" NOTICE
	(cd frontend && make notice)
	tail -n +3 frontend/NOTICE >> NOTICE
fix-permissions:
	$(info Updating filesystem permissions...)
	@if [ $(UID) != 0 ]; then\
		echo "Running \"chown --preserve-root -Rcf $(UID):$(GID) /go $(WORKING_DIR) /photoprism /opt/photoprism /tmp/photoprism\". Please wait."; \
		sudo chown --preserve-root -Rcf $(UID):$(GID) /go $(WORKING_DIR) /photoprism /opt/photoprism /tmp/photoprism || true;\
		echo "Running \"chmod --preserve-root -Rcf u+rwX $(WORKING_DIR)/* /photoprism /opt/photoprism /tmp/photoprism\". Please wait.";\
		sudo chmod --preserve-root -Rcf u+rwX $(WORKING_DIR)/* /photoprism /opt/photoprism /tmp/photoprism || true;\
		echo "Done."; \
	else\
		echo "Running as root. Nothing to do."; \
	fi
gettext-merge:
	./scripts/gettext-merge.sh
gettext-extract:
	./scripts/gettext-extract.sh
gettext-compile:
	$(MAKE) -C frontend gettext-compile
gettext-clear-fuzzy:
	./scripts/gettext-clear-fuzzy.sh
gettext-lint:
	node scripts/gettext-lint.mjs
clean:
	rm -f *.log .test*
	[ ! -f "$(BINARY_NAME)" ] || rm -f $(BINARY_NAME)
	[ ! -d "node_modules" ] || rm -rf node_modules
	[ ! -d "frontend/node_modules" ] || rm -rf frontend/node_modules
	[ ! -d "$(BUILD_PATH)" ] || rm -rf --preserve-root $(BUILD_PATH)
	[ ! -d "$(JS_BUILD_PATH)" ] || rm -rf --preserve-root $(JS_BUILD_PATH)
clean-build:
	[ ! -d "$(BUILD_PATH)" ] || rm -rf --preserve-root $(BUILD_PATH)
tar.gz:
	$(info Creating tar.gz archives from the directories in "$(BUILD_PATH)"...)
	find "$(BUILD_PATH)" -maxdepth 1 -mindepth 1 -type d -name "photoprism*" -exec tar --exclude='.[^/]*' --owner=0 --group=0 --numeric-owner -C {} -czf {}.tar.gz . \;
pkg: pkg-amd64 pkg-arm64
pkg-amd64:
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" photoprism/develop:jammy make all install tar.gz
pkg-arm64:
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" photoprism/develop:jammy make all install tar.gz
install:
	$(info Installing in "$(DESTDIR)"...)
	@[ ! -d "$(DESTDIR)" ] || (echo "ERROR: Install path '$(DESTDIR)' already exists!"; exit 1)
	mkdir --mode=$(INSTALL_MODE) -p $(DESTDIR)
	env TMPDIR="$(BUILD_PATH)" ./scripts/dist/install-tensorflow.sh $(DESTDIR)
	env TMPDIR="$(BUILD_PATH)" ./scripts/dist/install-onnx.sh $(DESTDIR)
	rm -rf --preserve-root $(DESTDIR)/include
	(cd $(DESTDIR) && mkdir -p bin lib assets)
	./scripts/build.sh prod "$(DESTDIR)/bin/$(BINARY_NAME)"
	rsync -r -l --safe-links --exclude-from=assets/.buildignore --chmod=a+r,u+rw ./assets/ $(DESTDIR)/assets
	wget -O $(DESTDIR)/assets/static/img/wallpaper/welcome.jpg https://cdn.photoprism.app/wallpaper/welcome.jpg
	wget -O $(DESTDIR)/assets/static/img/preview.jpg https://cdn.photoprism.app/img/preview.jpg
	chown -R $(INSTALL_USER) $(DESTDIR)
	chmod -R $(INSTALL_MODE) $(DESTDIR)
	chmod -R $(INSTALL_MODE_BIN) $(DESTDIR)/bin $(DESTDIR)/lib
	@echo "PhotoPrism $(BUILD_TAG) has been successfully installed in \"$(DESTDIR)\".\nEnjoy!"
install-go:
	sudo scripts/dist/install-go.sh latest
	go build -v ./...
install-tensorflow:
	sudo scripts/dist/install-tensorflow.sh
install-onnx:
	sudo scripts/dist/install-onnx.sh
cuda: install-cuda
install-cuda:
	sudo scripts/dist/install-cuda.sh
install-darktable:
	sudo scripts/dist/install-darktable.sh
acceptance-check-db:
ifeq ($(TESTCAFE_DB),)
	@echo "Unsupported DB, use one of: $(TESTCAFE_DBS)" >&2; exit 2
else
	@echo "TestCafe database: $(TESTCAFE_DB)"
endif
acceptance-restart-%: acceptance-check-db
	bash scripts/test/acceptance-hub.sh ./storage/acceptance
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh stop "./storage/acceptance/config-sqlite" ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="public" -c "./storage/acceptance/config-sqlite" stop
	cp -f storage/acceptance/backup.db storage/acceptance/index.db
	cp -f storage/acceptance/config-sqlite/settingsBackup.yml storage/acceptance/config-sqlite/settings.yml
	rm -rf storage/acceptance/sidecar/2020
	rm -rf storage/acceptance/sidecar/2011
	rm -rf storage/acceptance/originals/2010
	rm -rf storage/acceptance/originals/2020
	rm -rf storage/acceptance/originals/2011
	rm -rf storage/acceptance/originals/2013
	rm -rf storage/acceptance/originals/2017
	@$(call acceptance-env,./storage/acceptance) MARIADB="$(MARIADB)" PSQL="$(PSQL)" POSTGRES_ADMIN_URI="$(POSTGRES_ADMIN_URI)" bash scripts/test/acceptance-db.sh $(TESTCAFE_DB) ./photoprism "./storage/acceptance/config-sqlite"
	$(call acceptance-env,./storage/acceptance) ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="public" -c "./storage/acceptance/$(TESTCAFE_CONFIG)" start -d
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh started "./storage/acceptance/$(TESTCAFE_CONFIG)"
acceptance-stop-%:
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh stop "./storage/acceptance/config-sqlite" ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="public" -c "./storage/acceptance/config-sqlite" stop
acceptance-auth-restart: acceptance-check-db
	bash scripts/test/acceptance-hub.sh ./storage/acceptance
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh stop "./storage/acceptance/config-sqlite" ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="password" -c "./storage/acceptance/config-sqlite" stop
	cp -f storage/acceptance/backup.db storage/acceptance/index.db
	cp -f storage/acceptance/config-sqlite/settingsBackup.yml storage/acceptance/config-sqlite/settings.yml
	@$(call acceptance-env,./storage/acceptance) MARIADB="$(MARIADB)" PSQL="$(PSQL)" POSTGRES_ADMIN_URI="$(POSTGRES_ADMIN_URI)" bash scripts/test/acceptance-db.sh $(TESTCAFE_DB) ./photoprism "./storage/acceptance/config-sqlite"
	$(call acceptance-env,./storage/acceptance) ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="password" -c "./storage/acceptance/$(TESTCAFE_CONFIG)" start -d
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh started "./storage/acceptance/$(TESTCAFE_CONFIG)"
acceptance-auth-stop:
	$(call acceptance-env,./storage/acceptance) bash scripts/test/acceptance-server.sh stop "./storage/acceptance/config-sqlite" ./photoprism $(TESTCAFE_TEST_MODE) --auth-mode="password" -c "./storage/acceptance/config-sqlite" stop
acceptance-sqlite-restart-%:
	$(MAKE) acceptance-restart-$* DB=sqlite
acceptance-sqlite-stop-%:
	$(MAKE) acceptance-stop-$* DB=sqlite
acceptance-auth-sqlite-restart:
	$(MAKE) acceptance-auth-restart DB=sqlite
acceptance-auth-sqlite-stop:
	$(MAKE) acceptance-auth-stop DB=sqlite
start:
	./photoprism start -d
stop:
	./photoprism stop
terminal:
	$(DOCKER_COMPOSE) exec -u $(UID) photoprism bash
mariadb:
	$(DOCKER_COMPOSE) exec mariadb mariadb -uroot -pphotoprism photoprism
mariadb-init:
	$(MARIADB) < scripts/sql/mariadb-init.sql
postgres:
	$(DOCKER_COMPOSE) exec postgres psql -U photoprism photoprism
root: root-terminal
root-terminal:
	$(DOCKER_COMPOSE) exec -u root photoprism bash
migrate:
	go run cmd/photoprism/photoprism.go migrations run
generate:
	go generate ./pkg/... ./internal/...
	go fmt ./pkg/... ./internal/...
gettext-revert:
	@echo "Reverting changes in assets/locales/messages.pot..."
	git checkout -- assets/locales/messages.pot
	@echo "Done."
go-generate:
	go generate ./pkg/... ./internal/...
	go fmt ./pkg/... ./internal/...
clean-local-assets:
	rm -rf $(BUILD_PATH)/assets/*
clean-local-cache:
	rm -rf $(BUILD_PATH)/storage/cache/*
clean-local-config:
	rm -f $(BUILD_PATH)/config/*
dep-list:
	go list -u -m -json all | go-mod-outdated -direct
dep-list-all:
	go list -u -m -json all | go-mod-outdated
vuln: audit
audit: audit-backend audit-frontend
audit-frontend: npm-audit
audit-backend: dep-vuln
dep-audit: dep-vuln
dep-vuln:
	@echo "Checking Go production dependencies for security vulnerabilities..."
	go run golang.org/x/vuln/cmd/govulncheck@latest ./pkg/... ./internal/...
dep-vuln-verbose:
	@echo "Conducting verbose security vulnerability checks on Go dependencies..."
	go run golang.org/x/vuln/cmd/govulncheck@latest -show verbose -show traces ./pkg/... ./internal/...
dep-vuln-test:
	@echo "Checking Go production & test dependencies for security vulnerabilities..."
	go run golang.org/x/vuln/cmd/govulncheck@latest -test ./pkg/... ./internal/...
npm: dep-npm npm-version
npm-version:
	@echo "📦 Installed npm $$(npm --version)."
dep-npm:
	@echo "Installing NPM package manager..."
	@if command -v sudo >/dev/null 2>&1; then \
	  sudo npm install -g --location=global --ignore-scripts --no-audit --no-fund --no-update-notifier "npm@latest"; \
        else \
	  npm install -g --location=global --ignore-scripts --no-audit --no-fund --no-update-notifier "npm@latest"; \
        fi
dep-js: npm-ci
npm-ci:
	$(info Clean install of NPM dependencies...)
	npm ci --ignore-scripts --no-audit --no-fund --no-update-notifier
npm-install:
	$(info Installing NPM dependencies...)
	npm install --save --ignore-scripts --no-audit --no-fund --no-update-notifier
npm-update:
	$(info Updating NPM dependencies in package.json and package-lock.json...)
	npm update --save --package-lock --ignore-scripts --no-audit --no-fund --no-update-notifier
npm-audit:
	npm audit --ignore-scripts --no-fund --no-update-notifier
apt-upgrade:
	@if [ ! -e /.dockerenv ] || ! command -v apt-get >/dev/null 2>&1; then \
	  echo "Not in an apt-based container, skipping system upgrade."; \
	else \
	  echo "Upgrading system packages..."; \
	  SUDO=""; [ "$$(id -u)" -eq 0 ] || SUDO="sudo"; \
	  $$SUDO apt-get update && \
	  $$SUDO env DEBIAN_FRONTEND=noninteractive apt-get -y -o Dpkg::Options::=--force-confold dist-upgrade && \
	  $$SUDO apt-get -y autoremove; \
	fi
tools: apt-upgrade
	@$(MAKE) tools-mcp gh claude codex
tools-mcp:
	@if [ -e ".mcp.json" ]; then \
	  echo "Keeping the existing .mcp.json."; \
	elif [ -f "specs/.mcp.json" ]; then \
	  ln -sfn "specs/.mcp.json" ".mcp.json"; \
	  echo "Linked .mcp.json to specs/.mcp.json (remove it to opt out)."; \
	elif [ ! -f ".mcp.json.example" ]; then \
	  echo "No .mcp.json.example found, skipping."; \
	else \
	  rm -f ".mcp.json"; \
	  cp -- ".mcp.json.example" ".mcp.json"; \
	  echo "Copied .mcp.json from .mcp.json.example (remove it to opt out)."; \
	fi
agy: dep-agy agy-settings agy-version
agy-version:
	@echo "🪐 Installed Antigravity CLI $$("$(HOME)/.local/bin/agy" --version)."
dep-agy:
	@[ -n "$(HOME)" ] && [ "$(HOME)" != "/" ] && install -d -m 755 -- "$(HOME)/.local/bin" || true
	@if [ -x "$(HOME)/.local/bin/agy" ]; then \
	  echo "Updating Antigravity CLI..."; \
	  "$(HOME)/.local/bin/agy" update; \
	else \
	  echo "Installing Antigravity CLI..."; \
	  curl -fsSL https://antigravity.google/cli/install.sh | bash; \
	fi
agy-settings:
	@settings="$(HOME)/.gemini/antigravity-cli/settings.json"; \
	mkdir -p -- "$$(dirname -- "$$settings")" && \
	{ [ -s "$$settings" ] || echo '{}' > "$$settings"; } && \
	tmp="$$(mktemp -- "$$settings.XXXXXX")" && \
	if jq '.enableTelemetry = false | .showFeedbackSurvey = false' "$$settings" > "$$tmp"; then \
	  mv -f -- "$$tmp" "$$settings"; \
	  echo "Disabled telemetry and feedback surveys in $$settings."; \
	else \
	  rm -f -- "$$tmp"; exit 1; \
	fi
	@echo "If you sign in with a Google account, also turn off \"Enable Telemetry\" with /config in agy."
codex: dep-codex codex-version codex-skills
codex-version:
	@echo "🤖 Installed $$(codex --version)."
dep-codex:
	@echo "Installing Codex CLI..."
	@[ -n "$(CODEX_HOME)" ] && [ "$(CODEX_HOME)" != "/" ] && install -d -m 700 -- "$(CODEX_HOME)" || true
	@if command -v sudo >/dev/null 2>&1; then \
	  sudo npm install -g --location=global --ignore-scripts --no-audit --no-fund --no-update-notifier "@openai/codex@latest"; \
	else \
	  npm install -g --location=global --ignore-scripts --no-audit --no-fund --no-update-notifier "@openai/codex@latest"; \
	fi
skills: agents-skills claude-skills
agents-skills: codex-skills
codex-skills:
	@if [ -d "specs/.agents/skills" ]; then \
	  echo "Linking Codex skills from specs/.agents/skills..."; \
	  install -d -m 755 -- ".agents/skills"; \
	  for link in .agents/skills/*; do \
	    [ -L "$$link" ] || continue; \
	    target=$$(readlink "$$link"); \
	    case "$$target" in \
	      ../../specs/.agents/skills/*) \
	        name=$$(basename "$$link"); \
	        [ -d "specs/.agents/skills/$$name" ] || rm -- "$$link"; \
	        ;; \
	    esac; \
	  done; \
	  for src in specs/.agents/skills/*/; do \
	    [ -d "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link=".agents/skills/$$name"; \
	    target="../../specs/.agents/skills/$$name"; \
	    if [ -L "$$link" ] || [ ! -e "$$link" ]; then \
	      ln -sfn "$$target" "$$link"; \
	    else \
	      echo "$$link exists and is not a symlink, skipping"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.agents/skills directory found, skipping."; \
	fi
	@set -e; if [ -d "specs/.agents/agents" ]; then \
	  echo "Installing Codex agent roles from specs/.agents/agents..."; \
	  install -d -m 755 -- ".codex/agents" ".codex/.managed-agents"; \
	  for dest in .codex/agents/*.toml; do \
	    name=$$(basename "$$dest"); \
	    if [ -L "$$dest" ]; then \
	      target=$$(readlink "$$dest"); \
	      case "$$target" in \
	        ../../specs/.agents/agents/"$$name") rm -- "$$dest" ;; \
	      esac; \
	    elif [ -f ".codex/.managed-agents/$$name" ] && [ ! -f "specs/.agents/agents/$$name" ]; then \
	      rm -f -- "$$dest" ".codex/.managed-agents/$$name"; \
	    fi; \
	  done; \
	  for src in specs/.agents/agents/*.toml; do \
	    [ -f "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    dest=".codex/agents/$$name"; \
	    if [ -L "$$dest" ] || { [ -e "$$dest" ] && [ ! -f ".codex/.managed-agents/$$name" ]; }; then \
	      echo "$$dest exists and is not managed, skipping"; \
	    else \
	      install -m 644 -- "$$src" "$$dest"; \
	      touch -- ".codex/.managed-agents/$$name"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.agents/agents directory found, skipping."; \
	fi
gh: dep-gh gh-version
gh-version:
	@echo "🐙 Installed $$(gh --version | head -n 1)."
dep-gh:
	@echo "Installing GitHub CLI..."
	@if command -v apt-get >/dev/null 2>&1; then \
	  ./scripts/dist/install-gh.sh; \
	elif command -v dnf >/dev/null 2>&1; then \
	  if command -v sudo >/dev/null 2>&1; then \
	    sudo dnf install -y gh; \
	  else \
	    dnf install -y gh; \
	  fi; \
	elif command -v brew >/dev/null 2>&1; then \
	  brew install gh; \
	else \
	  echo "ERROR: Could not install gh automatically. See https://cli.github.com/"; \
	  exit 1; \
	fi
claude: claude-skills
	@[ -n "$(HOME)" ] && [ "$(HOME)" != "/" ] && install -d -m 755 -- "$(HOME)/.local/bin" || true
	@[ -n "$(CLAUDE_CONFIG_DIR)" ] && [ "$(CLAUDE_CONFIG_DIR)" != "/" ] && install -d -m 755 -- "$(CLAUDE_CONFIG_DIR)" || true
	@if command -v claude >/dev/null 2>&1; then \
	  echo "Updating Claude Code..."; \
	  claude update; \
	else \
	  echo "Installing Claude Code..."; \
	  curl -fsSL https://claude.ai/install.sh | bash; \
	fi
claude-skills:
	@if [ -d "specs/.claude/skills" ]; then \
	  echo "Linking Claude Code skills from specs/.claude/skills..."; \
	  install -d -m 755 -- ".claude/skills"; \
	  for src in specs/.claude/skills/*/; do \
	    [ -d "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link=".claude/skills/$$name"; \
	    target="../../specs/.claude/skills/$$name"; \
	    if [ -L "$$link" ] || [ ! -e "$$link" ]; then \
	      ln -sfn "$$target" "$$link"; \
	    else \
	      echo "$$link exists and is not a symlink, skipping"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.claude/skills directory found, skipping."; \
	fi
	@if [ -d "specs/.claude/agents" ]; then \
	  echo "Linking Claude Code subagents from specs/.claude/agents..."; \
	  install -d -m 755 -- ".claude/agents"; \
	  for src in specs/.claude/agents/*.md; do \
	    [ -f "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link=".claude/agents/$$name"; \
	    target="../../specs/.claude/agents/$$name"; \
	    if [ -L "$$link" ] || [ ! -e "$$link" ]; then \
	      ln -sfn "$$target" "$$link"; \
	    else \
	      echo "$$link exists and is not a symlink, skipping"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.claude/agents directory found, skipping."; \
	fi
	@if [ -d "specs/.claude/output-styles" ]; then \
	  echo "Linking Claude Code output styles from specs/.claude/output-styles..."; \
	  install -d -m 755 -- ".claude/output-styles"; \
	  for src in specs/.claude/output-styles/*.md; do \
	    [ -f "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link=".claude/output-styles/$$name"; \
	    target="../../specs/.claude/output-styles/$$name"; \
	    if [ -L "$$link" ] || [ ! -e "$$link" ]; then \
	      ln -sfn "$$target" "$$link"; \
	    else \
	      echo "$$link exists and is not a symlink, skipping"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.claude/output-styles directory found, skipping."; \
	fi
	@if [ -d "specs/.claude/scripts" ]; then \
	  echo "Linking Claude Code scripts from specs/.claude/scripts..."; \
	  install -d -m 755 -- ".claude/scripts"; \
	  for src in specs/.claude/scripts/*; do \
	    [ -f "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link=".claude/scripts/$$name"; \
	    target="../../specs/.claude/scripts/$$name"; \
	    if [ -L "$$link" ] || [ ! -e "$$link" ]; then \
	      ln -sfn "$$target" "$$link"; \
	    else \
	      echo "$$link already exists and is not a symlink, skipping"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.claude/scripts directory found, skipping."; \
	fi
	@if [ -d "specs/.claude/bin" ]; then \
	  echo "Linking Claude Code model wrappers from specs/.claude/bin..."; \
	  [ -n "$(HOME)" ] && [ "$(HOME)" != "/" ] && install -d -m 755 -- "$(HOME)/.local/bin" || true; \
	  for src in specs/.claude/bin/*; do \
	    [ -f "$$src" ] || continue; \
	    name=$$(basename "$$src"); \
	    link="$(HOME)/.local/bin/$$name"; \
	    if [ -e "$$link" ] || [ -L "$$link" ]; then \
	      echo "$$link already exists, skipping"; \
	    else \
	      ln -s "$(CURDIR)/specs/.claude/bin/$$name" "$$link"; \
	    fi; \
	  done; \
	else \
	  echo "No specs/.claude/bin directory found, skipping."; \
	fi
claude-playwright:
	@if ! command -v claude >/dev/null 2>&1; then \
	  echo "Claude Code is not installed, run 'make claude' first."; \
	  exit 1; \
	elif claude mcp get playwright >/dev/null 2>&1; then \
	  echo "Keeping the existing Playwright MCP server."; \
	else \
	  echo "Adding the Playwright MCP server for this checkout (restart Claude Code to load it)..."; \
	  claude mcp add playwright --scope local -- npx --yes @playwright/mcp@latest --browser chrome; \
	fi
dep-go:
	go mod download
	go build -v ./...
dep-upgrade:
	go get -u -t ./...
frontend-update:
	make -C frontend update
dep-upgrade-js: frontend-update
# Installs every model a development build runs or ships; assets/.buildignore must list the same.
BUNDLED_MODELS = efficientformerv2_s2 facenet sface yahoo_open_nsfw yunet
dep-models: check-buildignore
	scripts/dist/download-models.sh $(BUNDLED_MODELS)
dep-tensorflow: dep-models
dep-onnx: dep-models
dep-acceptance: storage/acceptance
storage/acceptance:
	[ -f "./storage/acceptance/index.db" ] || (cd storage && rm -rf acceptance && wget -c https://dl.photoprism.app/qa/acceptance.tar.gz -O - | tar -xz)
zip-facenet:
	(cd assets && zip -r facenet.zip facenet -x "*/.*" -x "*/version.txt")
build-js:
	$(MAKE) -C frontend build
build-go: build-develop
build-develop:
	rm -f $(BINARY_NAME)
	scripts/build.sh develop $(BINARY_NAME)
build-debug:
	rm -f "$(BINARY_NAME)-debug"
	scripts/build.sh debug "$(BINARY_NAME)-debug"
build-prod:
	rm -f $(BINARY_NAME)
	scripts/build.sh prod $(BINARY_NAME)
build-race:
	rm -f $(BINARY_NAME)
	scripts/build.sh race $(BINARY_NAME)
build-static:
	rm -f $(BINARY_NAME)
	scripts/build.sh static $(BINARY_NAME)
build-libheif: build-libheif-amd64 build-libheif-arm64
build-libheif-amd64:
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:resolute ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:stonking ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:questing ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:plucky ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:noble ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:jammy ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:bookworm ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:trixie ./scripts/dist/build-libheif.sh v1.23.7
build-libheif-arm64:
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:resolute ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:stonking ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:questing ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:plucky ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:noble ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:jammy ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:bookworm ./scripts/dist/build-libheif.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:trixie ./scripts/dist/build-libheif.sh v1.23.7
build-libheif-latest: build-libheif-amd64-latest build-libheif-arm64-latest
build-libheif-amd64-latest:
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:stonking ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:resolute ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:questing ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:plucky ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:noble ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:jammy ./scripts/dist/build-libheif.sh
build-libheif-arm64-latest:
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:stonking ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:resolute ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:questing ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:plucky ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:noble ./scripts/dist/build-libheif.sh
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:jammy ./scripts/dist/build-libheif.sh
build-libheif-deb: build-libheif-deb-amd64 build-libheif-deb-arm64
build-libheif-deb-amd64:
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:resolute ./scripts/dist/build-libheif-deb.sh v1.23.7
	docker run --rm -u $(UID) --platform=amd64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/develop:stonking ./scripts/dist/build-libheif-deb.sh v1.23.7
build-libheif-deb-arm64:
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:resolute ./scripts/dist/build-libheif-deb.sh v1.23.7
	docker run --rm -u $(UID) --platform=arm64 --pull=always -v ".:/go/src/github.com/photoprism/photoprism" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/develop:stonking ./scripts/dist/build-libheif-deb.sh v1.23.7
build-tensorflow: docker-tensorflow-amd64
docker-tensorflow: docker-tensorflow-amd64
docker-tensorflow-amd64:
	docker build --pull --no-cache -t photoprism/tensorflow:latest -t photoprism/tensorflow:amd64 -t photoprism/tensorflow:$(TF_VERSION)-amd64 --build-arg TF_VERSION=$(TF_VERSION) docker/tensorflow
terminal-tensorflow: terminal-tensorflow-amd64
terminal-tensorflow-amd64:
	mkdir -p ./build
	docker run --rm --pull missing -ti --platform=amd64 -v "./build:/build" -e BUILD_ARCH=amd64 -e SYSTEM_ARCH=amd64 photoprism/tensorflow:amd64 bash
build-tensorflow-arm64: docker-tensorflow-arm64
docker-tensorflow-arm64:
	docker build --pull --no-cache -t photoprism/tensorflow:arm64 -t photoprism/tensorflow:$(TF_VERSION)-arm64 --build-arg TF_VERSION=$(TF_VERSION) docker/tensorflow/arm64
terminal-tensorflow-arm64:
	mkdir -p ./build
	docker run --rm --pull missing -ti --platform=arm64 -v "./build:/build" -e BUILD_ARCH=arm64 -e SYSTEM_ARCH=arm64 photoprism/tensorflow:arm64 bash
build-setup: build-setup-nas-raspberry-pi
build-setup-nas-raspberry-pi:
	./scripts/setup/nas/raspberry-pi/build.sh
watch-js:
	$(MAKE) -C frontend watch
test-sh:
	$(info Running shell script tests...)
	bash scripts/test/acceptance-server-test.sh
	bash scripts/test/acceptance-db-test.sh
	bash scripts/test/acceptance-hub-test.sh
	bash scripts/test/git-checkout-test.sh
	bash scripts/test/gettext-lint-test.sh
	bash scripts/test/s6-finish-test.sh
	bash scripts/test/time-test.sh
test-js:
	$(info Running JS unit tests...)
	(cd frontend && npm run test)
acceptance:
	$(info Running public-mode tests in Chrome...)
	(cd frontend &&	find ./tests/acceptance -type f -name "*.js" | xargs -i perl -0777 -ne 'while(/(?:mode: \"auth[^,]*\,)|(Multi-Window\:[A-Za-z 0-9\-_]*)/g){print "$$1\n" if ($$1);}' {} | xargs -I testname bash -c 'npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --experimental-multiple-windows --test-meta mode=public --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) --test "testname" "tests/acceptance"')
	(cd frontend && npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --test-grep "^(Common|Core)\:*" --test-meta mode=public --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) "tests/acceptance")
acceptance-short:
	$(info Running JS acceptance tests in Chrome...)
	(cd frontend &&	find ./tests/acceptance -type f -name "*.js" | xargs -i perl -0777 -ne 'while(/(?:mode: \"auth[^,]*\,)|(Multi-Window\:[A-Za-z 0-9\-_]*)/g){print "$$1\n" if ($$1);}' {} | xargs -I testname bash -c 'npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --experimental-multiple-windows --test-meta mode=public,type=short --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) --test "testname" "tests/acceptance"')
	(cd frontend && npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --test-grep "^(Common|Core)\:*" --test-meta mode=public,type=short --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) "tests/acceptance")
acceptance-auth:
	$(info Running JS acceptance-auth tests in Chrome...)
	(cd frontend &&	find ./tests/acceptance -type f -name "*.js" | xargs -i perl -0777 -ne 'while(/(?:mode: \"public[^,]*\,)|(Multi-Window\:[A-Za-z 0-9\-_]*)/g){print "$$1\n" if ($$1);}' {} | xargs -I testname bash -c 'npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --experimental-multiple-windows --test-meta mode=auth --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) --test "testname" "tests/acceptance"')
	(cd frontend &&	npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --test-grep "^(Common|Core)\:*" --test-meta mode=auth --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) "tests/acceptance")
acceptance-auth-short:
	$(info Running JS acceptance-auth tests in Chrome...)
	(cd frontend &&	find ./tests/acceptance -type f -name "*.js" | xargs -i perl -0777 -ne 'while(/(?:mode: \"public[^,]*\,)|(Multi-Window\:[A-Za-z 0-9\-_]*)/g){print "$$1\n" if ($$1);}' {} | xargs -I testname bash -c 'npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --experimental-multiple-windows --test-meta mode=auth,type=short --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) --test "testname" "tests/acceptance"')
	(cd frontend &&	npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --test-grep "^(Common|Core)\:*" --test-meta mode=auth,type=short --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) "tests/acceptance")
acceptance-api:
	$(info Running JS acceptance-api tests in Chrome...)
	(cd frontend &&	npm run testcafe -- "chrome --headless=new --use-gl=angle --use-angle=swiftshader --disable-features=LocalNetworkAccessChecks" --test-meta mode=api --config-file ./.testcaferc.cjs $(TESTCAFE_VIDEO) "tests/acceptance")
vitest-watch:
	$(info Running Vitest unit tests in watch mode...)
	(cd frontend && npm run test-watch)
vitest-coverage:
	$(info Running Vitest unit tests with coverage...)
	(cd frontend && npm run test-coverage)
vitest-component:
	$(info Running Vitest component tests...)
	(cd frontend && npm run test-component)
reset-mariadb:
	$(info Resetting photoprism database...)
	$(MARIADB) < scripts/sql/reset-photoprism.sql
# Drops the Go test databases (testdb_<pkg>_<hash>) and acceptance_<pkg>_<hash> databases left by older checkouts.
reset-mariadb-testdb:
	$(info Resetting testdb database...)
	$(MARIADB) < scripts/sql/reset-testdb.sql
	$(MARIADB) -N -B -r -e "SELECT CONCAT('DROP DATABASE \`', REPLACE(schema_name, '\`', '\`\`'), '\`;') FROM information_schema.schemata WHERE schema_name LIKE 'testdb\_%' OR schema_name LIKE 'acceptance\_%'" | $(MARIADB)
reset-mariadb-local:
	$(info Resetting local database...)
	$(MARIADB) < scripts/sql/reset-local.sql
reset-mariadb-all: reset-mariadb-testdb reset-mariadb-local
reset-testdb: reset-sqlite reset-mariadb-testdb
# Drops the Go test databases (testdb_<pkg>_<hash>) and acceptance_<pkg>_<hash> databases left by older checkouts.
reset-postgres-testdb:
	$(info Resetting PostgreSQL test databases...)
	@stmts="$$($(PSQL) "$(POSTGRES_ADMIN_URI)" -v ON_ERROR_STOP=1 -At -c "SELECT format('DROP DATABASE %I WITH (FORCE);', datname) FROM pg_database WHERE datname LIKE 'testdb\_%' OR datname LIKE 'acceptance\_%'")" && \
	printf '%s\n' "$$stmts" | $(PSQL) "$(POSTGRES_ADMIN_URI)" -v ON_ERROR_STOP=1 -q
reset-sqlite:
	$(info Removing test database files...)
	find ./internal -type f \( \
		-iname '.*.db' \
		-o -iname '.*.db-journal' \
		-o -iname '.*.db-wal' \
		-o -iname '.*.db-shm' \
		-o -iname '.test.*' \
	\) -delete
run-test-short:
	$(info Running short Go tests in parallel mode...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -short -timeout $(GOTEST_SHORT_TIMEOUT) ./pkg/... ./internal/... ./.../internal/...
run-test-go:
	$(info Running Go tests with tags "$(GOTEST_TAGS)"...)
	$(GOTEST) -parallel 1 -count 1 -cpu 1 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./pkg/... ./internal/... ./.../internal/...
run-test-hub:
	$(info Running all Go tests with hub requests...)
	env PHOTOPRISM_TEST_HUB="true" $(GOTEST) -parallel 1 -count 1 -cpu 1 -tags="$(GOTEST_TAGS),debug" -timeout $(GOTEST_TIMEOUT) ./pkg/... ./internal/...
run-test-mariadb:
	$(info Running Go tests on MariaDB with tags "$(GOTEST_TAGS)"...)
	PHOTOPRISM_TEST_DRIVER="mysql" PHOTOPRISM_TEST_DSN="root:photoprism@tcp(mariadb:$${MARIADB_PORT:-4001})/testdb?charset=utf8mb4,utf8&collation=utf8mb4_unicode_ci&parseTime=true" $(GOTEST) -parallel 1 -count 1 -cpu 1 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./pkg/... ./internal/...
run-test-postgres:
	$(info Running Go tests on PostgreSQL with tags "$(GOTEST_TAGS)"...)
	PHOTOPRISM_TEST_DRIVER="postgres" PHOTOPRISM_TEST_DSN="$(POSTGRES_TEST_DSN)" $(GOTEST) -parallel 1 -count 1 -cpu 1 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./pkg/... ./internal/...
run-test-pkg:
	$(info Running all Go tests in "/pkg"...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./pkg/...
run-test-ai:
	$(info Running all AI tests...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/ai/...
run-test-api:
	$(info Running all API tests...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/api/...
run-test-video:
	$(info Running all video tests...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/ffmpeg/... ./internal/photoprism/dl/... ./pkg/media/...
run-test-entity:
	$(info Running all Entity tests...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/entity/...
run-test-commands:
	$(info Running all CLI command tests...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/commands/...
run-test-photoprism:
	$(info Running all Go tests in "/internal/photoprism"...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./internal/photoprism/...
test-parallel:
	$(info Running all Go tests in parallel mode...)
	$(GOTEST) -parallel 2 -count 1 -cpu 2 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) ./pkg/... ./internal/... ./.../internal/...
test-verbose:
	$(info Running all Go tests in verbose mode...)
	$(GOTEST) -parallel 1 -count 1 -cpu 1 -tags="$(GOTEST_TAGS)" -timeout $(GOTEST_TIMEOUT) -v ./pkg/... ./internal/... ./.../internal/...
test-race:
	$(info Running all Go tests with race detection in verbose mode...)
	$(GOTEST) -tags="$(GOTEST_TAGS)" -race -timeout 60m -v ./pkg/... ./internal/... ./.../internal/...
test-coverage:
	$(info Running all Go tests with code coverage report...)
	go test -parallel 1 -count 1 -cpu 1 -failfast -tags="$(GOTEST_TAGS)" -timeout 30m -coverprofile coverage.txt -covermode atomic ./pkg/... ./internal/... ./.../internal/...
	go tool cover -html=coverage.txt -o coverage.html
	go tool cover -func coverage.txt  | grep total:
git-pull:
	@echo "Pulling changes from remote repositories..."; \
	if [ -d .git ]; then \
		echo "Updating photoprism"; \
		git pull --ff-only || echo "Warning: git pull failed in root"; \
	else \
		echo "Skipping: current directory is not a Git repo"; \
	fi; \
	for d in */ ; do \
		[ -d "$$d" ] || continue; \
		[ -d "$$d/.git" ] || continue; \
		echo "Updating photoprism/$$d"; \
		git -C "$$d" pull --ff-only || echo "Warning: git pull failed in $$d"; \
	done;
GIT_BRANCH_ORIGIN := $(origin BRANCH)
git-checkout: override export BRANCH := $(value BRANCH)
git-checkout:
	@[ "$(GIT_BRANCH_ORIGIN)" = "command line" ] && [ -n "$$BRANCH" ] || { echo 'Usage: make git-checkout BRANCH=<branch>'; exit 2; }
	@bash ./scripts/git-checkout.sh "$$BRANCH"
git-develop:
	@bash ./scripts/git-checkout.sh develop
git-rebase: override export BRANCH := $(value BRANCH)
git-rebase:
	@if [ "$(GIT_BRANCH_ORIGIN)" = "command line" ]; then b="$$BRANCH"; else b=develop; fi; \
	bash ./scripts/git-checkout.sh --rebase "$$b"
git-status:
	@bash ./scripts/git-checkout.sh --status
docker-pull:
	$(DOCKER_COMPOSE) --profile=all pull --ignore-pull-failures
	$(DOCKER_COMPOSE) -f compose.latest.yaml pull --ignore-pull-failures
build-docker: docker-build
docker-build:
	$(DOCKER_COMPOSE) --profile=postgres --profile=keycloak pull --ignore-pull-failures
	$(DOCKER_COMPOSE) down --remove-orphans
	$(DOCKER_COMPOSE) build --pull
nvidia: nvidia-up
nvidia-build:
	$(DOCKER_COMPOSE) --profile=qdrant -f compose.nvidia.yaml pull --ignore-pull-failures
	$(DOCKER_COMPOSE) --profile=qdrant -f compose.nvidia.yaml build
nvidia-up:
	$(DOCKER_COMPOSE) --profile=qdrant -f compose.nvidia.yaml pull --ignore-pull-failures
	$(DOCKER_COMPOSE) --profile=qdrant -f compose.nvidia.yaml up --remove-orphans
nvidia-down:
	$(DOCKER_COMPOSE) --profile=qdrant -f compose.nvidia.yaml down --remove-orphans
intel: intel-up
intel-build:
	$(DOCKER_COMPOSE) -f compose.intel.yaml pull --ignore-pull-failures
	$(DOCKER_COMPOSE) -f compose.intel.yaml build
intel-up:
	$(DOCKER_COMPOSE) -f compose.intel.yaml pull --ignore-pull-failures
	$(DOCKER_COMPOSE) -f compose.intel.yaml up --remove-orphans
intel-down:
	$(DOCKER_COMPOSE) -f compose.intel.yaml down --remove-orphans
develop: docker-develop
docker-develop: docker-develop-latest
docker-develop-all: docker-develop-latest docker-develop-other
docker-develop-latest: docker-develop-ubuntu
docker-develop-debian: docker-develop-bookworm docker-develop-bookworm-slim
docker-develop-ubuntu: docker-develop-stonking docker-develop-stonking-slim
docker-develop-legacy: docker-develop-jammy docker-develop-jammy-slim
docker-develop-other: docker-develop-debian docker-develop-bullseye docker-develop-bullseye-slim docker-develop-buster
docker-develop-bookworm:
	docker pull --platform=amd64 debian:bookworm-slim
	docker pull --platform=arm64 debian:bookworm-slim
	docker pull --platform=arm debian:bookworm-slim
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 bookworm /bookworm "-t photoprism/develop:debian"
docker-develop-bookworm-slim:
	docker pull --platform=amd64 debian:bookworm-slim
	docker pull --platform=arm64 debian:bookworm-slim
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 bookworm-slim /bookworm-slim
docker-develop-trixie:
	docker pull --platform=amd64 debian:trixie-slim
	docker pull --platform=arm64 debian:trixie-slim
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 trixie /trixie
docker-develop-trixie-slim:
	docker pull --platform=amd64 debian:trixie-slim
	docker pull --platform=arm64 debian:trixie-slim
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 trixie-slim /trixie-slim
docker-develop-bullseye:
	docker pull --platform=amd64 golang:1-bullseye
	docker pull --platform=arm64 golang:1-bullseye
	docker pull --platform=arm golang:1-bullseye
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 bullseye /bullseye
docker-develop-bullseye-slim:
	docker pull --platform=amd64 debian:bullseye-slim
	docker pull --platform=arm64 debian:bullseye-slim
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 bullseye-slim /bullseye-slim
docker-develop-buster:
	docker pull --platform=amd64 golang:1-buster
	docker pull --platform=arm64 golang:1-buster
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 buster /buster
docker-develop-impish:
	docker pull --platform=amd64 ubuntu:impish
	docker pull --platform=arm64 ubuntu:impish
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 impish /impish
docker-develop-jammy:
	docker pull --platform=amd64 ubuntu:jammy
	docker pull --platform=arm64 ubuntu:jammy
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 jammy /jammy
docker-develop-jammy-slim:
	docker pull --platform=amd64 ubuntu:jammy
	docker pull --platform=arm64 ubuntu:jammy
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 jammy-slim /jammy-slim
docker-develop-lunar:
	docker pull --platform=amd64 ubuntu:lunar
	docker pull --platform=arm64 ubuntu:lunar
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 lunar /lunar
docker-develop-lunar-slim:
	docker pull --platform=amd64 ubuntu:lunar
	docker pull --platform=arm64 ubuntu:lunar
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 lunar-slim /lunar-slim
docker-develop-mantic:
	docker pull --platform=amd64 ubuntu:mantic
	docker pull --platform=arm64 ubuntu:mantic
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 mantic /mantic
docker-develop-mantic-slim:
	docker pull --platform=amd64 ubuntu:mantic
	docker pull --platform=arm64 ubuntu:mantic
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 mantic-slim /mantic-slim
docker-develop-noble:
	docker pull --platform=amd64 ubuntu:noble
	docker pull --platform=arm64 ubuntu:noble
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 noble /noble
docker-develop-noble-slim:
	docker pull --platform=amd64 ubuntu:noble
	docker pull --platform=arm64 ubuntu:noble
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 noble-slim /noble-slim
docker-develop-oracular:
	docker pull --platform=amd64 ubuntu:oracular
	docker pull --platform=arm64 ubuntu:oracular
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 oracular /oracular
docker-develop-oracular-slim:
	docker pull --platform=amd64 ubuntu:oracular
	docker pull --platform=arm64 ubuntu:oracular
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 oracular-slim /oracular-slim
docker-develop-plucky:
	docker pull --platform=amd64 ubuntu:plucky
	docker pull --platform=arm64 ubuntu:plucky
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 plucky /plucky
docker-develop-plucky-slim:
	docker pull --platform=amd64 ubuntu:plucky
	docker pull --platform=arm64 ubuntu:plucky
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 plucky-slim /plucky-slim
docker-develop-questing:
	docker pull --platform=amd64 ubuntu:questing
	docker pull --platform=arm64 ubuntu:questing
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 questing /questing
docker-develop-questing-slim:
	docker pull --platform=amd64 ubuntu:questing
	docker pull --platform=arm64 ubuntu:questing
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 questing-slim /questing-slim
docker-develop-resolute:
	docker pull --platform=amd64 ubuntu:resolute
	docker pull --platform=arm64 ubuntu:resolute
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 resolute /resolute
docker-develop-resolute-slim:
	docker pull --platform=amd64 ubuntu:resolute
	docker pull --platform=arm64 ubuntu:resolute
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 resolute-slim /resolute-slim
docker-develop-stonking:
	docker pull --platform=amd64 ubuntu:stonking
	docker pull --platform=arm64 ubuntu:stonking
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 stonking /stonking "-t photoprism/develop:latest -t photoprism/develop:ubuntu"
docker-develop-stonking-slim:
	docker pull --platform=amd64 ubuntu:stonking
	docker pull --platform=arm64 ubuntu:stonking
	scripts/docker/buildx-multi.sh develop linux/amd64,linux/arm64 stonking-slim /stonking-slim
unstable: docker-unstable
docker-unstable: docker-unstable-mantic
docker-unstable-jammy:
	docker pull --platform=amd64 photoprism/develop:jammy
	docker pull --platform=amd64 photoprism/develop:jammy-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64 unstable-ce /jammy
docker-unstable-lunar:
	docker pull --platform=amd64 photoprism/develop:lunar
	docker pull --platform=amd64 photoprism/develop:lunar-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64 unstable-ce /lunar
docker-unstable-mantic:
	docker pull --platform=amd64 photoprism/develop:mantic
	docker pull --platform=amd64 photoprism/develop:mantic-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64 unstable-ce /mantic
preview: docker-preview-ce
docker-preview: docker-preview-ce
docker-preview-all: docker-preview-latest docker-preview-other
docker-preview-ce: docker-preview-stonking
docker-preview-latest: docker-preview-ubuntu
docker-preview-debian: docker-preview-bookworm
docker-preview-ubuntu: docker-preview-stonking
docker-preview-other: docker-preview-debian docker-preview-bullseye
docker-preview-arm: docker-preview-arm64
docker-preview-bookworm:
	docker pull --platform=amd64 photoprism/develop:bookworm
	docker pull --platform=amd64 photoprism/develop:bookworm-slim
	docker pull --platform=arm64 photoprism/develop:bookworm
	docker pull --platform=arm64 photoprism/develop:bookworm-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-bookworm /bookworm "-t photoprism/photoprism:preview-ce-debian"
docker-preview-arm64:
	docker pull --platform=arm64 photoprism/develop:stonking
	docker pull --platform=arm64 photoprism/develop:stonking-slim
	scripts/docker/buildx.sh photoprism linux/arm64 preview-arm64 /stonking
docker-preview-bullseye:
	docker pull --platform=amd64 photoprism/develop:bullseye
	docker pull --platform=amd64 photoprism/develop:bullseye-slim
	docker pull --platform=arm64 photoprism/develop:bullseye
	docker pull --platform=arm64 photoprism/develop:bullseye-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /bullseye
docker-preview-buster:
	docker pull --platform=amd64 photoprism/develop:buster
	docker pull --platform=arm64 photoprism/develop:buster
	docker pull --platform=amd64 debian:buster-slim
	docker pull --platform=arm64 debian:buster-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /buster
docker-preview-impish:
	docker pull --platform=amd64 photoprism/develop:impish
	docker pull --platform=arm64 photoprism/develop:impish
	docker pull --platform=amd64 ubuntu:impish
	docker pull --platform=arm64 ubuntu:impish
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /impish
docker-preview-jammy:
	docker pull --platform=amd64 photoprism/develop:jammy
	docker pull --platform=amd64 photoprism/develop:jammy-slim
	docker pull --platform=arm64 photoprism/develop:jammy
	docker pull --platform=arm64 photoprism/develop:jammy-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /jammy
docker-preview-lunar:
	docker pull --platform=amd64 photoprism/develop:lunar
	docker pull --platform=amd64 photoprism/develop:lunar-slim
	docker pull --platform=arm64 photoprism/develop:lunar
	docker pull --platform=arm64 photoprism/develop:lunar-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /lunar
docker-preview-mantic:
	docker pull --platform=amd64 photoprism/develop:mantic
	docker pull --platform=amd64 photoprism/develop:mantic-slim
	docker pull --platform=arm64 photoprism/develop:mantic
	docker pull --platform=arm64 photoprism/develop:mantic-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /mantic
docker-preview-noble:
	docker pull --platform=amd64 photoprism/develop:noble
	docker pull --platform=amd64 photoprism/develop:noble-slim
	docker pull --platform=arm64 photoprism/develop:noble
	docker pull --platform=arm64 photoprism/develop:noble-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /noble
docker-preview-oracular:
	docker pull --platform=amd64 photoprism/develop:oracular
	docker pull --platform=amd64 photoprism/develop:oracular-slim
	docker pull --platform=arm64 photoprism/develop:oracular
	docker pull --platform=arm64 photoprism/develop:oracular-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /oracular
docker-preview-plucky:
	docker pull --platform=amd64 photoprism/develop:plucky
	docker pull --platform=amd64 photoprism/develop:plucky-slim
	docker pull --platform=arm64 photoprism/develop:plucky
	docker pull --platform=arm64 photoprism/develop:plucky-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /plucky
docker-preview-questing:
	docker pull --platform=amd64 photoprism/develop:questing
	docker pull --platform=amd64 photoprism/develop:questing-slim
	docker pull --platform=arm64 photoprism/develop:questing
	docker pull --platform=arm64 photoprism/develop:questing-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-questing /questing
docker-preview-resolute:
	docker pull --platform=amd64 photoprism/develop:resolute
	docker pull --platform=amd64 photoprism/develop:resolute-slim
	docker pull --platform=arm64 photoprism/develop:resolute
	docker pull --platform=arm64 photoprism/develop:resolute-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-resolute /resolute
docker-preview-stonking:
	docker pull --platform=amd64 photoprism/develop:stonking
	docker pull --platform=amd64 photoprism/develop:stonking-slim
	docker pull --platform=arm64 photoprism/develop:stonking
	docker pull --platform=arm64 photoprism/develop:stonking-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 preview-ce /stonking
release: docker-release
docker-release: docker-release-latest
docker-release-all: docker-release-latest docker-release-other
docker-release-latest: docker-release-ubuntu
docker-release-debian: docker-release-bookworm
docker-release-ubuntu: docker-release-stonking
docker-release-other: docker-release-debian docker-release-bullseye
docker-release-arm: docker-release-arm64
docker-release-bookworm:
	docker pull --platform=amd64 photoprism/develop:bookworm
	docker pull --platform=amd64 photoprism/develop:bookworm-slim
	docker pull --platform=arm64 photoprism/develop:bookworm
	docker pull --platform=arm64 photoprism/develop:bookworm-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-bookworm /bookworm "-t photoprism/photoprism:ce-debian"
docker-release-arm64:
	docker pull --platform=arm64 photoprism/develop:stonking
	docker pull --platform=arm64 photoprism/develop:stonking-slim
	scripts/docker/buildx.sh photoprism linux/arm64 ce-arm64 /stonking
docker-release-bullseye:
	docker pull --platform=amd64 photoprism/develop:bullseye
	docker pull --platform=amd64 photoprism/develop:bullseye-slim
	docker pull --platform=arm64 photoprism/develop:bullseye
	docker pull --platform=arm64 photoprism/develop:bullseye-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-bullseye /bullseye
docker-release-buster:
	docker pull --platform=amd64 photoprism/develop:buster
	docker pull --platform=arm64 photoprism/develop:buster
	docker pull --platform=amd64 debian:buster-slim
	docker pull --platform=arm64 debian:buster-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-buster /buster
docker-release-impish:
	docker pull --platform=amd64 photoprism/develop:impish
	docker pull --platform=arm64 photoprism/develop:impish
	docker pull --platform=amd64 ubuntu:impish
	docker pull --platform=arm64 ubuntu:impish
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-impish /impish
docker-release-jammy:
	docker pull --platform=amd64 photoprism/develop:jammy
	docker pull --platform=amd64 photoprism/develop:jammy-slim
	docker pull --platform=arm64 photoprism/develop:jammy
	docker pull --platform=arm64 photoprism/develop:jammy-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-jammy /jammy
docker-release-lunar:
	docker pull --platform=amd64 photoprism/develop:lunar
	docker pull --platform=amd64 photoprism/develop:lunar-slim
	docker pull --platform=arm64 photoprism/develop:lunar
	docker pull --platform=arm64 photoprism/develop:lunar-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /lunar
docker-release-mantic:
	docker pull --platform=amd64 photoprism/develop:mantic
	docker pull --platform=amd64 photoprism/develop:mantic-slim
	docker pull --platform=arm64 photoprism/develop:mantic
	docker pull --platform=arm64 photoprism/develop:mantic-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /mantic
docker-release-noble:
	docker pull --platform=amd64 photoprism/develop:noble
	docker pull --platform=amd64 photoprism/develop:noble-slim
	docker pull --platform=arm64 photoprism/develop:noble
	docker pull --platform=arm64 photoprism/develop:noble-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /noble
docker-release-oracular:
	docker pull --platform=amd64 photoprism/develop:oracular
	docker pull --platform=amd64 photoprism/develop:oracular-slim
	docker pull --platform=arm64 photoprism/develop:oracular
	docker pull --platform=arm64 photoprism/develop:oracular-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /oracular
docker-release-plucky:
	docker pull --platform=amd64 photoprism/develop:plucky
	docker pull --platform=amd64 photoprism/develop:plucky-slim
	docker pull --platform=arm64 photoprism/develop:plucky
	docker pull --platform=arm64 photoprism/develop:plucky-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /plucky
docker-release-questing:
	docker pull --platform=amd64 photoprism/develop:questing
	docker pull --platform=amd64 photoprism/develop:questing-slim
	docker pull --platform=arm64 photoprism/develop:questing
	docker pull --platform=arm64 photoprism/develop:questing-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-questing /questing
docker-release-resolute:
	docker pull --platform=amd64 photoprism/develop:resolute
	docker pull --platform=amd64 photoprism/develop:resolute-slim
	docker pull --platform=arm64 photoprism/develop:resolute
	docker pull --platform=arm64 photoprism/develop:resolute-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce-resolute /resolute
docker-release-stonking:
	docker pull --platform=amd64 photoprism/develop:stonking
	docker pull --platform=amd64 photoprism/develop:stonking-slim
	docker pull --platform=arm64 photoprism/develop:stonking
	docker pull --platform=arm64 photoprism/develop:stonking-slim
	scripts/docker/buildx-multi.sh photoprism linux/amd64,linux/arm64 ce /stonking
start-traefik:
	$(DOCKER_COMPOSE) up -d --wait traefik
stop-traefik:
	$(DOCKER_COMPOSE) down traefik
start-local:
	$(DOCKER_COMPOSE) -f compose.local.yaml up -d --wait
stop-local:
	$(DOCKER_COMPOSE) -f compose.local.yaml stop
mysql:
	$(DOCKER_COMPOSE) -f compose.mysql.yaml pull mysql
	$(DOCKER_COMPOSE) -f compose.mysql.yaml stop mysql
	$(DOCKER_COMPOSE) -f compose.mysql.yaml up -d --wait mysql
start-mysql:
	$(DOCKER_COMPOSE) -f compose.mysql.yaml up -d --wait mysql
stop-mysql:
	$(DOCKER_COMPOSE) -f compose.mysql.yaml stop mysql
logs-mysql:
	$(DOCKER_COMPOSE) -f compose.mysql.yaml logs -f mysql
test-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml pull photoprism-latest
	$(DOCKER_COMPOSE) -f compose.latest.yaml stop photoprism-latest
	$(DOCKER_COMPOSE) -f compose.latest.yaml up -d --wait photoprism-latest
start-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml up photoprism-latest
stop-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml stop -t 30 photoprism-latest
down-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml down -t 30 photoprism-latest
terminal-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml exec photoprism-latest bash
logs-latest:
	$(DOCKER_COMPOSE) -f compose.latest.yaml logs -f photoprism-latest
test-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml pull photoprism-preview
	$(DOCKER_COMPOSE) -f compose.preview.yaml stop photoprism-preview
	$(DOCKER_COMPOSE) -f compose.preview.yaml up -d --wait photoprism-preview
start-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml up photoprism-preview
stop-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml stop -t 30 photoprism-preview
down-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml down -t 30 photoprism-preview
terminal-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml exec photoprism-preview bash
logs-preview:
	$(DOCKER_COMPOSE) -f compose.preview.yaml logs -f photoprism-preview
docker-local: docker-local-stonking
docker-local-up:
	$(DOCKER_COMPOSE) -f compose.local.yaml up --force-recreate
docker-local-down:
	$(DOCKER_COMPOSE) -f compose.local.yaml down --remove-orphans
docker-local-all: docker-local-stonking docker-local-resolute docker-local-questing docker-local-plucky docker-local-oracular docker-local-noble docker-local-mantic docker-local-lunar docker-local-jammy docker-local-bookworm docker-local-bullseye docker-local-buster
docker-local-bookworm:
	docker pull photoprism/develop:bookworm
	docker pull photoprism/develop:bookworm-slim
	scripts/docker/build.sh photoprism ce-bookworm /bookworm "-t photoprism/photoprism:local"
docker-local-trixie:
	docker pull photoprism/develop:trixie
	docker pull debian:trixie-slim
	scripts/docker/build.sh photoprism ce-trixie /trixie "-t photoprism/photoprism:local"
docker-local-bullseye:
	docker pull photoprism/develop:bullseye
	docker pull photoprism/develop:bullseye-slim
	scripts/docker/build.sh photoprism ce-bullseye /bullseye "-t photoprism/photoprism:local"
docker-local-buster:
	docker pull photoprism/develop:buster
	docker pull debian:buster-slim
	scripts/docker/build.sh photoprism ce-buster /buster "-t photoprism/photoprism:local"
docker-local-impish:
	docker pull photoprism/develop:impish
	docker pull ubuntu:impish
	scripts/docker/build.sh photoprism ce-impish /impish "-t photoprism/photoprism:local"
docker-local-jammy:
	docker pull photoprism/develop:jammy
	docker pull ubuntu:jammy
	scripts/docker/build.sh photoprism ce-jammy /jammy "-t photoprism/photoprism:local"
docker-local-lunar:
	docker pull photoprism/develop:lunar
	docker pull ubuntu:lunar
	scripts/docker/build.sh photoprism ce-lunar /lunar "-t photoprism/photoprism:local"
docker-local-mantic:
	docker pull photoprism/develop:mantic
	docker pull ubuntu:mantic
	scripts/docker/build.sh photoprism ce-mantic /mantic "-t photoprism/photoprism:local"
docker-local-noble:
	docker pull photoprism/develop:noble
	docker pull ubuntu:noble
	scripts/docker/build.sh photoprism ce-noble /noble "-t photoprism/photoprism:local"
docker-local-oracular:
	docker pull photoprism/develop:oracular
	docker pull ubuntu:oracular
	scripts/docker/build.sh photoprism ce-oracular /oracular "-t photoprism/photoprism:local"
docker-local-questing:
	docker pull photoprism/develop:questing
	docker pull ubuntu:questing
	scripts/docker/build.sh photoprism ce-questing /questing "-t photoprism/photoprism:local"
docker-local-plucky:
	docker pull photoprism/develop:plucky
	docker pull ubuntu:plucky
	scripts/docker/build.sh photoprism ce-plucky /plucky "-t photoprism/photoprism:local"
docker-local-resolute:
	docker pull photoprism/develop:resolute
	docker pull ubuntu:resolute
	scripts/docker/build.sh photoprism ce-resolute /resolute "-t photoprism/photoprism:local"
docker-local-stonking:
	docker pull photoprism/develop:stonking
	docker pull ubuntu:stonking
	scripts/docker/build.sh photoprism ce-stonking /stonking "-t photoprism/photoprism:local"
local-develop: docker-local-develop
docker-local-develop: docker-local-develop-stonking
docker-local-develop-all: docker-local-develop-stonking docker-local-develop-resolute docker-local-develop-questing docker-local-develop-oracular docker-local-develop-noble docker-local-develop-mantic docker-local-develop-lunar docker-local-develop-jammy docker-local-develop-bookworm docker-local-develop-bullseye docker-local-develop-buster docker-local-develop-impish
docker-local-develop-bookworm:
	docker pull debian:bookworm-slim
	scripts/docker/build.sh develop bookworm /bookworm
docker-local-develop-trixie:
	docker pull debian:trixie-slim
	scripts/docker/build.sh develop trixie /trixie
docker-local-develop-bullseye:
	docker pull golang:1-bullseye
	scripts/docker/build.sh develop bullseye /bullseye
docker-local-develop-buster:
	docker pull golang:1-buster
	scripts/docker/build.sh develop buster /buster
docker-local-develop-impish:
	docker pull ubuntu:impish
	scripts/docker/build.sh develop impish /impish
docker-local-develop-jammy:
	docker pull ubuntu:jammy
	scripts/docker/build.sh develop jammy /jammy
docker-local-develop-lunar:
	docker pull ubuntu:lunar
	scripts/docker/build.sh develop lunar /lunar
docker-local-develop-mantic:
	docker pull ubuntu:mantic
	scripts/docker/build.sh develop mantic /mantic
docker-local-develop-noble:
	docker pull ubuntu:noble
	scripts/docker/build.sh develop noble /noble
docker-local-develop-oracular:
	docker pull ubuntu:oracular
	scripts/docker/build.sh develop oracular /oracular
docker-local-develop-questing:
	docker pull ubuntu:questing
	scripts/docker/build.sh develop questing /questing
docker-local-develop-plucky:
	docker pull ubuntu:plucky
	scripts/docker/build.sh develop plucky /plucky
docker-local-develop-resolute:
	docker pull ubuntu:resolute
	scripts/docker/build.sh develop resolute /resolute
docker-local-develop-stonking:
	docker pull ubuntu:stonking
	scripts/docker/build.sh develop stonking /stonking
docker-ddns:
	docker pull golang:alpine
	scripts/docker/buildx-multi.sh ddns linux/amd64,linux/arm64 $(BUILD_DATE)
demo: docker-demo
docker-demo: docker-demo-latest
docker-demo-all: docker-demo-latest docker-demo-debian
docker-demo-latest:
	docker pull photoprism/photoprism:preview-ce
	scripts/docker/build.sh demo ce
	scripts/docker/push.sh demo ce
docker-demo-debian:
	docker pull photoprism/photoprism:preview-ce-debian
	scripts/docker/build.sh demo debian /debian
	scripts/docker/push.sh demo debian
docker-demo-ubuntu:
	docker pull photoprism/photoprism:preview-ce-ubuntu
	scripts/docker/build.sh demo ubuntu /ubuntu
	scripts/docker/push.sh demo ubuntu
docker-demo-unstable:
	docker pull photoprism/photoprism:unstable-ce
	scripts/docker/build.sh demo $(BUILD_DATE) /unstable
	scripts/docker/push.sh demo $(BUILD_DATE)
docker-demo-local:
	scripts/docker/build.sh photoprism
	scripts/docker/build.sh demo $(BUILD_DATE) /debian
	scripts/docker/push.sh demo $(BUILD_DATE)
docker-dummy-webdav:
	docker pull --platform=amd64 golang:1
	docker pull --platform=arm64 golang:1
	scripts/docker/buildx-multi.sh dummy-webdav linux/amd64,linux/arm64 $(BUILD_DATE)
docker-dummy-oidc:
	docker pull --platform=amd64 golang:1
	docker pull --platform=arm64 golang:1
	scripts/docker/buildx-multi.sh dummy-oidc linux/amd64,linux/arm64 $(BUILD_DATE)
packer-digitalocean:
	$(info Building DigitalOcean marketplace image...)
	(cd ./setup/cloud/digitalocean && packer init digitalocean.pkr.hcl && packer build digitalocean.pkr.hcl)
lint: lint-js lint-go lint-sh check-api-request-limits check-api-failure-codes check-audit-events check-libheif-install check-cuda-install check-buildignore check-make-help check-migrations check-scripts-copy-mode check-sql-dumps
lint-js:
	$(info Linting JS code...)
	$(MAKE) -C frontend lint
lint-go:
	$(info Linting Go code...)
	golangci-lint run --issues-exit-code 0 ./pkg/... ./internal/... ./.../internal/...
lint-sh:
	$(info Checking the shell scripts that ship in the container images and the test scripts...)
	shellcheck scripts/dist/*.sh scripts/dist/services/*/finish scripts/test/*.sh scripts/git-checkout.sh
check-api-request-limits:
	$(info Checking API request-body limits...)
	bash ./scripts/lint/check-api-request-limits.sh
check-api-failure-codes:
	$(info Checking the 413 responses documented by API handlers...)
	go run ./scripts/tools/check-api-failure-codes
check-audit-events:
	$(info Checking how event calls build their messages...)
	go run ./scripts/tools/check-audit-events
check-libheif-install:
	$(info Checking how the libheif installer selects a packaging path...)
	bash ./scripts/lint/check-libheif-install.sh
check-cuda-install:
	$(info Checking CUDA installation and recovery...)
	python3 ./scripts/lint/check-cuda-install.py
check-migrations:
	$(info Checking that the generated migration files match their SQL sources...)
	go test ./internal/entity/migrate -run '^TestGeneratedDialects$$' -count=1
check-make-help:
	$(info Checking that "make help" only advertises existing targets...)
	bash ./scripts/lint/check-make-help.sh
check-buildignore:
	$(info Checking that packages bundle exactly the listed models...)
	bash ./scripts/lint/check-buildignore.sh assets/.buildignore scripts/dist/download-models.sh $(BUNDLED_MODELS)
check-scripts-copy-mode:
	$(info Checking that the dist scripts are copied with an explicit owner and mode...)
	bash ./scripts/lint/check-scripts-copy-mode.sh
check-sql-dumps:
	$(info Checking that SQL dumps and database files are only in the expected directories...)
	python3 ./scripts/lint/check-sql-dumps.py
fmt-js:
	(cd frontend &&	npm run fmt)
fmt-go:
	go fmt ./pkg/... ./internal/... ./cmd/... ./.../internal/...
	gofmt -w -s pkg internal cmd
	goimports -w -local "github.com/photoprism" pkg internal cmd
fmt-swag: swag-fmt
tidy:
	go mod tidy
users:
	./photoprism users add -p photoprism -r admin -s -a test:true -n "Alice Austen" superadmin
	./photoprism users ls
ldap: dummy-ldap dummy-lldap
dummy-ldap:
	$(info Restarting dummy-ldap service...)
	$(DOCKER_COMPOSE) stop dummy-ldap
	$(DOCKER_COMPOSE) up -d -V --force-recreate dummy-ldap
dummy-lldap:
	$(info Restarting dummy-lldap service...)
	$(DOCKER_COMPOSE) stop dummy-lldap
	$(DOCKER_COMPOSE) up -d -V --force-recreate dummy-lldap

# ToDo: Remove test-validate and it's children run-test-validate* before 5794 is taken out of draft
test-validate:
	+@bash scripts/test/time.sh $@ $(MAKE) -j1 dep-models run-test-validate-setup run-test-validate; STATUS=$$?; \
	$(MAKE) run-test-validate-cleanup; \
	exit $$STATUS
run-test-validate-setup:
	$(info Preparing tests by adding call to ValidateFixtures)
	@(cd internal/api  && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/commands  && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/entity/query &&  find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/entity/search && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/entity  && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/photoprism && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/photoprism/backup && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
	@(cd internal/photoprism/batch && find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +)
#	@goimports -w -local "github.com/photoprism" internal
run-test-validate:
	$(info Running selected tests with faulty cleanup detection...)
# Use -failfast as once an error is found, every test after that will fail with the same error.
	PHOTOPRISM_TEST_CLEANUP=fail $(GOTEST) -failfast -parallel 1 -count 3 -shuffle on -cpu 1 -tags="$(GOTEST_TAGS)" -timeout 40m ./internal/api ./internal/commands ./internal/entity ./internal/entity/query ./internal/entity/search ./internal/photoprism ./internal/photoprism/batch ./internal/photoprism/backup
run-test-validate-cleanup:
	$(info Cleaning tests by removing call to ValidateFixtures)
	@(cd internal && find . -type f -name "*test.go" -exec perl -0777 -i -pe 's/\n\WtestValidateFixturesAndFiles\(t\)\n/\n/gs' {} +)
#	@goimports -w -local "github.com/photoprism" internal

# Declare all targets as "PHONY", see https://www.gnu.org/software/make/manual/html_node/Phony-Targets.html.
MAKEFLAGS += --always-make
