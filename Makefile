.PHONY: all
all: sonicd sonictool

GOPROXY ?= "https://proxy.golang.org,direct"
.PHONY: sonicd sonictool sonicd-debug
sonicd:
	GIT_COMMIT=`git rev-list -1 HEAD 2>/dev/null || echo ""` && \
	GIT_DATE=`git log -1 --date=short --pretty=format:%ct 2>/dev/null || echo ""` && \
	GOPROXY=$(GOPROXY) \
	go build \
	    -ldflags "-X github.com/0xsoniclabs/sonic/version.gitCommit=$${GIT_COMMIT} \
	              -X github.com/0xsoniclabs/sonic/version.gitDate=$${GIT_DATE}" \
	    -o build/sonicd \
	    ./cmd/sonicd && \
	    ./build/sonicd version

sonictool:
	GIT_COMMIT=`git rev-list -1 HEAD 2>/dev/null || echo ""` && \
	GIT_DATE=`git log -1 --date=short --pretty=format:%ct 2>/dev/null || echo ""` && \
	GOPROXY=$(GOPROXY) \
	go build \
	    -ldflags "-X github.com/0xsoniclabs/sonic/version.gitCommit=$${GIT_COMMIT} \
	              -X github.com/0xsoniclabs/sonic/version.gitDate=$${GIT_DATE}" \
	    -o build/sonictool \
	    ./cmd/sonictool && \
	    ./build/sonictool --version

# Builds with go-ethereum's internal debug RPC methods enabled (file-write
# endpoints such as debug_startCPUProfile are active). For development and
# diagnostics only — do NOT use in production or on public-facing nodes.
sonicd-debug:
	GIT_COMMIT=`git rev-list -1 HEAD 2>/dev/null || echo ""` && \
	GIT_DATE=`git log -1 --date=short --pretty=format:%ct 2>/dev/null || echo ""` && \
	GOPROXY=$(GOPROXY) \
	go build \
	    -tags enable_debug \
	    -ldflags "-s -w -X github.com/0xsoniclabs/sonic/version.gitCommit=$${GIT_COMMIT} \
	                    -X github.com/0xsoniclabs/sonic/version.gitDate=$${GIT_DATE}" \
	    -o build/sonicd-debug \
	    ./cmd/sonicd && \
	    ./build/sonicd-debug version

TAG ?= "latest"
.PHONY: sonic-image
sonic-image:
	docker build \
		--network=host \
		-f ./Dockerfile -t "sonic:$(TAG)" .

.PHONY: test
test:
	go test --timeout 30m -failfast ./...

# Ethereum execution-apis conformance suite (tests/execution_apis).
#   make execution-apis-test                            run against the pinned version
#   make execution-apis-test EXECUTION_APIS_REF=origin/main   try the latest version
# To run against a checkout of your own:
#   EXECUTION_APIS_DIR=/path/to/execution-apis go test ./tests/execution_apis/
EXECUTION_APIS_REPO ?= https://github.com/ethereum/execution-apis.git
EXECUTION_APIS_REF  ?= $(shell cat tests/execution_apis/EXECUTION_APIS_REF)
# The checkout make manages itself. It is deliberately not EXECUTION_APIS_DIR, and
# not taken from the environment: its HEAD is moved to EXECUTION_APIS_REF.
EXECUTION_APIS_CHECKOUT := $(CURDIR)/build/execution-apis

.PHONY: execution-apis execution-apis-test
execution-apis:
	@if [ ! -d "$(EXECUTION_APIS_CHECKOUT)/.git" ]; then \
		git clone --quiet "$(EXECUTION_APIS_REPO)" "$(EXECUTION_APIS_CHECKOUT)"; \
	fi
	git -C "$(EXECUTION_APIS_CHECKOUT)" fetch --quiet origin
	git -C "$(EXECUTION_APIS_CHECKOUT)" checkout --quiet --detach "$(EXECUTION_APIS_REF)"
	@# Only specgen is needed to build openrpc.json; the other tools of the
	@# repository need not compile with this Go version, so their step is skipped.
	cd "$(EXECUTION_APIS_CHECKOUT)/tools" && go build -o specgen ./cmd/specgen
	$(MAKE) -C "$(EXECUTION_APIS_CHECKOUT)" -o tools build

execution-apis-test: execution-apis
	EXECUTION_APIS_DIR="$(EXECUTION_APIS_CHECKOUT)" go test -count=1 -timeout 30m -v ./tests/execution_apis/

.PHONY: coverage
coverage:
	@mkdir -p build ;\
	go test -coverpkg=./... --timeout=30m -failfast -coverprofile=build/coverage.cov ./... && \
	go tool cover -html build/coverage.cov -o build/coverage.html &&\
	echo "Coverage report generated in build/coverage.html"

.PHONY: clean
clean:
	rm -fr ./build/*

.PHONY: license-check
license-check:
	go run ./scripts/license/add_license_header.go --check -dir ./

.PHONY: license-add
license-add:
	go run ./scripts/license/add_license_header.go -dir ./