# gonn build and test targets. Run `make help` for the list.
#
# The Go build uses the vendor tree and no cgo. The web apps in web/peers,
# web/readers and web/admin are built with npm; their output in web/dist is committed and
# embedded, so `make build` works without npm. Run `make web` after changing
# one.

GO        ?= go
GOFLAGS   ?= -mod=vendor
BINARY    ?= gonn
MAIN      := ./cmd/gonn
TESTS     := ./tests
# gonn version prints VERSION; a build without it says devel. Releases are the
# tags vMAJOR.MINOR.PATCH, so other tags do not count; tr keeps a strange one
# out of the shell. A build outside the repository gets COMMIT too; Go records
# the commit itself otherwise.
VERSION   ?= $(shell git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null | tr -cd 'A-Za-z0-9.+_-')
COMMIT    ?=
LDFLAGS   := -X main.version=$(VERSION) $(if $(COMMIT),-X 'main.commit=$(COMMIT)')
export CGO_ENABLED = 0

# Load test settings; override on the command line, e.g. make load ARTICLES=50000.
ARTICLES  ?= 20000
CONNS     ?= 4
# Optional: RANDOM_IDS=1 for random Message-IDs, GROUPS=n for n groups with
# uneven traffic, PREFILL=dir for a copy of a site made by `make prefill`.
# UNKNOWN=1 makes them groups that the site does not carry (load only).
# JUNK=1 switches the group junk on, as UNKNOWN=1 does.
# TRIES=1 tries a rule of the spam filter meanwhile, and ADMINS=n has n overviews of the
# web admin interface open (load only).
LOADENV    = GONN_LOAD_ARTICLES=$(ARTICLES) GONN_LOAD_CONNS=$(CONNS) \
	$(if $(RANDOM_IDS),GONN_LOAD_RANDOM_IDS=$(RANDOM_IDS)) \
	$(if $(GROUPS),GONN_LOAD_GROUPS=$(GROUPS)) \
	$(if $(UNKNOWN),GONN_LOAD_UNKNOWN=$(UNKNOWN)) \
	$(if $(JUNK),GONN_LOAD_JUNK=$(JUNK)) \
	$(if $(TRIES),GONN_LOAD_TRIES=$(TRIES)) \
	$(if $(ADMINS),GONN_LOAD_ADMINS=$(ADMINS)) \
	$(if $(TEXT),GONN_LOAD_TEXT=$(TEXT)) \
	$(if $(RULES),GONN_LOAD_RULES=$(RULES)) \
	$(if $(PREFILL),GONN_LOAD_PREFILL="$(abspath $(PREFILL))")
# READERS=n for n people who read the web newsreader meanwhile, GREEDY=n for n
# users who ask for AT_ONCE large menus at once without a pause.
LOADWEB    = $(if $(READERS),GONN_LOAD_READERS=$(READERS)) \
	$(if $(GREEDY),GONN_LOAD_GREEDY=$(GREEDY)) \
	$(if $(AT_ONCE),GONN_LOAD_AT_ONCE=$(AT_ONCE))
# For reader-load: the number of rounds, and what to measure. A round of all
# three takes about five minutes.
RUNS      ?= 3
KINDS     ?= ingest relay limits
# For menu-load: the articles of the group, articles of other groups that
# arrive with each of them, and how often each case is measured.
MENU_ARTICLES ?= 100000
OTHERS    ?= 4
ROUNDS    ?= 10
# History entries that `make prefill` writes.
ENTRIES   ?= 10000000

.PHONY: all help build image image-test web web-test control-keys test test-internal test-daemon test-race mutate load relay-load reader-load menu-load prefill vet fmt fmt-check check vulncheck clean

all: check build ## Format check, vet, test and build

help: ## List the targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-14s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build ./gonn
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BINARY) $(MAIN)

# The image's build has no repository, so it gets the commit that `make build`
# would record, with Go's mark for a tree with changes.
IMAGE     ?= localhost/gonn:latest
IMAGE_COMMIT = $(or $(COMMIT),$(shell commit=$$(git rev-parse HEAD 2>/dev/null) && \
	if [ -n "$$(git status --porcelain)" ]; then echo "$$commit (modified)"; else echo "$$commit"; fi))

image: ## Build the container image with Podman (IMAGE; PLATFORM=linux/amd64 or linux/arm64, this machine's by default)
	podman build $(if $(PLATFORM),--platform $(PLATFORM)) \
		$(if $(VERSION),--build-arg VERSION="$(VERSION)") \
		$(if $(IMAGE_COMMIT),--build-arg COMMIT="$(IMAGE_COMMIT)") \
		--tag $(IMAGE) .

