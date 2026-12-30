export CGO_ENABLED := 0
build := $(abspath ../../../bin/test/js-worker)

.PHONY: test test-native test-sandbox fixture
test:
	go test ./engine ./worker

fixture:
	go build -trimpath -tags jsfixture -o "$(build)/fixture" ./worker

test-native: fixture
	ELSE_JS_FIXTURE="$(build)/fixture" go test ./worker -run '^TestNative' -count=1 -v

test-sandbox: fixture
	go build -trimpath -o "$(build)/restricted" ./worker
	ELSE_JS_FIXTURE="$(build)/fixture" ELSE_SANDBOX_WORKER="$(build)/restricted" go test -tags seatbelt ./worker -run '^TestSandbox' -count=1 -v
