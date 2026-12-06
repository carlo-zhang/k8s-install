GO ?= go
GOOS ?= linux
GOARCH ?= amd64
VERSION ?= dev

.PHONY: build test verify clean offline-plan

build:
	mkdir -p dist
	printf '%s' '$(VERSION)' > pkg/version/version
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) $(GO) build -trimpath -ldflags='-s -w' -o dist/k8s-install ./main.go

test:
	$(GO) test ./pkg/cmddef ./pkg/config ./pkg/feature ./pkg/utils

verify: test
	bash -n hack/build-airgap-bundle.sh
	$(GO) build -o /tmp/k8s-install ./main.go

offline-plan:
	hack/build-airgap-bundle.sh --plan-only

clean:
	rm -rf dist output
