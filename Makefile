export CGO_ENABLED := 0
GOBIN := $(CURDIR)/bin

.PHONY: build test

build:
	go build -o "$(GOBIN)/else-browser" ./cmd/else-browser
	install -m 644 LICENSE "$(GOBIN)/LICENSE-Else"
	install -m 644 $(addprefix docs/licenses/LICENSE-,AbrilFatface AtkinsonHyperlegible BebasNeue Inter \
		LibreBaskerville Lora OpenSans Oswald Raleway Roboto SourceCodePro SourceSans3 Tinos) "$(GOBIN)/"

test:
	go test ./...

.PHONY: vet test-race check-advisories
vet:
	go vet ./...

test-race:
	mkdir -p "$(GOBIN)/test/race"
	CGO_ENABLED=1 go test -race -count=1 -o "$(GOBIN)/test/race/" \
		./cmd/else-engine ./internal/browser/session ./internal/css/value \
		./internal/lib/content ./internal/lib/ipc ./internal/lib/policy \
		./internal/network/client ./internal/render/media ./internal/render/raster \
		./internal/script/javascript/engine ./internal/script/runner \
		./internal/supervisor/rendererpipe ./internal/supervisor/service

check-advisories:
	GOBIN="$(GOBIN)/test/advisories" go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
	"$(GOBIN)/test/advisories/govulncheck" -scan=package ./...

.PHONY: ci ci-mac test-js-unit
ci: vet test
ci-mac: ci compile-mac test-js
test-js-unit:
	$(MAKE) -C internal/script/javascript test

LINUX_BUILD = docker build --build-arg GO_VERSION=$(shell awk '/^go / {print $$2}' go.mod)

.PHONY: build-linux ci-linux
build-linux:
	$(LINUX_BUILD) --target cli --output type=local,dest=bin/linux .

ci-linux:
	$(LINUX_BUILD) --target ci --build-arg CI_RUN=$$(date +%s) --progress=plain --output type=cacheonly .

.PHONY: sitecompare
sitecompare:
	go build -trimpath -o bin/test/sites/sitecompare-tool ./test/cmd/sitecompare

# Keep the page tools together so elserecord can find the media helper.
SITE_TOOLS := elserecord inspect jsreplay pagediff reduce
.PHONY: test-tools $(SITE_TOOLS)
test-tools: $(SITE_TOOLS) sitecompare build-wpt
	go build -trimpath -o bin/test/sites/compare-runner ./test/cmd/compare-runner
elserecord: bin/test/sites/else-media
$(SITE_TOOLS):
	go build -trimpath -o bin/test/sites/$@ ./test/cmd/$@

# Saves every site in test/sites/sites.txt that has no recording or no Chrome
# pictures yet. It fetches those pages live, once, and starts Chrome offline.
.PHONY: sites
sites: elserecord sitecompare
	test/sites/sites.sh

# Scripted comparisons use the same image helper as the app, beside the CLI.
.PHONY: sitecompare-js compare-js site-worker
sitecompare-js: sitecompare bin/test/sites/else-media site-worker
jsreplay: site-worker
site-worker:
	mkdir -p bin/test/sites
	install -m 644 docs/licenses/LICENSE-ekuma bin/test/sites/
	go build -trimpath -o "$(CURDIR)/bin/test/sites/else-js" ./internal/script/javascript/worker

JS_RECORDING ?= testdata/recordings/suite-js-20261224
compare-js: sitecompare-js
	bin/test/sites/sitecompare-tool -js -require-media -replay "$(JS_RECORDING)" $(JS_SITES)

# Score recorded pages against every saved Chrome screen, with the app's image
# helper so AVIF pictures and video frames show. PAGES picks pages by number.
SCORE_RESULTS ?= testdata/compare/standards/results.json
SCORE_RECORDING ?= testdata/recordings/suite-20-nonjs-20261224
SCORE_SCREENS ?= testdata/compare/full-pages-all
.PHONY: score
score: sitecompare bin/test/sites/else-media
	FULL="$(SCORE_SCREENS)" bin/test/sites/sitecompare-tool -score "$(SCORE_RESULTS)" "$(SCORE_RECORDING)" $(PAGES)

.PHONY: compare-live
compare-live: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	$(MAKE) mac sitecompare
	bin/test/sites/sitecompare-tool -app "$(APP)" -require-media -tracked -record

# Keep the runner's executables separate from ongoing workspace builds.
.PHONY: compare-runner
compare-runner: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	@set -eu; \
		mkdir -p bin/test; \
		session=$$(mktemp -d "$(CURDIR)/bin/test/compare.XXXXXXXX"); \
		trap 'rm -rf "$$session" "tmp/test/$${session##*/}"' EXIT; \
		$(MAKE) mac APP="$$session/Else.app"; \
		go build -trimpath -o "$$session/" ./test/cmd/compare-runner; \
		go build -trimpath -o "$$session/sitecompare-tool" ./test/cmd/sitecompare; \
		"$$session/compare-runner"