image-test: ## Run a site from the container image in Podman (IMAGE; TMPDIR needs a little over 1.3 GiB)
	GONN_TEST_IMAGE=$(IMAGE) $(GO) test $(GOFLAGS) -count=1 -run 'TestImage$$' -v $(TESTS)

web: ## Rebuild the embedded web apps in web/dist
	cd web && npm ci && npm run build

web-test: ## Run the web apps' tests
	cd web && npm ci && npm test

# A step of making a release (chapter 16 of the handbook). It needs the network
# and changes files, so nothing else runs it: a build has the keys of its commit.
control-keys: ## Download the keys that come with gonn into internal/controlkeys/keys (needs network)
	$(GO) run $(GOFLAGS) ./tests/controlkeys

# The fault hooks of the daemon tests compile only with this tag. The daemon
# tests build their own gonnfaults binary; the hooks' package tests and vet
# need the tag here.
FAULTS    := -tags gonnfaults

# The tests and the daemons they build run without syncing to disk, through
# the tag gonnnosync (internal/disksync): otherwise they spend most of their
# time queuing for the disk. SYNC=1 syncs as a release build does. The race
# run and the load tests always sync, and `make test` runs the packages that
# do the syncing a second time with it.
SYNC      ?= 0
NOSYNC    := $(if $(filter 1,$(SYNC)),,gonnnosync)
TESTTAGS  := -tags "$(NOSYNC)"
SYNCED    := ./internal/disksync ./internal/pebblefs ./internal/peerqueue ./internal/spool ./internal/walsync

# The daemon tests run in parallel. On the 18-core M5 Max 18 at a time was
# fastest with syncs, and 54 or more made the daemons' control commands time
# out. Override with PARALLEL=n.
PARALLEL  ?= 18

test: ## Run all Go tests (about 25 s on an Apple M5 Max, 18 cores); SYNC=1 syncs to disk
	$(GO) test $(GOFLAGS) $(TESTTAGS) -parallel $(PARALLEL) ./...
	$(GO) test $(GOFLAGS) $(FAULTS) ./internal/faults
	$(GO) test $(GOFLAGS) $(SYNCED)

test-internal: ## Run only the internal package tests (fast)
	$(GO) test $(GOFLAGS) $(TESTTAGS) ./internal/...
	$(GO) test $(GOFLAGS) $(FAULTS) ./internal/faults
	$(GO) test $(GOFLAGS) $(SYNCED)

test-daemon: ## Run only the tests in tests/, which build and run the binary (about 20 s on an Apple M5 Max)
	$(GO) test $(GOFLAGS) $(TESTTAGS) -parallel $(PARALLEL) $(TESTS)/...

# Go's race detector needs cgo on Linux (not on macOS), so the race run
# enables it there and needs a C compiler. Builds stay CGO_ENABLED=0. The
# detector makes password checks slow, so the tests that wait for a daemon run
# by themselves.
RACE_CGO  := $(if $(filter Linux,$(shell uname -s)),1,0)

test-race: ## Run all tests with the race detector, daemons race-built too (about 12 minutes on an Apple M5 Max)
	CGO_ENABLED=$(RACE_CGO) $(GO) test $(GOFLAGS) -race -parallel $(PARALLEL) -timeout 60m ./cmd/... ./docs/... ./internal/... ./web/...
	CGO_ENABLED=$(RACE_CGO) GONN_TEST_DAEMON_RACE=1 $(GO) test $(GOFLAGS) -race -parallel $(PARALLEL) -timeout 60m $(TESTS)/...
	CGO_ENABLED=$(RACE_CGO) $(GO) test $(GOFLAGS) -race $(FAULTS) ./internal/faults

# Mutation testing changes the code in many small ways, one at a time, and runs
# the tests of the package against each change. A change that lives is one that
# no test of the package notices. The changed files are written below TMPDIR
# and laid over the module, so nothing in the repository changes. By hand only,
# and without a lowest score: some changes that live make no difference.
#
# gremlins tries one change at a time if the tests write into the module. A
# TMPDIR inside the module looks like that, unless it is in a folder that
# gremlins leaves out, such as .idea.
GREMLINS  := github.com/go-gremlins/gremlins/cmd/gremlins@v0.10.2
WORKERS   ?= 4
LIMIT     ?= 20m

