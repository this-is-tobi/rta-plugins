# How the first-party rta plugins are built, checked and released.
#
# `make help` lists every target with its description. The listing is read out
# of this file, so it cannot drift from what is actually here.
#
# **Every directory under plugins/ holding a go.mod is a plugin**, and every
# plugin is a separate module pinned to a released rta in its own go.mod — it
# consumes the SDK exactly as a stranger's plugin would and cannot reach into
# rta's internals. There is no root module, so `go test ./...` from here
# compiles nothing; every target below walks the modules one at a time, and
# the list is read from the tree rather than kept by hand: a hand-maintained
# one once enumerated ten modules while eleven were in the tree, and the
# newest was the one nothing checked.
#
# Each folder its purpose: plugins/ holds the modules, index/ holds the
# manifests the release pipeline generated from their released binaries —
# what rta reads when this repository is attached with
# `rta plugin index add official`. Nothing under index/ is written by hand.

.DEFAULT_GOAL := help

# ---------------------------------------------------------------------------
# Knobs
# ---------------------------------------------------------------------------

# Where `install` puts binaries: the same place `go install` uses, so a plugin
# lands beside the rta that has to find it on $PATH.
BINDIR ?= $(shell go env GOBIN)
ifeq ($(BINDIR),)
BINDIR := $(shell go env GOPATH)/bin
endif

# Local build output, and where `release` writes a plugin's archives.
#
# BINDIR and BUILDDIR may be relative to this directory or absolute. A build
# runs from inside its module, so the output path is made absolute before it
# gets there. Spelled from the module as ../../$(BUILDDIR), as it was, an
# absolute BUILDDIR landed the binary in a copy of that path under this
# directory, and docs, docs-drift and index went looking for it where it was
# not; a relative BINDIR, spelled as given, landed it inside the module.
BUILDDIR ?= bin
DISTDIR  ?= dist

# Where `index` writes a locally attachable index. Under dist/ because it is
# release output: its manifests state a checksum per artifact, so a committed
# copy would be claims that stopped being true at the next build.
INDEXDIR ?= $(DISTDIR)/index

# Where a manifest points a reader, and where a release's archives are served
# from. The download path is what GitHub emits for a tag containing slashes:
# the tag is percent-encoded once, `plugins%2Fpg%2Fv0.1.0`.
INDEX_HOMEPAGE ?= https://github.com/this-is-tobi/rta-plugins
RELEASE_URL    ?= https://github.com/this-is-tobi/rta-plugins/releases/download

# The platform whose binaries this machine can *run*. Reading a plugin's
# declaration means running it, so `index` describes this platform only and
# `index-release` extracts this platform's binary out of a release to read it.
HOST_OS       := $(shell go env GOOS)
HOST_ARCH     := $(shell go env GOARCH)
HOST_PLATFORM := $(HOST_OS)/$(HOST_ARCH)

# Every target a release ships. One archive per plugin per target, built by
# `release` and compiled to /dev/null by `cross`.
RELEASE_TARGETS := darwin/arm64 darwin/amd64 linux/arm64 linux/amd64

# A git identity for the generated local index, which is a real repository
# because attaching one is a clone.
GIT_AS_RTA := -c user.email=rta@localhost -c user.name=rta -c commit.gpgsign=false

# The rta that `trust`, `index` and `index-release` call. `RTA=/path/to/rta`
# uses a specific build.
RTA ?= rta

# The rta checkout `dev` points the workspace at, and the ref `canary` clones.
RTA_DIR ?= ../rta
RTA_REF ?= main

# VERSION is what a build stamps into `var version` — empty means "read it
# off the plugin's own tag": `git describe --match 'plugins/<name>/v*'` less
# the prefix, or `dev` when no tag is in reach. `release` requires it
# explicitly, because a release is a fact somebody decided rather than one
# inferred from whatever tag happens to be nearest.
VERSION ?=

# $(call stamp,<name>) leaves the version to stamp in $$v.
stamp = v="$(VERSION)"; \
	if [ -z "$$v" ]; then v=$$(git describe --tags --match 'plugins/$(1)/v*' --dirty 2>/dev/null | sed 's|^plugins/$(1)/v||'); fi; \
	[ -n "$$v" ] || v=dev

# Release flags on the ordinary build: -s -w drop what nobody reads from a
# CLI binary, -trimpath keeps the build machine's layout out of the artifact.
# The tag is for etcd, whose client speaks gRPC: it leaves out grpc's pages on its
# own requests, which a plugin never serves and which bring html/template and an
# HTTP server's debug pages along, a quarter of that plugin.
BUILD_TAGS := grpcnotrace
GOBUILD = go build -trimpath -tags $(BUILD_TAGS) -ldflags "-s -w -X main.version=$$v"

# Deterministic archives where the tools allow it. GNU tar (every Linux
# runner, so every release) takes an explicit member order, mtime and owner;
# bsdtar on macOS takes owner only, so a local `release` is a rehearsal whose
# bytes differ from CI's — the checksums still describe what was built.
TAR_IS_GNU := $(shell tar --version 2>/dev/null | grep -q GNU && echo yes)
ifeq ($(TAR_IS_GNU),yes)
TAR = tar --sort=name --mtime=@$$epoch --owner=0 --group=0 --numeric-owner
else
TAR = tar --uid 0 --gid 0 --numeric-owner
endif

SHA256 := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo "shasum -a 256")