.PHONY: compare-replay
compare-replay: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	$(MAKE) mac sitecompare
	bin/test/sites/sitecompare-tool -app "$(APP)" -require-media -replay latest

.PHONY: compare-replay-test
compare-replay-test: sitecompare mac-supervised
	bin/test/sites/sitecompare-tool -app "$(CURDIR)/bin/test/supervised/Else.app" -replay latest -out testdata/reports/trials/replay

.PHONY: renders
renders:
	go test ./test/sites -run '^TestRenders' -count=1 -args -renders

.PHONY: wpt
wpt:
	go test ./test/wpt -run '^TestWPT(SelectorData)?$$' -count=1 -v

# Share the WPT checkout with linked worktrees. Keep the trusted fixture
# binaries separate from the production worker and the sandboxed WPT runner.
WPT ?= $(abspath $(dir $(shell git rev-parse --git-common-dir))/../wpt)
DIRS ?= css
WPT_BIN := bin/test/wpt
WPT_TAGS := wpt
ifeq ($(WPT_FONTS),relaxed)
WPT_TAGS := wpt,wptfonts
endif
.PHONY: build-wpt build-wpt-fixtures wpt-reftests
build-wpt-fixtures: WPT_BIN := bin/test/wpt-fixture
build-wpt-fixtures: WPT_TAGS := jsfixture,$(WPT_TAGS)
build-wpt build-wpt-fixtures:
	go build -trimpath -tags $(WPT_TAGS) -o $(WPT_BIN)/wptreftest ./test/cmd/wptreftest
	go build -trimpath -tags $(WPT_TAGS) -o "$(CURDIR)/$(WPT_BIN)/else-js" ./internal/script/javascript/worker

# Reuse earlier passes unless FULL=1. Regression checks always run every test.
wpt-reftests: build-wpt
	$(WPT_BIN)/wptreftest -wpt "$(WPT)" $(if $(FULL),-full) $(WPT_FLAGS) $(DIRS)

.PHONY: wpt-baseline wpt-check wpt-compare
wpt-baseline wpt-check: DIRS = css/css-nesting css/css-variables
wpt-baseline wpt-check:
	WPT="$(WPT)" test/wpt/wpt.sh $(@:wpt-%=%) $(DIRS)

wpt-compare:
	go run ./test/cmd/wptreftest -compare "$(BASELINE)" "$(CURRENT)"

MAC_DIR := mac
include mac/Sources.mk

APP = bin/Else.app
SMOKE_APP = $(CURDIR)/bin/test/sandbox/Smoke.app
SMOKE_EXE = $(SMOKE_APP)/Contents/MacOS/Else
SMOKE_ENGINE = $(SMOKE_APP)/$(SERVICE_PATH)/Contents/Helpers/else-engine
ifeq ($(SMOKE),1)
SERVICE_FLAGS = -D SMOKE_TEST
MAC_SOURCES = $(SMOKE_OPT) -D SMOKE_TEST $(MAC_TEST_SOURCES)
else
MAC_SOURCES = -O $(MAC_APP_SOURCES)
endif
SERVICE_PATH = Contents/XPCServices/com.elsebrowser.Else.EngineService.xpc
SERVICE = $(APP)/$(SERVICE_PATH)
ENGINE_BUNDLE = $(SERVICE)
APP_SIGN = --options runtime --entitlements $(MAC_BUILD)/App.entitlements
HELPER_SIGN = --options runtime --entitlements mac/shared/Helper.entitlements
ENGINE_ID = --identifier com.elsebrowser.Else.engine
WORKERS = $(APP)/Contents/XPCServices/com.elsebrowser.Else.WorkerService.xpc
MAC_MODE = supervised
MEDIA_BUNDLE = $(WORKERS)
MEDIA_FLAGS = $(SERVICE_FLAGS) mac/shared/NetworkProbe.swift -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker mac/media/Info.plist
MEDIA_SIGN = --options runtime --entitlements mac/media/Media.entitlements

