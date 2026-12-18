MODULE      := github.com/FIWARE/data-space-connector/config-tool
BINARY      := dsc-config
BIN_DIR     := bin
TAG_PREFIX  := config-tool/
VERSION     ?= $(patsubst $(TAG_PREFIX)%,%,$(shell git describe --tags --match '$(TAG_PREFIX)v*' 2>/dev/null || echo dev))
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS     := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT)
# A file list, not directories: gofmt recurses into ui/node_modules and ignores go.mod's ignore.
# wildcard drops tracked files deleted from the working tree, which gofmt would fail on.
GO_FILES     = $(wildcard $(shell git ls-files --cached --others --exclude-standard '*.go'))

UI_DIR       := ui
# npm ci writes this file, so make reinstalls only when the lockfile changes.
UI_DEPS      := $(UI_DIR)/node_modules/.package-lock.json
# Release targets: pure Go, so one job cross-compiles them all (ADR 0021).
CROSS_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64
# The native window needs the OS webview SDK, and CGO except on Windows (go-webview2 is pure Go);
# desktop,production are Wails' own tags.
WINDOW_TAGS_BASE := wails,desktop,production
HOST_GOOS    := $(shell go env GOOS)
WINDOW_TAGS  := $(WINDOW_TAGS_BASE)
WINDOW_CGO   := 1
ifeq ($(HOST_GOOS),linux)
WINDOW_TAGS  := $(WINDOW_TAGS_BASE),webkit2_41
endif
ifeq ($(HOST_GOOS),windows)
WINDOW_CGO   := 0
endif
EXE          := $(if $(filter windows,$(HOST_GOOS)),.exe,)
# go:embed cannot reach above the module, so the trial carries copies of these (ADR 0026).
TRIAL_RELEASES := trust-anchor provider consumer
# <bundle version>:<chart> pairs; each bundle validates against a copy of its chart at HEAD, not of that chart version (ADR 0047).
CHART_COPIES := 10.16.0:data-space-connector 1.3.6:trust-anchor
# The files chart-sync copies when the chart has them; trust-anchor ships no schema. Chart.yaml lets ReadChartKeys read a copy.
CHART_FILES  := values.schema.json values.yaml Chart.yaml

.PHONY: ui build build-window cross test lint trial-sync chart-sync

$(UI_DEPS): $(UI_DIR)/package-lock.json
	cd $(UI_DIR) && npm ci

ui: $(UI_DEPS)
	cd $(UI_DIR) && npm run build

build: ui
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/$(BINARY)$(EXE) ./cmd/dsc-config

build-window: ui
	CGO_ENABLED=$(WINDOW_CGO) go build -trimpath -tags '$(WINDOW_TAGS)' -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/$(BINARY)-window$(EXE) ./cmd/dsc-config

cross: ui
	@set -e; for target in $(CROSS_TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; ext=; [ "$$os" = windows ] && ext=.exe; \
		echo "build $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags '$(LDFLAGS)' \
			-o $(BIN_DIR)/$(BINARY)-$$os-$$arch$$ext ./cmd/dsc-config; \
	done

test: $(UI_DEPS)
	go test ./...
	cd $(UI_DIR) && npm test

lint:
	go vet ./...
	$(if $(GO_FILES),,@echo "warning: git listed no Go files; gofmt check skipped" >&2)
	@unformatted="$$($(if $(GO_FILES),gofmt -l $(GO_FILES)))"; \
	if [ -n "$$unformatted" ]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi

trial-sync:
	@for release in $(TRIAL_RELEASES); do cp ../k3s/$$release.yaml trial/values/$$release.yaml || exit 1; done

# VERSION names the chart the copies came from; the directory name stays the bundle version.
chart-sync:
	@set -e; for pair in $(CHART_COPIES); do \
		bundle=$${pair%%:*}; chart=../charts/$${pair#*:}; dir=model/$$bundle/chart; \
		mkdir -p $$dir; \
		for f in $(CHART_FILES); do if [ -f $$chart/$$f ]; then cp $$chart/$$f $$dir/$$f; else rm -f $$dir/$$f; fi; done; \
		sed -n 's/^version:[[:space:]]*//p' $$chart/Chart.yaml > $$dir/VERSION; \
	done
