BIN     := sparkx
VERSION ?= 0.4.0
ARCH    ?= amd64
BINDIR  := bin
DISTDIR := dist
REPO_URL := https://github.com/N-Jangra/Sparkx
VERFLAG := -X github.com/estra/sparkx/internal/server.Version=$(VERSION)
LDFLAGS := -ldflags "$(VERFLAG)"
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

# Android tools; override on the command line or in the environment.
# Phones are arm64 (or older arm). Add android/amd64 for an x86 emulator.
ANDROID_TARGETS  ?= android/arm64,android/arm
ANDROID_HOME     ?= $(HOME)/Android/Sdk
ANDROID_NDK_HOME ?= $(lastword $(sort $(wildcard $(ANDROID_HOME)/ndk/*)))
GOPATHBIN         = $(shell go env GOPATH)/bin

.PHONY: help build run test lint clean cross apk package package-deb package-rpm \
	package-linux package-windows package-macos package-homebrew package-android package-all need-nfpm FORCE

help:
	@echo "make build             binary in $(BINDIR)/"
	@echo "make run               build and run"
	@echo "make test              tests with the race detector"
	@echo "make lint              golangci-lint, if installed"
	@echo "make cross             binaries for every platform in $(BINDIR)/"
	@echo "make apk               Android APK"
	@echo "make package           deb and rpm in $(DISTDIR)/"
	@echo "make package-deb       .deb"
	@echo "make package-rpm       .rpm"
	@echo "make package-linux     .tar.gz"
	@echo "make package-windows   .zip with sparkx.exe"
	@echo "make package-macos     .tar.gz for Intel and Apple silicon"
	@echo "make package-homebrew  formula for the macOS archives"
	@echo "make package-android   .apk (debug-signed)"
	@echo "make package-all       all of the above"
	@echo "make clean             remove build output"
	@echo "Variables: VERSION=$(VERSION)  ARCH=$(ARCH) (amd64 or arm64, for deb/rpm/linux/windows)"

build:
	go build $(LDFLAGS) -o $(BINDIR)/$(BIN) ./cmd/sparkx

run: build
	./$(BINDIR)/$(BIN)

test:
	go test -race -count=1 ./...

lint:
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed, skipping"

# Only files this Makefile creates, with fixed paths.
clean:
	rm -f bin/sparkx bin/sparkx-* bin/windows-*/sparkx.exe dist/sparkx*

# Cross builds: bin/sparkx-<os>-<arch>
$(BINDIR)/$(BIN)-linux-%: FORCE
	CGO_ENABLED=0 GOOS=linux GOARCH=$* go build $(LDFLAGS) -o $@ ./cmd/sparkx

$(BINDIR)/$(BIN)-darwin-%: FORCE
	CGO_ENABLED=0 GOOS=darwin GOARCH=$* go build $(LDFLAGS) -o $@ ./cmd/sparkx

$(BINDIR)/windows-%/$(BIN).exe: FORCE
	CGO_ENABLED=0 GOOS=windows GOARCH=$* go build $(LDFLAGS) -o $@ ./cmd/sparkx

FORCE:

cross: $(addprefix $(BINDIR)/$(BIN)-,$(subst /,-,$(filter-out windows/%,$(PLATFORMS)))) $(BINDIR)/windows-amd64/$(BIN).exe

$(DISTDIR):
	mkdir -p $(DISTDIR)

need-nfpm:
	@PATH="$$PATH:$(GOPATHBIN)" command -v nfpm >/dev/null || \
		(echo "nfpm not installed: go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest" && exit 1)

package-deb: need-nfpm $(BINDIR)/$(BIN)-linux-$(ARCH) | $(DISTDIR)
	PATH="$$PATH:$(GOPATHBIN)" VERSION=$(VERSION) ARCH=$(ARCH) BINARY=$(BINDIR)/$(BIN)-linux-$(ARCH) \
		nfpm package --packager deb --target $(DISTDIR)/

package-rpm: need-nfpm $(BINDIR)/$(BIN)-linux-$(ARCH) | $(DISTDIR)
	PATH="$$PATH:$(GOPATHBIN)" VERSION=$(VERSION) ARCH=$(ARCH) BINARY=$(BINDIR)/$(BIN)-linux-$(ARCH) \
		nfpm package --packager rpm --target $(DISTDIR)/

package: package-deb package-rpm

package-linux: $(BINDIR)/$(BIN)-linux-$(ARCH) | $(DISTDIR)
	tar -czf $(DISTDIR)/$(BIN)-$(VERSION)-linux-$(ARCH).tar.gz \
		--transform 's|$(BIN)-linux-$(ARCH)|$(BIN)|' \
		-C $(CURDIR)/$(BINDIR) $(BIN)-linux-$(ARCH) -C $(CURDIR) README.md LICENSE docs/CLI.md

# zip -j stores the files without their folders.
package-windows: $(BINDIR)/windows-$(ARCH)/$(BIN).exe | $(DISTDIR)
	zip -q -j $(DISTDIR)/$(BIN)-$(VERSION)-windows-$(ARCH).zip $< README.md LICENSE docs/CLI.md

package-macos: $(BINDIR)/$(BIN)-darwin-amd64 $(BINDIR)/$(BIN)-darwin-arm64 | $(DISTDIR)
	@for arch in amd64 arm64; do \
		tar -czf $(DISTDIR)/$(BIN)-$(VERSION)-macos-$$arch.tar.gz \
			--transform "s|$(BIN)-darwin-$$arch|$(BIN)|" \
			-C $(CURDIR)/$(BINDIR) $(BIN)-darwin-$$arch -C $(CURDIR) README.md LICENSE docs/CLI.md || exit 1; \
	done

# The formula downloads the macOS archives from the GitHub release v$(VERSION).
package-homebrew: package-macos
	sh packaging/homebrew.sh $(VERSION) $(REPO_URL) $(DISTDIR) > $(DISTDIR)/sparkx.rb

apk:
	@test -d "$(ANDROID_HOME)" || (echo "Android SDK not found; set ANDROID_HOME (see android/README.md)" && exit 1)
	mkdir -p android/app/libs
	PATH="$(GOPATHBIN):$$PATH" ANDROID_HOME="$(ANDROID_HOME)" ANDROID_NDK_HOME="$(ANDROID_NDK_HOME)" \
		gomobile bind -target=$(ANDROID_TARGETS) -androidapi 24 -javapkg=com.estra.sparkx.mobile \
		-trimpath -ldflags "-s -w $(VERFLAG)" -o android/app/libs/sparkx.aar ./mobile
	cd android && ANDROID_HOME="$(ANDROID_HOME)" ./gradlew assembleDebug -q

package-android: apk | $(DISTDIR)
	cp android/app/build/outputs/apk/debug/app-debug.apk $(DISTDIR)/$(BIN)-$(VERSION)-android.apk

package-all: package-deb package-rpm package-linux package-windows package-macos package-homebrew package-android
	@ls -lh $(DISTDIR)
