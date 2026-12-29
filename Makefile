ifneq (,$(wildcard .local/browsers))
export PLAYWRIGHT_BROWSERS_PATH ?= $(CURDIR)/.local/browsers
endif

.PHONY: build check verify lab
build:
	npm --prefix web run build
	npm --prefix web run desktop
	go build -tags webui -o .local/threadline ./cmd/threadline
check:
	npm --prefix web run build
	go vet ./...
	go vet -tags webui ./...
	go test -race ./...
verify: build
	go vet ./...
	go vet -tags webui ./...
	THREADLINE_LIVE=1 go test -race -count=1 ./...
	npm --prefix web test
lab: build
	.local/threadline -lab

.PHONY: portable windows windows-setup package relay-check android test-android
portable: build
	./scripts/portable.sh

# Standalone GUI previews. Keep the full portable distribution (including
# legacy CLI tools and optional Android package) separate from these files.
windows:
	npm --prefix web run build
	npm --prefix web run desktop
	@set -eu; for arch in amd64 arm64; do \
		export GOOS=windows GOARCH=$$arch CGO_ENABLED=0; \
		dir=.local/windows/$$arch; mkdir -p "$$dir"; \
		go build -tags webui,desktop,production -trimpath -ldflags="-s -w -H windowsgui" -o "$$dir/ThreadKite.exe" ./cmd/threadline; \
		THREADKITE_PANEL_NOTICES=1 node scripts/notices.mjs > "$$dir/THIRD_PARTY_NOTICES.txt"; \
		cp LICENSE "$$dir/"; \
		(cd "$$dir" && shasum -a 256 ThreadKite.exe > ThreadKite.exe.sha256 && shasum -a 256 -c ThreadKite.exe.sha256 && \
			zip -Xq - ThreadKite.exe ThreadKite.exe.sha256 LICENSE THIRD_PARTY_NOTICES.txt > "../ThreadKite-windows-$$arch.zip"); \
		(cd .local/windows && unzip -tq "ThreadKite-windows-$$arch.zip" && shasum -a 256 "ThreadKite-windows-$$arch.zip" > "ThreadKite-windows-$$arch.zip.sha256"); \
	done

windows-setup: windows
	./scripts/windows-setup.sh preview

test-android:
	./scripts/test-android.sh
android:
	./scripts/android.sh
package: build
	./scripts/package.sh
	./scripts/source.sh
relay-check:
	DESK_HOST=desk.example.com THREADLINE_RELAY_KEY=compose-validation-placeholder-only docker compose -f deploy/compose.yaml config --quiet

.PHONY: verify-relay
verify-relay: build
	./scripts/verify-relay.sh

.PHONY: verify-workers
verify-workers:
	./scripts/verify-workers.sh

.PHONY: verify-mac-ui
verify-mac-ui:
	./scripts/verify-mac-ui.sh

.PHONY: verify-native
verify-native: build
	@test "$$(uname -s)" = Darwin || { echo 'Requires macOS with the supported ChatGPT.app'; exit 1; }
	go vet -tags nativeqa ./internal/codex
	THREADLINE_NATIVE=1 go test -race -count=1 -tags nativeqa -timeout 150s -v ./internal/codex -run '^TestNativeDesktopHandoff$$'

.PHONY: verify-all
verify-all:
	$(MAKE) verify
	$(MAKE) verify-mac-ui
	$(MAKE) verify-native
	$(MAKE) relay-check verify-relay verify-workers
	$(MAKE) package
	./scripts/verify-package.sh

# A maintainer build must never create a replacement key or silently omit Android.
.PHONY: release
release: export THREADKITE_OFFICIAL=1
release: export THREADKITE_REQUIRE_APK=1
release:
	$(MAKE) test-android android
	$(MAKE) package
	./scripts/verify-package.sh
	./scripts/portable.sh
	./scripts/windows-setup.sh packaged
	./scripts/verify-release.sh