# Mirror bin/ under tmp/ for app build intermediates.
MAC_BUILD := $(patsubst $(CURDIR)/bin/%,tmp/%,$(abspath $(APP))).build/$(MAC_MODE)$(if $(filter 1,$(SMOKE)),-smoke)
MEDIA_SOURCES := $(wildcard mac/media/*.swift)

# Use the pointer-authenticated ABI for native Apple silicon code, preserving
# the architecture selected by Swift on Intel. Use the app minimum on every build host.
NATIVE_TARGET = -target $$(head -n 1 "$(MAC_BUILD)/toolchain")

# Let swiftc track dependencies between Swift files, including changes to
# compiler flags and the set of inputs. Make tracks the smaller helpers.
.PHONY: $(MAC_BUILD)/Else
$(MAC_BUILD)/Else: $(MAC_BUILD)/toolchain
	sh mac/scripts/build-swift.sh "$@" "$@.objects" $(NATIVE_TARGET) $(MAC_SOURCES) -module-name ElseBrowser

# Rebuild the helpers when switching Xcode, SDK or deployment target.
.PHONY: check-mac-toolchain
$(MAC_BUILD)/toolchain: check-mac-toolchain
	mkdir -p $(@D)
	@xcrun swiftc -print-target-info > $@.tmp
	@arch=$$(plutil -extract target.arch raw $@.tmp) && \
		minimum=$$(plutil -extract LSMinimumSystemVersion raw mac/app/Info.plist) && \
		{ echo "$$arch-apple-macosx$$minimum" | sed 's/^arm64-/arm64e-/'; cat $@.tmp; xcrun --show-sdk-path; } > $@.new
	@mv -f $@.new $@.tmp
	@if cmp -s $@.tmp $@; then $(RM) $@.tmp; else mv -f $@.tmp $@; fi

$(MAC_BUILD)/Workers.o: mac/worker-service/Workers.c mac/worker-service/Workers.h Makefile $(MAC_BUILD)/toolchain
	xcrun clang $(NATIVE_TARGET) -Wall -Wextra -Werror -c $< -o $@

$(MAC_BUILD)/WorkerService: mac/shared/PeerSigning.swift mac/shared/WorkerLauncher.swift \
		mac/worker-service/Workers.swift mac/worker-service/main.swift mac/worker-service/Workers.h $(MAC_BUILD)/Workers.o Makefile
	xcrun swiftc $(NATIVE_TARGET) -swift-version 6 -O $(SERVICE_FLAGS) -import-objc-header mac/worker-service/Workers.h $(filter %.swift %.o,$^) -o $@

$(MAC_BUILD)/EngineService: mac/shared/PeerSigning.swift mac/shared/EngineLauncher.swift \
		mac/engine-service/main.swift mac/engine-service/Launcher.swift mac/worker-service/Workers.h $(MAC_BUILD)/Workers.o Makefile
	xcrun swiftc $(NATIVE_TARGET) -swift-version 6 $(SERVICE_FLAGS) -import-objc-header mac/worker-service/Workers.h $(filter %.swift %.o,$^) -o $@

$(MAC_BUILD)/else-media: $(MEDIA_SOURCES) mac/media $(filter %.swift %.plist,$(MEDIA_FLAGS)) Makefile $(MAC_BUILD)/toolchain
	xcrun swiftc $(NATIVE_TARGET) -O -swift-version 6 $(MEDIA_SOURCES) $(MEDIA_FLAGS) -o $@

# Let Go check its dependency graph on each invocation. Sign only copies
# of the binaries so the compiler can reuse the originals.
.PHONY: compile-mac compile-engine $(MAC_BUILD)/else-engine $(MAC_BUILD)/else-js $(MAC_BUILD)/else-renderer
compile-mac: $(MAC_BUILD)/Else compile-engine $(MAC_BUILD)/else-media $(MAC_BUILD)/EngineService
	sh mac/scripts/build-info.sh $(MAC_BUILD)/Info.plist "$(BUILD_NUMBER)"
compile-engine: $(MAC_BUILD)/else-engine
$(MAC_BUILD)/else-engine:
	go build -trimpath -o "$@" ./cmd/else-supervisor

compile-engine: $(MAC_BUILD)/WorkerService $(MAC_BUILD)/else-js $(MAC_BUILD)/else-renderer
$(MAC_BUILD)/else-js:
	sh cmd/else-engine/build-renderer.sh --javascript -o "$@"

$(MAC_BUILD)/else-renderer:
	sh cmd/else-engine/build-renderer.sh -o "$@" $(if $(BUILD_NUMBER),-ldflags "-X main.macBuild=$(BUILD_NUMBER)")

define install_workers
	mkdir -p $(WORKERS)/Contents/MacOS $(WORKERS)/Contents/Helpers $(WORKERS)/Contents/Resources
	cp mac/worker-service/Info.plist $(WORKERS)/Contents/
	cp internal/supervisor/service/renderer.sb internal/script/launch/worker.sb $(WORKERS)/Contents/Resources/
	install -m 755 $(MAC_BUILD)/else-js $(WORKERS)/Contents/Helpers/else-js
	install -m 755 $(MAC_BUILD)/WorkerService $(WORKERS)/Contents/MacOS/WorkerService
	install -m 755 $(MAC_BUILD)/else-renderer $(WORKERS)/Contents/Helpers/else-renderer
endef

MAC_CODESIGN = codesign --force $(MAC_TIMESTAMP) --sign "$(MAC_IDENTITY)"

define sign_workers
	$(MAC_CODESIGN) --options runtime --identifier com.elsebrowser.Else.js $(WORKERS)/Contents/Helpers/else-js
	$(MAC_CODESIGN) --options runtime --identifier com.elsebrowser.Else.renderer $(WORKERS)/Contents/Helpers/else-renderer
endef

define install_engine
	mkdir -p $(APP)/Contents/Helpers
	install -m 755 $(MAC_BUILD)/else-engine $(APP)/Contents/Helpers/else-engine
	$(install_workers)
endef

# A local build saves bug reports and its optional activity log here, where its
# developer's tools can read them. The build lets the app write to this one
# folder outside its container.
BUG_REPORTS ?= $(CURDIR)/log
ACTIVITY_LOG ?= 0
ifeq ($(SMOKE),1)
BUG_REPORTS =
ACTIVITY_LOG = 0
endif
package-mac: BUG_REPORTS =
package-mac: ACTIVITY_LOG = 0

.PHONY: engine mac run run-log run-mac open-mac test-mac package-mac
engine: check-mac-identity compile-engine
	$(install_engine)
	$(sign_workers)

tmp/quit-app: mac/scripts/quit-app.swift
	mkdir -p tmp
	xcrun swiftc -swift-version 6 $< -o $@

ifneq ($(filter run run-log run-mac,$(MAKECMDGOALS)),)
assemble-local-mac: tmp/quit-app
endif

define assemble_mac
	$(install_engine)
	mkdir -p $(SERVICE)/Contents/MacOS $(SERVICE)/Contents/Helpers
	# Remove the old inherited decoder when upgrading a direct-engine bundle.
	$(RM) "$(SERVICE)/Contents/Helpers/else-media"
	mv -f $(APP)/Contents/Helpers/else-engine $(SERVICE)/Contents/Helpers/else-engine
	cp mac/engine-service/Info.plist $(SERVICE)/Contents/
	install -m 755 $(MAC_BUILD)/EngineService $(SERVICE)/Contents/MacOS/EngineService
	install -m 755 $(MAC_BUILD)/else-media $(MEDIA_BUNDLE)/Contents/Helpers/else-media
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	install -m 644 mac/app/Else.icns LICENSE internal/lib/policy/LICENSE-EasyList docs/licenses/LICENSE-* $(APP)/Contents/Resources/
	cp $(MAC_BUILD)/Info.plist $(APP)/Contents/
	install -m 755 $(MAC_BUILD)/Else $(APP)/Contents/MacOS/Else
endef

.PHONY: candidate-mac release-mac check-release-path
check-release-path:
ifneq ($(origin APP),command line)
	$(error Specify a separate APP path for the release candidate)
endif

candidate-mac: check-release-path compile-mac
	@test ! -e "$(APP)" || { echo "Candidate needs a fresh APP path" >&2; exit 1; }
	$(assemble_mac)

release-mac:
	sh mac/scripts/release.sh

# Treat the version as a positional argument only for these two commands.
ifneq ($(filter release publish,$(MAKECMDGOALS)),)
override release_version := $(shell cat internal/lib/version/VERSION)
ifneq ($(MAKECMDGOALS),release $(release_version))
ifneq ($(MAKECMDGOALS),publish $(release_version))
$(error Use make release $(release_version) or make publish $(release_version))
endif
endif
.PHONY: release publish $(release_version)
$(release_version): ; @:
release publish:
	bash mac/scripts/github-release.sh "$@" "$(release_version)"
endif

# Even under make -j, wait for all compilers before touching the bundle.
.PHONY: assemble-local-mac sign-release-mac
assemble-local-mac: check-mac-identity compile-mac
ifneq ($(filter run run-log run-mac,$(MAKECMDGOALS)),)
	tmp/quit-app "$(APP)"
endif
	$(assemble_mac)

mac: assemble-local-mac
sign-release-mac: override MAC_IDENTITY = $(RELEASE_IDENTITY)
sign-release-mac: override MAC_TIMESTAMP = --timestamp
sign-release-mac: override BUG_REPORTS =
sign-release-mac: override ACTIVITY_LOG = 0
sign-release-mac: check-release-path check-release-identity
.PHONY: check-release-identity
check-release-identity:
ifeq ($(filter-out -,$(RELEASE_IDENTITY)),)
	$(error Set RELEASE_IDENTITY to the Developer ID Application certificate hash)
endif

mac sign-release-mac:
	$(sign_workers)
	$(MAC_CODESIGN) $(MEDIA_SIGN) --identifier com.elsebrowser.Else.media $(MEDIA_BUNDLE)/Contents/Helpers/else-media
	$(MAC_CODESIGN) --options runtime --entitlements mac/worker-service/Service.entitlements $(WORKERS)
ifeq ($(SMOKE),1)
	plutil -replace CFBundleIdentifier -string com.elsebrowser.Else.Smoke $(APP)/Contents/Info.plist
	plutil -replace LSBackgroundOnly -bool true $(APP)/Contents/Info.plist
	# The test pipe peer is a child process. Sign it for inheritance separately from the app.
	cp $(APP)/Contents/MacOS/Else $(APP)/Contents/Helpers/pipe-peer
	$(MAC_CODESIGN) $(HELPER_SIGN) --identifier com.elsebrowser.Else.Smoke.peer $(APP)/Contents/Helpers/pipe-peer
endif
	$(MAC_CODESIGN) $(HELPER_SIGN) $(ENGINE_ID) $(ENGINE_BUNDLE)/Contents/Helpers/else-engine
ifeq ($(SMOKE),1)
	cp $(APP)/Contents/Helpers/pipe-peer $(SERVICE)/Contents/Helpers/pipe-peer
endif
	$(MAC_CODESIGN) --options runtime --entitlements mac/engine-service/Service.entitlements $(SERVICE)
	cp mac/app/App.entitlements $(MAC_BUILD)/App.entitlements
	@if [ "$(ACTIVITY_LOG)" = 1 ]; then \
		plutil -insert ElseActivityLog -bool true $(APP)/Contents/Info.plist; \
	fi
	@if [ -n "$(BUG_REPORTS)" ]; then \
		mkdir -p -m 700 "$(BUG_REPORTS)" && \
		plutil -replace ElseBugReports -string "$(BUG_REPORTS)" $(APP)/Contents/Info.plist && \
		plutil -insert 'com\.apple\.security\.temporary-exception\.files\.absolute-path\.read-write' -json '["$(BUG_REPORTS)/"]' $(MAC_BUILD)/App.entitlements; \
	fi
	$(MAC_CODESIGN) $(APP_SIGN) $(APP)
	sh mac/test/sandbox/check-supervised.sh "$(APP)" $(MAC_BUILD)/App.entitlements

# Keep the original sandbox bundle path available for existing workflows.
.PHONY: mac-sandbox smoke-mac-sandbox test-mac-sandbox
mac-sandbox:
	$(MAKE) mac APP=bin/test/sandbox/Else.app

smoke-mac-sandbox:
	$(MAKE) mac SMOKE=1 APP="$(SMOKE_APP)"

.PHONY: supervised-harness
supervised-harness: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	$(MAKE) smoke-mac-sandbox SMOKE_OPT=-O

bin/test/mac/check-sandbox-session: mac/test/sandbox/check-sandbox-session.c
	mkdir -p $(@D)
	xcrun clang -Wall -Wextra $< -o $@

test-mac-sandbox: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	$(MAKE) smoke-mac-sandbox
	test -r "$(CURDIR)/README.md"
	@mkdir -p testdata/logs
	@status=0; PATH=/usr/bin:/bin "$(SMOKE_EXE)" "$(SMOKE_ENGINE)" "$(CURDIR)/README.md" \
		> testdata/logs/smoke.log 2>&1 || status=$$?; cat testdata/logs/smoke.log; exit $$status

package-mac: mac
	ditto -c -k --keepParent $(APP) bin/else.zip

run-log: ACTIVITY_LOG = 1
run run-log: run-mac
run-mac: mac
run-mac open-mac:
	open "$(APP)"

bin/test/mac/video-fixture: mac/test/media/video-fixture/main.swift
	mkdir -p $(@D)
	xcrun swiftc -swift-version 6 $< -o $@

.PHONY: test-video test-media
bin/test/sites/else-media: $(wildcard mac/media/*.swift)
	mkdir -p $(@D)
	xcrun swiftc -swift-version 6 mac/media/*.swift -o $@

.PHONY: test-movie-scratch
bin/test/mac/test-movie-scratch: mac/media/MovieScratch.swift mac/test/media/movie-scratch/main.swift Makefile $(MAC_BUILD)/toolchain
	mkdir -p $(@D)
	xcrun swiftc -swift-version 6 $(filter %.swift,$^) -o $@

test-movie-scratch: bin/test/mac/test-movie-scratch
	@dir=$$(mktemp -d) || exit 1; trap 'rm -rf "$$dir"' EXIT; bin/test/mac/test-movie-scratch "$$dir"

test-media: bin/test/sites/else-media test-movie-scratch
	ELSE_MAC_TEST=1 go test ./internal/render/media -run '^TestMacImage' -count=1 -v

# Standalone App Sandbox initialisation requires CFBundleIdentifier in
# the signed Info.plist. A codesign identifier alone is insufficient.
bin/test/mac/imageio-probe: $(wildcard mac/media/*.swift) mac/test/media/ImageIOProbe.plist
	mkdir -p $(@D)
	xcrun swiftc -swift-version 6 mac/media/*.swift -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker mac/test/media/ImageIOProbe.plist -o $@

.PHONY: test-media-sandbox
test-media-sandbox: check-mac-identity bin/test/mac/check-sandbox-session bin/test/mac/imageio-probe
	bin/test/mac/check-sandbox-session
	cp bin/test/mac/imageio-probe bin/test/mac/imageio-standard
	cp bin/test/mac/imageio-probe bin/test/mac/imageio-sandbox
	codesign --force --sign "$(MAC_IDENTITY)" --options runtime bin/test/mac/imageio-standard
	codesign --force --sign "$(MAC_IDENTITY)" --options runtime --entitlements mac/engine-service/Service.entitlements bin/test/mac/imageio-sandbox
	@mkdir -p testdata/logs
	@status=0; ELSE_IMAGEIO_COMPARE=1 go test ./internal/render/media -run '^TestImageIOSandbox$$' -count=1 -v > testdata/logs/imageio-results.log 2>&1 || status=$$?; \
		cat testdata/logs/imageio-results.log; exit $$status

test-video: test-supervised

test-mac: test-supervised
	SITECOMPARE_TEST_APP="$(CURDIR)/bin/test/supervised/Else.app/Contents/MacOS/Else" go test ./test/cmd/sitecompare -run '^Test(NativeApp|OfflineRecording)' -count=1
	$(MAKE) test-mac-sandbox

CYCLES ?= 10
.PHONY: stress-mac bench-mac
stress-mac: supervised-harness
	PATH=/usr/bin:/bin "$(SMOKE_EXE)" "$(SMOKE_ENGINE)" --stress $(CYCLES)

.PHONY: profile-mac check-display-mac

# Dedicated test process only. Do not profile the user's running browser.
profile-mac: supervised-harness
	mkdir -p testdata/traces
	xcrun xctrace record --template Allocations --output testdata/traces --target-stdout - \
		--launch -- "$(SMOKE_EXE)" "$(SMOKE_ENGINE)" --visible --stress $(CYCLES)

check-display-mac: supervised-harness
	"$(SMOKE_EXE)" "$(SMOKE_ENGINE)" --visible --manual

bench-mac: mac supervised-harness
	wc -c $(APP)/Contents/MacOS/Else $(ENGINE_BUNDLE)/Contents/Helpers/else-engine $(WORKERS)/Contents/Helpers/else-renderer
	PATH=/usr/bin:/bin "$(SMOKE_EXE)" "$(SMOKE_ENGINE)" --bench-tiles
	go test ./internal/render/raster -run '^$$' -bench '^BenchmarkArticlePaint$$' -benchmem -count 3

# The ordinary test suite runs each seed. This target also mutates inputs.
FUZZTIME ?= 5s
.PHONY: fuzz
fuzz:
	@set -e; for target in \
		internal/css/parser:CSS internal/css/selector:Selector internal/dom/html:HTML internal/dom/html:DocumentLimits \
		internal/lib/weburl:Resolve internal/network/client:DocumentRequest cmd/else-engine:Request internal/supervisor/rendererpipe:Receive \
		internal/render/graphics:Image internal/render/graphics:WebFont internal/render/svg:SVG internal/render/text:TerminalOutput; do \
		echo "Fuzzing $$target"; \
		go test "./$${target%:*}" -run '^$$' -fuzz "^Fuzz$${target#*:}$$" -fuzztime "$(FUZZTIME)" -parallel 2; \
	done

.PHONY: build-js
build-js: build
	go build -trimpath -o "$(abspath $(GOBIN))/else-js" ./internal/script/javascript/worker

.PHONY: test-js test-js-guard test-js-fixtures test-js-sandbox
test-js test-js-guard: JS_TEST_DIR := $(CURDIR)/bin/test/js-test
test-js-guard:
	$(MAKE) build-js GOBIN="$(JS_TEST_DIR)"
	go test ./internal/script/launch -count=1
	ELSE_TEST_CLI="$(JS_TEST_DIR)/else-browser" go test ./cmd/else-browser -run '^TestJavaScriptGuard$$' -count=1 -v

test-js: test-js-guard
test-js-fixtures build-js-fixtures: JS_TEST_DIR := $(CURDIR)/bin/test/js-fixtures
test-js-fixtures: JS_TEST_FLAGS := -tags jsfixture
test-js test-js-fixtures: test-js-unit
	ELSE_TEST_CLI="$(JS_TEST_DIR)/else-browser" go test ./cmd/else-browser -run '^TestJavaScript$$' -count=1 -v
	ELSE_TEST_JS_WORKER="$(JS_TEST_DIR)/else-js" go test $(JS_TEST_FLAGS) ./cmd/else-engine -run '^TestSupervised(JavaScript|JavaScriptToggle|SiteJavaScript|ScriptRestrictions|CookieOptOut|ScriptPolicy|ScriptHeader|WorkerRecovery|TabIsolation)$$' -count=1 -v
	ELSE_JS="$(JS_TEST_DIR)/else-js" go test $(JS_TEST_FLAGS) ./test/cmd/wptreftest -run '^TestScripts$$' -count=1
	go test $(JS_TEST_FLAGS) -c -o "$(JS_TEST_DIR)/sites.test" ./test/javascript
	cd test/javascript && "$(JS_TEST_DIR)/sites.test" -test.run '^Test(RustBookJavaScript|JavaScriptFetch|JavaScriptOrigins|JavaScriptModuleCORS|JavaScriptNavigation)$$' -test.v $(JS_RENDER_FLAGS)
	$(MAKE) -C internal/script/javascript test-native

# Keep the unrestricted fixture pair away from install and app targets.
.PHONY: build-js-fixtures
test-js-fixtures: build-js-fixtures
build-js-fixtures:
	mkdir -p "$(JS_TEST_DIR)"
	go build -tags jsfixture -o "$(JS_TEST_DIR)/else-browser" ./cmd/else-browser
	go build -trimpath -tags jsfixture -o "$(JS_TEST_DIR)/else-js" ./internal/script/javascript/worker

test-js-sandbox:
	$(MAKE) -C internal/script/javascript test-sandbox
	$(MAKE) test-js

.PHONY: mac-supervised test-supervised
mac-supervised:
	$(MAKE) mac APP=bin/test/supervised/Else.app

# Overlap independent compilers. Keep bundle signing and fixture runs in order.
SUPERVISED_JOBS ?= 3
test-supervised: SHELL := /bin/bash
test-supervised:
	@mkdir -p testdata/logs
	@set -o pipefail; log=$$(mktemp testdata/logs/test-supervised.XXXXXX) || exit 1; \
	echo "Logging to $$log"; $(MAKE) -j$(SUPERVISED_JOBS) check-supervised 2>&1 | tee "$$log"

.PHONY: check-supervised
check-supervised: export ELSE_SUPERVISED := $(CURDIR)/bin/test/supervised/Else.app
check-supervised: SHELL := /bin/bash
check-supervised: bin/test/mac/check-sandbox-session test-movie-scratch test-worker-launcher test-shared-supervisor
	@bin/test/mac/check-sandbox-session
	@# Build quietly: errors still print, and pipefail keeps a failed build fatal.
	@set -o pipefail; $(MAKE) -s mac-supervised bin/test/mac/video-fixture 2>&1 | { grep -v ': replacing existing signature$$' || true; }
	@set -o pipefail; $(MAKE) -s mac SMOKE=1 APP=bin/test/supervised/Smoke.app 2>&1 | { grep -v ': replacing existing signature$$' || true; }
	@bin/test/supervised/Smoke.app/Contents/MacOS/Else --common-checks
	@$(MAKE) -s test-peer-signing
	@go test ./internal/lib/worker -count=1 -timeout=15s
	@go test ./internal/script/launch -count=1 -timeout=15s
	@go test ./internal/supervisor/service ./internal/supervisor/rendererpipe ./cmd/else-engine -run '^(TestRestricted|TestRendererBoundary|TestDocumentLock|TestSessionStore|TestFailedLaunch|TestSupervised|TestRendererBudget|TestBounds|FuzzReceive)' -count=1 -timeout=2m || result=$$?; \
	ELSE_MAC_TEST=1 go test ./cmd/else-engine -run '^TestMacVideoPage$$' -count=1 -timeout=90s || result=$$?; \
	ELSE_MAC_TEST=1 go test ./cmd/else-engine -run '^TestMac(FormNavigation|SessionRestore|Downloads|JavaScript|Motion)$$' -count=1 -v -timeout=3m || result=$$?; \
	go test ./cmd/else-engine -run '^$$' -bench '^Benchmark(Document|TilePool)$$' -benchtime=10x -count=3 -timeout=3m || result=$$?; \
	if [ "$${result:-0}" -ne 0 ]; then echo "FAIL supervised checks"; exit $$result; fi; \
	echo "PASS supervised App Sandbox, XPC, renderer and media checks"

# Exercise the shared EngineService launch path with an unsigned Go child.
.PHONY: test-shared-supervisor
SUPERVISOR_TEST := bin/test/mac/SupervisorTest.app/Contents
$(SUPERVISOR_TEST)/MacOS/EngineService: mac/shared/EngineLauncher.swift mac/engine-service/Launcher.swift \
		mac/test/shared-supervisor/main.swift mac/worker-service/Workers.h $(MAC_BUILD)/Workers.o Makefile
	mkdir -p $(@D)
	xcrun swiftc $(NATIVE_TARGET) -swift-version 6 -import-objc-header mac/worker-service/Workers.h \
		$(filter %.swift %.o,$^) -o $@

test-shared-supervisor: $(SUPERVISOR_TEST)/MacOS/EngineService
	go build -o "$(SUPERVISOR_TEST)/Helpers/else-engine" ./cmd/else-supervisor
	"$<"

# Exercise the real launcher and pipe transfer without signing or installing an app.
.PHONY: test-worker-launcher
LAUNCHER_TEST := bin/test/mac/LauncherTest.app/Contents
$(LAUNCHER_TEST)/MacOS/WorkerService: mac/shared/PeerSigning.swift mac/shared/WorkerLauncher.swift \
		mac/worker-service/Workers.swift mac/test/worker-launcher/main.swift \
		mac/test/worker-launcher/Receive.h $(MAC_BUILD)/Workers.o Makefile
	mkdir -p $(@D)
	xcrun swiftc $(NATIVE_TARGET) -swift-version 6 -import-objc-header mac/test/worker-launcher/Receive.h \
		$(filter %.swift %.o,$^) -o $@

test-worker-launcher: $(LAUNCHER_TEST)/MacOS/WorkerService
	@set -eu; bundle="$(LAUNCHER_TEST)"; \
	rm -f "$$bundle/Helpers/else-media"; \
	trap 'rm -f "$$bundle/Helpers/else-media"' EXIT; \
	mkdir -p "$$bundle/Helpers"; \
	"$<"

PEER_TESTS := bin/test/mac/test-peer-signing bin/test/mac/test-peer-signing-smoke
bin/test/mac/test-peer-signing-smoke: PEER_FLAGS = -D SMOKE_TEST
$(PEER_TESTS): mac/shared/PeerSigning.swift mac/shared/EngineLauncher.swift mac/shared/WorkerLauncher.swift \
		mac/engine/EngineConnection.swift mac/test/peer-signing/main.swift Makefile $(MAC_BUILD)/toolchain
	mkdir -p $(@D)
	xcrun swiftc -swift-version 6 $(PEER_FLAGS) $(filter %.swift,$^) -o $@

.PHONY: test-peer-signing
test-peer-signing: ELSE_SUPERVISED ?= $(CURDIR)/bin/test/supervised/Else.app
test-peer-signing: $(PEER_TESTS)
	bin/test/mac/test-peer-signing "$(ELSE_SUPERVISED)"
	bin/test/mac/test-peer-signing-smoke "$(dir $(ELSE_SUPERVISED))Smoke.app"

BENCH_COUNT ?= 3
.PHONY: bench-render bench-render-go
bench-render-go:
	go test ./test/benchmarks -run '^$$' -bench '^BenchmarkRender$$' -benchmem -benchtime=300ms -count=$(BENCH_COUNT)

bench-render: supervised-harness
	@echo "Render baseline $$(git rev-parse --short HEAD) $$(go version) $$(sw_vers -productVersion)"
	ELSE_RENDER_BENCH=1 ELSE_BENCH_APP="$(SMOKE_EXE)" ELSE_BENCH_ENGINE="$(SMOKE_ENGINE)" go test ./test/benchmarks -run '^TestNativeScroll$$' -v -count=$(BENCH_COUNT)
	$(MAKE) bench-render-go

.PHONY: renders-sticky
renders-sticky: supervised-harness
	mkdir -p testdata/sticky
	ELSE_RENDER_BENCH=1 ELSE_BENCH_APP="$(SMOKE_EXE)" ELSE_BENCH_ENGINE="$(SMOKE_ENGINE)" ELSE_STICKY_RENDERS="$(CURDIR)/testdata/sticky" go test ./test/benchmarks -run '^TestNativeScroll$$/^moving$$' -v -count=1

TYPE_SITES ?= https://www.rust-lang.org/ https://news.ycombinator.com/ https://www.w3.org/

.PHONY: compare-typography compare-typography-test
compare-typography: bin/test/mac/check-sandbox-session
	bin/test/mac/check-sandbox-session
	$(MAKE) mac sitecompare
	bin/test/sites/sitecompare-tool -app "$(APP)" -require-media -typography -replay latest $(TYPE_SITES)

compare-typography-test: sitecompare mac-supervised
	bin/test/sites/sitecompare-tool -app "$(CURDIR)/bin/test/supervised/Else.app" -typography -out testdata/reports/trials/typography -replay latest $(TYPE_SITES)