mutate: ## Find changes to a package's code that its tests miss (PKG=./internal/article; WORKERS, LIMIT; needs gremlins)
	@test -n "$(PKG)" || { echo "Name a package: make mutate PKG=./internal/article" >&2; exit 2; }
	@own=; PATH="$$PATH:$$($(GO) env GOPATH)/bin"; \
	command -v gremlins >/dev/null || { echo "gremlins is missing. Install it with: go install $(GREMLINS)" >&2; exit 1; }; \
	command -v timeout >/dev/null || { echo "timeout is missing. It is part of the GNU coreutils." >&2; exit 1; }; \
	case "$$TMPDIR" in "$(CURDIR)"/*) \
		own="$$TMPDIR/.idea"; mkdir -p "$$own" && export TMPDIR="$$own" || exit 1;; esac; \
	GOFLAGS="$(GOFLAGS)" timeout --foreground -k 30 $(LIMIT) gremlins unleash --tags "$(NOSYNC)" \
		--workers $(WORKERS) --test-cpu 2 --test-map-workers $(WORKERS) \
		--timeout-min 10s --timeout-max 60s --output-statuses lctve $(PKG); \
	status=$$?; \
	if [ -n "$$own" ]; then rmdir "$$own" 2>/dev/null; fi; \
	if [ $$status -eq 124 ]; then echo "Stopped after $(LIMIT): not every change was tried. LIMIT=1h gives more time." >&2; fi; \
	exit $$status

load: ## Measure transit ingest in articles/s (ARTICLES, CONNS, RANDOM_IDS, GROUPS, UNKNOWN, JUNK, TRIES, ADMINS, TEXT, RULES, PREFILL, READERS, GREEDY, AT_ONCE)
	$(LOADENV) $(LOADWEB) $(GO) test $(GOFLAGS) -count=1 -run 'TestTransitLoad$$' -v $(TESTS)

relay-load: ## Measure relaying between two daemons in articles/s (ARTICLES, CONNS, RANDOM_IDS, GROUPS, JUNK, TEXT, RULES, PREFILL, READERS, GREEDY, AT_ONCE)
	$(LOADENV) $(LOADWEB) $(GO) test $(GOFLAGS) -count=1 -run 'TestRelayLoad$$' -v $(TESTS)

reader-load: ARTICLES = 400000
reader-load: GROUPS = 500
reader-load: RANDOM_IDS = 1
reader-load: ## Compare both loads with and without web readers, and at the limits of the web interface (RUNS, KINDS, READERS, and those of load)
	$(LOADENV) $(LOADWEB) GONN_LOAD_RUNS=$(RUNS) GONN_LOAD_KINDS="$(KINDS)" \
		$(GO) test $(GOFLAGS) -count=1 -timeout 60m -run 'TestReaderLoad$$' -v $(TESTS)

menu-load: ## Measure the web newsreader's menu (MENU_ARTICLES, OTHERS, ROUNDS, PREFILL; up to 10 minutes and 4 GB of disk space)
	GONN_MENU_ARTICLES=$(MENU_ARTICLES) GONN_MENU_OTHERS=$(OTHERS) GONN_MENU_ROUNDS=$(ROUNDS) $(LOADENV) \
		$(GO) test $(GOFLAGS) -count=1 -timeout 30m -run 'TestMenuLoad$$' -v $(TESTS)

prefill: build ## Make a site with a large history for the load tests in PREFILL=dir (ENTRIES; 10 million take about 40 seconds and 0.8 GB of memory)
	$(GO) run $(GOFLAGS) ./tests/prefill -gonn ./$(BINARY) -site "$(PREFILL)" -entries $(ENTRIES)

vet: ## Run go vet, also on the gonnfaults and gonnnosync builds
	$(GO) vet $(GOFLAGS) ./...
	$(GO) vet $(GOFLAGS) -tags gonnfaults,gonnnosync ./...

fmt: ## Format the Go sources
	gofmt -w cmd docs internal tests web

fmt-check: ## Fail if any Go source needs formatting
	@out=$$(gofmt -l cmd docs internal tests web); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

check: fmt-check vet test ## Everything to run before a merge

# govulncheck runs as a module at a fixed version, and `go run pkg@version`
# refuses -mod=vendor, so GOFLAGS is cleared for it. The scan still loads
# gonn's packages from vendor/, Go's default when vendor/modules.txt is there.
# It scans the default build, as shipped; the gonnfaults tag only adds test
# hooks. It needs network access to vuln.go.dev, so it is not part of check.
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.1.4

vulncheck: ## Check dependencies and Go against vuln.go.dev (needs network)
	GOFLAGS= $(GO) run $(GOVULNCHECK) ./...

clean: ## Remove the binary and test output
	rm -f $(BINARY) coverage.out coverage.html
