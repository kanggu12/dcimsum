# Everyday tasks, for CI and for a machine with Go, Node.js and shellcheck. CI runs `make check`.
# The scripts in scripts/ do the same work in throwaway containers, with Docker only.

STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
GOVULNCHECK := golang.org/x/vuln/cmd/govulncheck@v1.9.0
GORELEASER := github.com/goreleaser/goreleaser/v2@v2.19.0

# The tests that need something running beside them: the lab, real sshd servers, a NetBox, an openDCIM.
# Vetted and linted with the rest, so that they still build; run by their own scripts.
TAGS := lab,ssh,netbox,opendcim,vault,sso,messenger,jira

.PHONY: build web check fmt tidy vet lint test webcheck throwaway vuln notices badges snapshot clean

## build: the web pages, then the binary with them in it, in dist/
build: web
	CGO_ENABLED=0 go build -trimpath -o dist/dcimsum ./cmd/dcimsum

## web: the web pages, built into internal/webui/dist for the binary to embed
# The API types are generated from api/openapi.json first: the pages are type-checked against
# the API this binary serves. The folder keeps its .gitkeep, which lets Go build without pages.
web:
	cd web && npm ci --no-audit --no-fund && npm run gen && npm run typecheck && npm run build
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
	cp -R web/dist/. internal/webui/dist/

## check: everything CI checks before a change goes in
check: fmt tidy vet lint test webcheck

fmt:
	@out=$$(gofmt -l *.go cmd internal examples scripts); if [ -n "$$out" ]; then echo "not gofmt'ed:"; echo "$$out"; exit 1; fi

# go.mod and go.sum name what the code uses, and nothing is changed here.
tidy:
	go mod tidy -diff

# A 32-bit machine too, which has no release but where go install builds.
vet:
	go vet ./...
	go vet -tags $(TAGS) ./...
	GOARCH=386 go vet ./...
# The server of the demo in a browser, and with it whatever else is built for one.
	GOOS=js GOARCH=wasm go vet ./cmd/dcimsum-demo
# Where a template is carried out, methods are called by their names: the linker keeps every method there is
# then, and the binary grows by a quarter. The SAML library has templates for forms that dcimsum does not send, which
# the linker leaves out, so it is the binary that is looked at and not what is imported.
	CGO_ENABLED=0 go build -o build/vetted ./cmd/dcimsum
	@if go tool nm build/vetted | grep -m1 'text/template\.(\*state)'; then echo "the binary carries out templates (text/template)"; exit 1; fi

lint:
	GOBIN=$(CURDIR)/build/tools go install $(STATICCHECK)
	build/tools/staticcheck ./...
	build/tools/staticcheck -tags $(TAGS) ./...
	shellcheck scripts/*.sh test/*.sh lab/bmc/ipmi/*.sh lab/slurm/*.sh

# SQLite itself and the C library under it, which are C made into Go, go without the race detector: they are not
# for the tests here to look into, and take nine tenths of their time with it.
NORACE = -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc=-race=false -gcflags=modernc.org/memory=-race=false
test:
	go test -race $(NORACE) -timeout 60m -count=1 ./...

# The web app's type check and unit tests, against API types generated afresh.
webcheck:
	cd web && npm ci --no-audit --no-fund && npm run gen && npm run typecheck && npm run lint && npm test

## throwaway: the Go tests on a copy of the repository, in a container that is gone after
throwaway:
	sh scripts/throwaway.sh

## vuln: known vulnerabilities in the code paths the program reaches
vuln:
	go run $(GOVULNCHECK) ./...

## notices: docs/THIRD_PARTY_NOTICES.md from what a release is built from
notices:
	cd web && npm ci --no-audit --no-fund
	go run ./scripts/notices

## badges: the README's badges and install commands, for the newest release in CHANGELOG.md
badges:
	sh scripts/badges.sh

## snapshot: a local release build in dist/, as the release workflow makes it
# goreleaser needs a newer Go than dcimsum may. Run with go run, it would pass that Go on to the
# build of dcimsum, so it is installed on its own first and dcimsum is built with the Go this
# repository asks for, as in CI. GOTOOLCHAIN=auto lets go fetch the Go goreleaser needs where
# it is set to local, as in Go's container images. SNAPSHOT_FLAGS adds flags, such as
# --skip=docker.
snapshot:
	GOBIN=$(CURDIR)/build/tools GOTOOLCHAIN=auto go install $(GORELEASER)
	build/tools/goreleaser release --snapshot --clean --config .github/goreleaser.yaml $(SNAPSHOT_FLAGS)

clean:
	rm -rf dist build web/dist
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