# Colours, unless the caller said not to.
ifdef NO_COLOR
CYAN  :=
BOLD  :=
RESET :=
else
CYAN  := \033[36m
BOLD  := \033[1m
RESET := \033[0m
endif

# ---------------------------------------------------------------------------
# The plugin modules, discovered rather than listed
# ---------------------------------------------------------------------------

ALL_PLUGINS := $(sort $(notdir $(patsubst %/go.mod,%,$(wildcard plugins/*/go.mod))))

# PLUGIN=<name> narrows every per-plugin target to one module, and
# PLUGINS="<name> <name>" to several: CI hands a pull request's modules over
# that way, so a change under plugins/s3/ checks s3 and not eleven modules
# main already passed. Both are validated, not filtered: a typo matching
# nothing would build nothing and exit 0.
#
# PLUGIN is one word, and that word a module. Matching was once enough on its
# own, and `filter` matches word by word, so `PLUGIN="pg README.md"` passed on
# pg alone and `release` then ran `rm -rf dist/pg README.md`. The module names
# are the patterns and the caller's words the text, not the other way round:
# `filter` reads a `%` in a pattern as a wildcard, and `PLUGIN=%` would have
# matched them all.
#
# PLUGINS counts as given whenever it is defined, empty included, and an empty
# one is refused rather than read as every module or as none. A caller that
# computed an empty list has either a bug or nothing to check, and make cannot
# tell which: every module would hide the bug behind a longer run, and none
# is the exit 0 above. CI decides for itself, and skips the gates.
#
# Neither changes ALL_PLUGINS, the modules in the tree. The rules below are
# built from it, so `make check-pg` is a target whatever PLUGINS names, and the
# guards that read every module read every one. PLUGINS was the tree's own
# list before it was a knob, and a command line overriding it narrowed by
# taking every other module's rules away.
ifdef PLUGIN
ifneq ($(origin PLUGINS),undefined)
$(error PLUGIN and PLUGINS both narrow the modules; give one)
endif
ifneq ($(words $(PLUGIN)),1)
$(error PLUGIN names one plugin, and '$(PLUGIN)' is not one word. Several go in PLUGINS)
endif
ifeq ($(filter $(ALL_PLUGINS),$(PLUGIN)),)
$(error no plugin named '$(PLUGIN)'. Have: $(ALL_PLUGINS))
endif
PLUGIN_LIST := $(PLUGIN)
else ifneq ($(origin PLUGINS),undefined)
ifeq ($(strip $(PLUGINS)),)
$(error PLUGINS names no plugin; leave it out for every one. Have: $(ALL_PLUGINS))
endif
ifneq ($(filter-out $(ALL_PLUGINS),$(PLUGINS)),)
$(error no plugin named $(foreach p,$(filter-out $(ALL_PLUGINS),$(PLUGINS)),'$(p)'). Have: $(ALL_PLUGINS))
endif
PLUGIN_LIST := $(sort $(PLUGINS))
else
PLUGIN_LIST := $(ALL_PLUGINS)
endif

# Static pattern rules over the module names, so the aggregate and the
# single-module form are one code path. Static rather than implicit on
# purpose: make skips implicit-rule search for a .PHONY target, and the
# ordinary `check-%:` form silently matched nothing.
CHECK_PLUGINS    := $(ALL_PLUGINS:%=check-%)
COMPILE_PLUGINS  := $(ALL_PLUGINS:%=compile-%)
LINT_PLUGINS     := $(ALL_PLUGINS:%=lint-%)
BUILD_PLUGINS    := $(ALL_PLUGINS:%=build-%)
INSTALL_PLUGINS  := $(ALL_PLUGINS:%=install-%)
TIDY_PLUGINS     := $(ALL_PLUGINS:%=tidy-%)
DOWNLOAD_PLUGINS := $(ALL_PLUGINS:%=download-%)

# And over the release targets, darwin/arm64 as cross-darwin-arm64.
CROSS_TARGETS := $(subst /,-,$(RELEASE_TARGETS:%=cross-%))

# The linter, pinned at the version rta gates on, so a finding here is a
# finding there and neither is a surprise about the tool's version. Installed
# under .tools on first use rather than run through `go run`, matching rta's
# own Makefile; override GOLANGCI with a path to use another build.
# renovate: datasource=go depName=github.com/golangci/golangci-lint/v2
GOLANGCI_VERSION := v2.16.0
TOOLS := $(CURDIR)/.tools
GOLANGCI ?= $(TOOLS)/golangci-lint-$(GOLANGCI_VERSION)

.PHONY: help setup tidy fmt fmt-check build install trust check compile lint linter cross \
	name-check replace-check version-check docs-check docs docs-drift bump-rta compiled bump-siblings index release release-plan index-release \
	dev dev-off canary ci list clean \
	$(CHECK_PLUGINS) $(COMPILE_PLUGINS) $(LINT_PLUGINS) $(BUILD_PLUGINS) $(INSTALL_PLUGINS) $(TIDY_PLUGINS) \
	$(DOWNLOAD_PLUGINS) $(CROSS_TARGETS)

##@ General

help: ## Print this help
	@awk 'BEGIN {FS = ":.*##"} \
		/^##@/ { printf "\n$(BOLD)%s$(RESET)\n", substr($$0, 5); next } \
		/^[a-zA-Z0-9_-]+:.*##/ { printf "  $(CYAN)%-16s$(RESET) %s\n", $$1, $$2 }' \
		$(MAKEFILE_LIST)
	@printf "\n$(BOLD)Notes$(RESET)\n"
	@printf "  Narrow any plugin target to one module:  $(CYAN)make check PLUGIN=pg$(RESET)\n"
	@printf "  Or to several:                           $(CYAN)make check PLUGINS=\"pg s3\"$(RESET)\n"
	@printf "  Or address it directly:                  $(CYAN)make build-pg$(RESET)\n"
	@printf "  Installed here:                          %s\n" "$(BINDIR)"
	@printf "  Plugins in the tree:                     %s\n\n" "$(ALL_PLUGINS)"

##@ Setup

setup: $(PLUGIN_LIST:%=download-%) ## Fetch every module's dependencies — the one command after cloning
	@printf "\nReady. $(CYAN)make build$(RESET) for ./bin, $(CYAN)make help$(RESET) for everything else.\n"

$(DOWNLOAD_PLUGINS): download-%:
	@echo "==> plugins/$* (download)"
	@cd plugins/$* && go mod download

tidy: $(PLUGIN_LIST:%=tidy-%) ## Tidy every module's go.mod and go.sum

$(TIDY_PLUGINS): tidy-%:
	@echo "==> plugins/$* (tidy)"
	@cd plugins/$* && go mod tidy

fmt: ## Format every Go file
	@for p in $(PLUGIN_LIST); do gofmt -w plugins/$$p; done

fmt-check: ## Fail if anything is unformatted — `make fmt` fixes it
	@out=$$(for p in $(PLUGIN_LIST); do gofmt -l plugins/$$p; done); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out" | sed 's/^/  /'; exit 1; fi

##@ Build

build: $(PLUGIN_LIST:%=build-%) ## Build every plugin binary into ./bin

$(BUILD_PLUGINS): build-%: name-check
	@mkdir -p $(BUILDDIR)
	@$(call stamp,$*); echo "==> $(BUILDDIR)/rta-plugin-$* ($$v)"; \
	cd plugins/$* && $(GOBUILD) -o "$(abspath $(BUILDDIR))/rta-plugin-$*" .

install: $(PLUGIN_LIST:%=install-%) ## Install every plugin binary beside rta
ifeq ($(filter trust,$(MAKECMDGOALS)),)
	@echo
	@echo "Installed, and not yet allowed to run."
	@echo
	@echo "rta finds anything named rta-plugin-* on your PATH and loads it by"
	@echo "executing it, so discovery and approval are separate acts:"
	@echo
	@echo "    rta plugin trust           # what was found and not run"
	@echo "    rta plugin trust <name>    # approve that artifact"
	@echo "    make trust                 # approve the ones built here, and only those"
	@echo
endif

$(INSTALL_PLUGINS): install-%: name-check
	@mkdir -p "$(BINDIR)"
	@$(call stamp,$*); echo "==> $(BINDIR)/rta-plugin-$* ($$v)"; \
	cd plugins/$* && $(GOBUILD) -o "$(abspath $(BINDIR))/rta-plugin-$*" .

# Only the modules in this tree, never what rta discovered on $PATH — so this
# cannot approve an rta-plugin-* that arrived from somewhere else. Nothing
# depends on this target and nothing acquires it as a side effect: the value
# of trust is that a person decided, and typing this is the decision.
trust: install ## Build, install and approve this repository's plugins
	@command -v $(RTA) >/dev/null || { echo "cannot run '$(RTA)': install rta, or pass RTA=/path/to/rta"; exit 1; }
	@for p in $(PLUGIN_LIST); do $(RTA) plugin trust $$p || exit 1; done

##@ Check

# The modules whose tests take longest, longest first. make starts them in the
# order they are given, so under -j a long one at the end of the alphabet
# began when the others were done and ran alone, the other cores idle.
#
# Only an order, never the list of what is checked: a module not named here
# comes after these, and a name here that is no module is passed over.
SLOW_PLUGINS := kube pdf s3 cnpg vault

# `filter` keeps its text in the order given, so the names are the text here
# and the modules asked for the patterns.
CHECK_ORDER := $(filter $(PLUGIN_LIST),$(SLOW_PLUGINS)) $(filter-out $(SLOW_PLUGINS),$(PLUGIN_LIST))

check: $(CHECK_ORDER:%=check-%) ## Build, vet, test (race, shuffled) and format-check every module

# One config at the repository root, which golangci-lint finds by walking up
# from the module it is pointed at — twelve copies would be twelve things to
# keep in step.
lint: $(PLUGIN_LIST:%=lint-%) ## golangci-lint every module, with .golangci.yml's linters

# Without the flag golangci-lint takes one lock for the whole machine, and a
# second run that waited five seconds for it fails: `make -j3 lint` did, and so
# did a run beside another checkout's. Its cache takes several at once, as go's
# does.
$(LINT_PLUGINS): lint-%: name-check $(GOLANGCI)
	@echo "==> plugins/$*"
	@cd plugins/$* && $(GOLANGCI) run --allow-parallel-runners ./...

linter: $(GOLANGCI) ## Install the linter this repository pins

$(TOOLS)/golangci-lint-%:
	GOBIN=$(TOOLS) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$*
	mv $(TOOLS)/golangci-lint $@

# The first line holds the module's go directive to the pin in mise.toml, and
# through it to every other module's. Go's version is stated in all of them:
# ci.yml sets Go up from plugins/pg/go.mod and cd.yml builds each plugin's
# release archives with that plugin's own go.mod, so a directive left behind
# is a plugin shipped on the older standard library while the checks run on
# the newer. Renovate's "Go toolchain" group moves them together, but only
# because renovate.json tells it to touch a go directive; by default it never
# proposes one, and a Go release once moved mise.toml and nothing else. Any
# change to mise.toml or a go.mod puts the module in scope, so a pull request
# that moves some of them and not all fails in its own checks.
#
# The last line holds every module to the godebug line that keeps macOS's
# own certificate verifier, which rta's go.mod explains. A module without it
# verifies against SSL_CERT_FILE or SSL_CERT_DIR on a Mac with Go's own
# verifier, and nothing says so; `rta plugin new` leaves the line out of the
# go.mod it writes, which outlives the setting. Go 1.31 removes it and
# refuses the line: delete the line from every go.mod, and this test, then.
$(CHECK_PLUGINS): check-%: name-check
	@echo "==> plugins/$*"
	@want=$$(sed -n 's/^go = "\(.*\)"$$/\1/p' mise.toml); have=$$(sed -n 's/^go \(.*\)$$/\1/p' plugins/$*/go.mod); test -n "$$want" && test "$$want" = "$$have" || { echo "plugins/$*/go.mod says go '$$have' and mise.toml pins '$$want': every go directive and the pin name one release, because ci.yml sets Go up from plugins/pg/go.mod and cd.yml builds each plugin with its own go.mod"; exit 1; }
	@cd plugins/$* && go build -o /dev/null . && go vet ./... && go test ./... -count=1 -race -shuffle=on
	@test -z "$$(gofmt -l plugins/$*)" || { echo "gofmt needed in plugins/$*"; exit 1; }
	@grep -qx 'godebug x509sslcertoverrideplatform=0' plugins/$*/go.mod || { echo "plugins/$*/go.mod does not keep macOS's own certificate verifier: add 'godebug x509sslcertoverrideplatform=0' after its go line, as every module has"; exit 1; }

# What `check` compiles, with `true` run in the place of each test binary. The
# cache CI starts from is made with it (warm-cache.yml), so it takes the flags
# of `check`: with others it compiles what nothing asks for.
compile: $(PLUGIN_LIST:%=compile-%) ## Compile what `check` compiles, and run no test

$(COMPILE_PLUGINS): compile-%: name-check
	@echo "==> plugins/$*"
	@cd plugins/$* && go build -o /dev/null . && go vet ./... && go test ./... -race -exec true >/dev/null

cross: $(CROSS_TARGETS) ## Compile every plugin for every release target and discard the output

# A job for each target and not for each plugin, so that -j does no work twice:
# two plugins built for one target at the same time both compile the standard
# library and the SDK for it, and two targets have nothing in common.
$(CROSS_TARGETS): cross-%: name-check
	@t=$(subst -,/,$*); for p in $(PLUGIN_LIST); do \
		echo "==> plugins/$$p ($$t)"; \
		(cd plugins/$$p && CGO_ENABLED=0 GOOS=$${t%/*} GOARCH=$${t#*/} go build -tags $(BUILD_TAGS) -o /dev/null .) || exit 1; \
	done

# A directory name is a plugin namespace and a word make splices into recipe
# lines. Make does not expand `$(...)` inside a value it read from the
# filesystem; it hands the characters to the shell, which performs the
# substitution — a directory named `$(touch${IFS}pwned)/` runs. So the names
# never reach a command line unchecked: `ls -1` is executed by the shell and
# its *output* is the names, which no later expansion touches. A prerequisite
# of every target that splices the list, so make stops before expanding.
#
# The refusal goes to stderr. This is a prerequisite of `list`, whose output
# CI reads as the module names, one per line, and a refusal on stdout was
# read as more of them: "entry", "is", "not" and the rest, each handed on
# as a module to scan.
name-check:
	@bad=$$(ls -1 plugins 2>/dev/null | grep -vE '^[a-z0-9][a-z0-9-]*$$' || true); \
	if [ -n "$$bad" ]; then \
		{ echo "plugins/ entry is not a plugin namespace:"; echo "$$bad" | sed 's/^/  /'; \
		echo "lowercase letters, digits and dashes"; } >&2; exit 1; \
	fi

# Any replace at all, not only an absolute one: every go.mod here pins a
# released rta, and a replace makes that pin a fiction that builds on one
# machine. `make dev` is the edit loop, and it writes go.work, never go.mod.
replace-check: name-check
	@bad=$$(grep -l '^replace ' plugins/*/go.mod 2>/dev/null || true); \
	if [ -n "$$bad" ]; then \
		echo "a replace directive — the pin in go.mod is what CI and releases build against:"; \
		echo "$$bad" | sed 's/^/  /'; echo "use 'make dev RTA_DIR=<rta checkout>' for an edit loop"; exit 1; \
	fi

# No plugin reaches 1.0.0 until the first stable release is decided on
# purpose, across rta and its plugins at once. Pre-1.0, a breaking change
# moves the minor: release-please-config.json says so with
# bump-minor-pre-major, and without it the first `fix(s3)!` proposed s3
# 1.0.0 in a release pull request. This holds both halves: the setting, and
# the manifest a release pull request rewrites, so a version past 0.x fails
# the guards before anybody can merge it, however it got there — a missing
# setting, or a Release-As footer. Lift it here, in the change that decides
# the stable release.
version-check:
	@grep -qE '"bump-minor-pre-major"[[:space:]]*:[[:space:]]*true' release-please-config.json || \
		{ echo "release-please-config.json: bump-minor-pre-major must be true while every plugin is 0.x"; exit 1; }
	@bad=$$(grep -oE '"[^"]+"[[:space:]]*:[[:space:]]*"[1-9][0-9]*\.[0-9]+\.[0-9]+[^"]*"' .release-please-manifest.json || true); \
	if [ -n "$$bad" ]; then \
		echo "a plugin past 0.x in .release-please-manifest.json, before a stable release was decided:"; \
		echo "$$bad" | sed 's/^/  /'; exit 1; \
	fi

# Two things the source has to say about itself.
#
# README's table states how many capabilities each plugin carries, so a
# reader knows what they are opening. Counted from the source: an `ID:
# "pg.dump"` literal is what a capability ID is and what nothing else in
# these files looks like. Seven of eleven counts were stale at once in rta's
# author guide before this check existed there.
#
# And a whole-store backup — `<plugin>.dump` or `<plugin>.snapshot` — has to
# tell the person taking it what it does not carry: a dump that restores only
# with material living outside it is not yet a backup, and the receipt is the
# one moment somebody is looking. rta's recipes chapter plans for the same
# set from its side, by a list kept by hand there; this is the half that can
# read the declaration.
# A plugin's README.md is its declaration rendered, never prose somebody
# keeps in step by hand: `rta plugin doc` runs the binary the way a load does
# and writes the page from what it declares, so the page cannot disagree with
# the plugin beside it. docs-drift is the gate that keeps the committed copy
# honest. It steps aside, loudly, on an rta too old to have the command — the
# alternative is a CI that fails on every machine until rta ships it.
#
# The front README's table says how many capabilities each plugin has, and
# docs-check holds it to these pages, so the count is written with them: a
# bump that brings a plugin a new capability is a pull request nobody wrote,
# and it would fail on that one number.
CAPABILITIES = grep -cE "^\| $$p\.[a-z0-9.]+ +\|" plugins/$$p/README.md
docs: build ## Regenerate every plugin's README.md from its binary's declaration
	@command -v $(RTA) >/dev/null || { echo "cannot run '$(RTA)': install rta, or pass RTA=/path/to/rta"; exit 1; }
	@for p in $(PLUGIN_LIST); do \
		$(RTA) plugin doc $(BUILDDIR)/rta-plugin-$$p > plugins/$$p/README.md || exit 1; \
		sed -E "s/^(\| \[\`$$p\`\].*\| )[0-9]+ \|/\1$$($(CAPABILITIES)) |/" README.md > $(BUILDDIR)/README.md \
			&& cp $(BUILDDIR)/README.md README.md || exit 1; \
		echo "==> plugins/$$p/README.md"; \
	done

# Without the -trimpath of a release. Go compiles a dependency again for each set
# of flags, and `check` and the linter have theirs without it: with it these two
# compiled everything a second time, to ask a binary what it declares.
docs docs-drift: GOBUILD = go build -ldflags "-s -w -X main.version=$$v"

docs-drift: build ## Fail if a plugin's README.md is behind its binary's declaration
	@if ! $(RTA) plugin --help 2>/dev/null | grep -qE '^ +doc '; then \
		echo "docs-drift: '$(RTA) plugin doc' is unavailable, README drift not checked"; exit 0; fi; \
	fail=0; for p in $(PLUGIN_LIST); do \
		$(RTA) plugin doc $(BUILDDIR)/rta-plugin-$$p | diff -q - plugins/$$p/README.md >/dev/null \
			|| { echo "plugins/$$p/README.md is behind its declaration; run 'make docs'"; fail=1; }; \
	done; exit $$fail

# The capabilities are counted off each plugin's README, which is its
# declaration rendered and which docs-drift holds to the binary, rather than
# off `ID: "..."` literals in its source: mysql and mariadb declare theirs in
# plugins/mysql/family, as the engine's namespace joined to a name, and a
# literal count read zero for both. A backup's receipt is looked for in the
# plugin and in the sibling modules its go.mod requires, where its handler may
# live instead.
docs-check: name-check ## Fail if README's counts or a backup's receipt disagree with the declarations
	@fail=0; for p in $(ALL_PLUGINS); do \
		want=$$($(CAPABILITIES)); \
		got=$$(grep -E "^\| \[\`$$p\`\]" README.md | awk -F'|' '{gsub(/ /,"",$$4); print $$4}'); \
		if [ -z "$$got" ]; then echo "README.md never lists $$p"; fail=1; \
		elif [ "$$got" != "$$want" ]; then echo "README.md says $$p has $$got capabilities; it declares $$want"; fail=1; fi; \
		src="plugins/$$p $$(sed -nE 's#^[[:space:]]*(require[[:space:]]+)?github.com/this-is-tobi/rta-plugins/(plugins/[a-z0-9-]+)[[:space:]].*#\2#p' plugins/$$p/go.mod)"; \
		for id in $$(grep -oE "^\| $$p\.(dump|snapshot) " plugins/$$p/README.md | sed -E 's/^\| ([^ ]+) $$/\1/'); do \
			grep -rqs --include='*.go' --exclude='*_test.go' '"does not carry"' $$src || { echo "$$id backs up a whole datastore and its receipt has no 'does not carry' row"; fail=1; }; \
		done; \
	done; exit $$fail

##@ Index

# Every claim in a manifest is checked against the artifact at somebody
# else's install, so none is written by hand: `rta plugin manifest` runs the
# binary the way a load does and writes down what it declares. What comes
# out here is attachable — a real repository whose artifact URLs point at the
# binaries just built — so installing from it performs the same fetch, hash
# and sandboxed declaration check a published index gets.
index: build ## Generate an attachable index from the binaries just built, for this platform
	@command -v $(RTA) >/dev/null || { echo "cannot run '$(RTA)': install rta, or pass RTA=/path/to/rta"; exit 1; }
	@rm -rf $(INDEXDIR); mkdir -p $(INDEXDIR)/index
	@for p in $(PLUGIN_LIST); do \
		$(RTA) plugin manifest $(BUILDDIR)/rta-plugin-$$p --index $(INDEXDIR) \
			--homepage $(INDEX_HOMEPAGE)/tree/main/plugins/$$p \
			--platform $(HOST_PLATFORM)=$(BUILDDIR)/rta-plugin-$$p >/dev/null || exit 1; \
		echo "==> $(INDEXDIR)/index/$$p.yaml"; \
	done
	@git -C $(INDEXDIR) init --quiet
	@git -C $(INDEXDIR) $(GIT_AS_RTA) add .
	@git -C $(INDEXDIR) $(GIT_AS_RTA) commit --quiet -m "local ($(HOST_PLATFORM))"
	@printf "\n$(BOLD)%s$(RESET) holds %s manifests for %s. Attach it:\n\n    rta plugin index add local %s\n\n" \
		"$(INDEXDIR)" "$(words $(PLUGIN_LIST))" "$(HOST_PLATFORM)" "$$(cd $(INDEXDIR) && pwd)"

##@ Release

# What a release builds, as the matrix CD runs on: each plugin with its
# version, its tag and the commit that tag names.
#
# The version is the manifest's, which release-please committed, and not
# release-please's own answer: that answer carries the release notes in the
# same output, and GitHub drops a job output whole when any text in it is
# shaped like a secret. A changelog line showing an address with a password in
# it once left every release of a run without an archive.
#
# The commit is the tag's, so a release built again later is built from what it
# was released as and not from what main has become. It has to be on this
# branch: a tag is easier to move than main, and nothing else in the run would
# notice one that names code main never held.
release-plan: name-check ## Print PLUGINS_RELEASED as the releases to build, in JSON
	@test -n "$(PLUGINS_RELEASED)" || { echo "release-plan needs PLUGINS_RELEASED=\"pg kube\"" >&2; exit 1; }
	@plan='[]'; for p in $(PLUGINS_RELEASED); do \
		version=$$(jq -er --arg path "plugins/$$p" '.[$$path]' .release-please-manifest.json) \
			|| { echo "$$p is not a plugin the release manifest holds" >&2; exit 1; }; \
		tag="plugins/$$p/v$$version"; \
		commit=$$(git rev-parse --verify --quiet "refs/tags/$$tag^{commit}") \
			|| { echo "$$tag is not a tag: $$version of $$p was never released" >&2; exit 1; }; \
		git merge-base --is-ancestor "$$commit" HEAD \
			|| { echo "$$tag names $$commit, which is not on this branch" >&2; exit 1; }; \
		plan=$$(echo "$$plan" | jq -c --arg plugin "$$p" --arg version "$$version" --arg tag "$$tag" --arg commit "$$commit" \
			'. + [{plugin: $$plugin, path: "plugins/\($$plugin)", version: $$version, tag: $$tag, commit: $$commit}] | unique') || exit 1; \
	done; echo "$$plan"

# One plugin, one version, one archive per target — what CD runs per released
# plugin.
#
# The archive holds the binary at its root under the name rta discovers it
# by (`rta-plugin-<name>`), plus LICENSE and NOTICE. A .tar.gz and never a
# zip: rta extracts one member from a gzipped tar and has no zip reader, so a
# zip is an artifact `rta plugin install` cannot open.
release: name-check ## Build every release archive for PLUGIN at VERSION into dist/<PLUGIN>
	@test -n "$(PLUGIN)" || { echo "release needs PLUGIN=<name>"; exit 1; }
	@test -n "$(VERSION)" || { echo "release needs VERSION=<x.y.z>"; exit 1; }
	@rm -rf $(DISTDIR)/$(PLUGIN); mkdir -p $(DISTDIR)/$(PLUGIN); out=$$(cd $(DISTDIR)/$(PLUGIN) && pwd); \
	epoch=$$(git log -1 --format=%ct 2>/dev/null || date +%s); v="$(VERSION)"; \
	for t in $(RELEASE_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; bin=rta-plugin-$(PLUGIN); \
		stage=$$(mktemp -d); \
		(cd plugins/$(PLUGIN) && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GOBUILD) -o "$$stage/$$bin" .) || exit 1; \
		cp LICENSE NOTICE "$$stage/"; \
		archive="$$out/rta-plugin-$(PLUGIN)_$${v}_$${os}_$${arch}.tar.gz"; \
		(cd "$$stage" && $(TAR) -cf - $$bin LICENSE NOTICE | gzip -n > "$$archive") || exit 1; \
		rm -rf "$$stage"; echo "==> $$archive"; \
	done; \
	(cd "$$out" && $(SHA256) *.tar.gz > checksums.txt) && echo "==> $$out/checksums.txt"

# The other half of a release: the manifest, generated from the archives
# `release` built and the URLs the release serves them at. The binary is run
# to read its declaration — this platform's, extracted from its own archive
# — and every other platform is described by the checksums file.
index-release: name-check ## Regenerate index/<name>.yaml for PLUGINS_RELEASED from dist/<name>
	@test -n "$(PLUGINS_RELEASED)" || { echo "index-release needs PLUGINS_RELEASED=\"pg kube\""; exit 1; }
	@command -v $(RTA) >/dev/null || { echo "cannot run '$(RTA)': install rta, or pass RTA=/path/to/rta"; exit 1; }
	@for p in $(PLUGINS_RELEASED); do \
		d=$(DISTDIR)/$$p; \
		host=$$(ls $$d/rta-plugin-$${p}_*_$(HOST_OS)_$(HOST_ARCH).tar.gz 2>/dev/null | head -1); \
		[ -n "$$host" ] || { echo "$$d holds no $(HOST_PLATFORM) archive to read a declaration from"; exit 1; }; \
		version=$$(basename "$$host" | sed -E "s|^rta-plugin-$${p}_(.*)_$(HOST_OS)_$(HOST_ARCH)\.tar\.gz$$|\1|"); \
		stage=$$(mktemp -d); tar -xzf "$$host" -C "$$stage" rta-plugin-$$p || exit 1; \
		flags=""; for t in $(RELEASE_TARGETS); do \
			flags="$$flags --platform $$t=$(RELEASE_URL)/plugins%2F$${p}%2Fv$${version}/rta-plugin-$${p}_$${version}_$${t%/*}_$${t#*/}.tar.gz"; \
		done; \
		$(RTA) plugin manifest "$$stage/rta-plugin-$$p" --checksums "$$d/checksums.txt" \
			--homepage $(INDEX_HOMEPAGE)/tree/main/plugins/$$p --index . $$flags >/dev/null || exit 1; \
		rm -rf "$$stage"; echo "==> index/$$p.yaml ($$version)"; \
	done

##@ SDK development

# The edit loop against an unreleased rta. go.work is never committed (see
# .gitignore): every go.mod keeps pinning a released rta, which is what CI
# and releases build, while this machine builds against the checkout.
dev: ## Point a workspace at RTA_DIR (default ../rta) for an SDK edit loop
	@test -f "$(RTA_DIR)/go.mod" || { echo "$(RTA_DIR) is not an rta checkout — RTA_DIR=<path>"; exit 1; }
	@rm -f go.work go.work.sum
	@go work init $(ALL_PLUGINS:%=./plugins/%)
	@go work edit -replace github.com/this-is-tobi/rta=$(RTA_DIR)
	@echo "go.work points github.com/this-is-tobi/rta at $(RTA_DIR). 'make dev-off' removes it."

dev-off: ## Remove the workspace; builds pin go.mod's rta again
	@rm -f go.work go.work.sum && echo "go.work removed"

# The SDK bump, in one move: every go.mod, every go.sum, and .rta-version —
# the pin the workflows `go install` the manifest generator (cd.yml) and the
# README generator (ci.yml) from. Those are pinned on purpose (the rta that
# renders a claim decides what the claim says), and the pin lives in a plain
# file rather than in the workflow lines so that moving it never touches
# .github/workflows/ — a path an App token may not write without a
# permission that would apply to every repository the App is on. bump-rta.yml
# runs this on a schedule; running it by hand is the same thing sooner.
#
# Every module or none, so PLUGIN and PLUGINS are refused rather than
# honoured. .rta-version is one pin for all of them, and a bump narrowed to
# pg would move it for the eleven still pinned to the old rta, whose READMEs
# and manifests CI would then render with a release they were never built
# against.
bump-rta: name-check ## Pin every module and .rta-version to rta RTA_VERSION (e.g. RTA_VERSION=v0.9.0)
	@test "$(PLUGIN_LIST)" = "$(ALL_PLUGINS)" || { echo "bump-rta moves every module and .rta-version together, so it takes no PLUGIN or PLUGINS"; exit 1; }
	@test -n "$(RTA_VERSION)" || { echo "bump-rta needs RTA_VERSION=vX.Y.Z"; exit 1; }
	@for p in $(PLUGIN_LIST); do \
		echo "==> plugins/$$p ($(RTA_VERSION))"; \
		(cd plugins/$$p && go get github.com/this-is-tobi/rta@$(RTA_VERSION) >/dev/null 2>&1 && go mod tidy) || exit 1; \
	done
	@printf '%s\n' "$(RTA_VERSION)" > .rta-version && echo "==> .rta-version ($(RTA_VERSION))"

# One hash over what the plugins are built from: each file of rta they compile,
# and the version of every other module. bump-rta.yml takes it before and after a
# bump, and opens nothing when it did not move. `go list -deps` and not the
# directory of the SDK: most of the packages a plugin compiles from rta are
# internal ones. Both systems, since a file may be built for one of them only.
compiled: ## Print a hash of what the plugins compile from rta and from other modules
	@tmp=$$(mktemp) || exit 1; trap 'rm -f "$$tmp"' EXIT; \
	for p in $(ALL_PLUGINS); do for os in darwin linux; do \
		(cd plugins/$$p && GOOS=$$os go list -deps -f '{{with .Module}}{{if eq .Path "github.com/this-is-tobi/rta"}}{{range $$.GoFiles}}file {{$$.ImportPath}}/{{.}} {{$$.Dir}}/{{.}}{{"\n"}}{{end}}{{range $$.EmbedFiles}}file {{$$.ImportPath}}/{{.}} {{$$.Dir}}/{{.}}{{"\n"}}{{end}}{{else if not .Main}}module {{.Path}} {{.Version}}{{end}}{{end}}' ./...) >> "$$tmp" || exit 1; \
	done; done; \
	sort -u "$$tmp" | while read -r kind name rest; do \
		case "$$kind" in \
		file) echo "$$name $$(git hash-object "$$rest")" ;; \
		module) echo "$$name $$rest" ;; \
		esac; \
	done | sort -u | git hash-object --stdin

# A plugin may be built on another one here: mariadb serves the family package
# of plugins/mysql, and pins a release of that plugin as it pins any module.
# So a mysql release reaches nobody using mariadb until this has moved the pin
# and mariadb is released in turn. cd.yml runs it after every release; running
# it by hand is the same thing.
#
# Many of those releases only follow the SDK, which mariadb follows with its
# own pin, and a second release of mariadb would hold nothing. So a pin moves
# for one of two reasons: a package the plugin compiles has changed, or the
# release brings another version of a module both use. The second is how a fix
# in the MySQL driver gets to mariadb, whose go.mod holds that driver only as
# an indirect module, which Renovate leaves alone.
#
# The bump is tried on a copy of go.mod, and written back once there is a
# reason for it. A tag this clone does not have counts as a change: that can
# move a pin with no need, and never holds back one that had to move.
SIBLINGS := github.com/this-is-tobi/rta-plugins/plugins
bump-siblings: name-check ## Pin every plugin built on another one here to its latest release, when that changes it
	@export GOWORK=off; for p in $(ALL_PLUGINS); do \
		sed -nE 's#^[[:space:]]*(require[[:space:]]+)?$(SIBLINGS)/([a-z0-9-]+)[[:space:]]+(v[^[:space:]]+).*#\2 \3#p' plugins/$$p/go.mod \
		| while read -r dep pinned; do \
			latest=v$$(jq -er --arg path "plugins/$$dep" '.[$$path]' .release-please-manifest.json) \
				|| { echo "plugins/$$p requires $$dep, which the release manifest does not hold" >&2; exit 1; }; \
			[ "$$latest" != "$$pinned" ] || continue; \
			try=$(abspath $(BUILDDIR))/bump/$$p; \
			mkdir -p "$$try" && cp plugins/$$p/go.mod plugins/$$p/go.sum "$$try/" || exit 1; \
			compiled=$$(cd plugins/$$p && go list -deps . | sed -n "s#^$(SIBLINGS)/$$dep/#plugins/$$dep/#p"); \
			(cd plugins/$$p && go get -modfile="$$try/go.mod" $(SIBLINGS)/$$dep@$$latest \
				&& go mod tidy -modfile="$$try/go.mod") || exit 1; \
			others() { grep -vF "$(SIBLINGS)/$$dep " "$$1"; }; \
			if git diff --quiet plugins/$$dep/$$pinned plugins/$$dep/$$latest -- $$compiled ':(exclude,glob)**/*_test.go' 2>/dev/null \
				&& [ "$$(others plugins/$$p/go.mod)" = "$$(others "$$try/go.mod")" ]; then \
				echo "==> plugins/$$p stays on $$dep $$pinned: $$latest changes nothing in it"; \
			else \
				cp "$$try/go.mod" "$$try/go.sum" plugins/$$p/ || exit 1; \
				echo "==> plugins/$$p ($$dep $$latest)"; \
			fi; \
		done || exit 1; \
	done

# Does the SDK still fit these plugins? go.mod's pin means a breaking change
# in rta breaks nothing here until somebody bumps — the right v0 semantics
# and the wrong signal for a project re-architecting before v1. This builds
# and tests every plugin against rta at RTA_REF instead, and a red run says
# "the SDK moved under you" without blocking a release.
#
# It borrows the workspace to do it, writing go.work and removing it after,
# so it refuses to start over one somebody made: a `make dev` edit loop
# pointed at a local checkout would be gone when this finished, and every
# build after it would pin go.mod's rta again with nothing saying so.
#
# Every module is checked whatever the first one says (-k), as CI's own check
# is. Without it make stops at the first module that fails, and a red run
# names one module where an SDK change broke six, which is the run that said
# "mariadb" for a quoting change mysql, qdrant, redis, s3 and vault failed
# on as well.
canary: name-check ## Check every plugin against rta at RTA_REF (default main), without touching go.mod
	@test ! -e go.work || { echo "canary replaces go.work, and one is here already: 'make dev-off' first"; exit 1; }
	@tmp=$$(mktemp -d); \
	git clone --quiet --depth 1 --branch $(RTA_REF) https://github.com/this-is-tobi/rta "$$tmp/rta" || exit 1; \
	$(MAKE) dev RTA_DIR="$$tmp/rta" && $(MAKE) -k check; rc=$$?; \
	$(MAKE) dev-off; rm -rf "$$tmp"; exit $$rc

##@ Everything

# What the closing line says was built: every module, or the ones PLUGIN or
# PLUGINS narrowed the run to. A narrowed run claiming every module reads
# exactly like the full one, to whoever is deciding from it whether the rest
# still needs checking. The guards that read every module whatever the knobs
# say (name-check, replace-check, docs-check) build nothing, so the line
# does not count them.
comma := ,
space := $(subst ,, )
CI_BUILT = $(if $(filter-out $(PLUGIN_LIST),$(ALL_PLUGINS)),$(words $(PLUGIN_LIST)) of $(words $(ALL_PLUGINS)) modules \
	($(subst $(space),$(comma)$(space),$(strip $(PLUGIN_LIST)))),every module)

ci: fmt-check name-check replace-check version-check docs-check check lint docs-drift cross ## Everything CI runs
	@printf "\nci: green — %s built, vetted, tested and cross-compiled.\n\n" "$(CI_BUILT)"

##@ Housekeeping

list: name-check ## Print the plugin names PLUGIN or PLUGINS narrow to, or all of them, one per line
	@printf '%s\n' $(PLUGIN_LIST)

clean: ## Remove build output
	rm -rf $(BUILDDIR) $(DISTDIR)
