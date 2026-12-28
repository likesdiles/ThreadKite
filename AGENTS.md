# AGENTS.md

Instructions for coding agents and contributors working in the ThreadKite repository.

## Prerequisites

- **Go**: version specified in `go.mod`
- **Node.js**: Node 24 (`npm --prefix web ci --ignore-scripts`)
- **Codex CLI** (required for `make verify` and lab/package smoke tests): `npm install --global @openai/codex@0.180.0`
- **Playwright browsers** (required for `make verify`):
  - Linux: `(cd web && npx playwright install --with-deps chromium webkit)`
  - macOS: `(cd web && npx playwright install chromium webkit)`
- **macOS UI checks** (`make verify-mac-ui`): Apple Silicon macOS with Xcode Command Line Tools (`xcrun swiftc`)

## Local Verification Commands

Run these from the repository root to match CI (`.github/workflows/release.yml`):

- **Fast core checks** (web typecheck + build, `go vet` for both default and `-tags webui`, Go race tests):
  ```sh
  make check
  ```
- **Full Ubuntu/cross-platform verification** (matches the CI `verify` job: builds `web` + `-tags webui` binary, runs `go vet ./...` and `go vet -tags webui ./...`, runs `THREADLINE_LIVE=1 go test -race -count=1 ./...`, and runs the Playwright Chromium + WebKit suite):
  ```sh
  CI_WEB_WORKERS=2 make verify
  ```
  On Linux, the macOS-only `TestLocalIdleAssertion` in `cmd/threadline/energy_test.go` skips cleanly while all cross-platform `THREADLINE_LIVE=1` tests run.
- **macOS menu bar UI verification** (matches the CI `mac` job on `macos-15`: compiles `macos/*.swift` and runs `scripts/verify-mac-ui.sh`):
  ```sh
  make verify-mac-ui
  ```

## Additional Targeted Checks

- **Release file manifest** (run after staging any added or removed tracked files; update `scripts/release-files.txt` to match `git ls-files --cached`):
  ```sh
  node scripts/test-release.mjs
  git diff --cached --check
  ```
- **Relay & worker checks** (requires Docker):
  ```sh
  make relay-check verify-relay verify-workers
  ```
- **Android unit tests & APK build** (requires Java 21, Kotlin 2.1.21, Android SDK Platform 36, Build Tools 36.0.0):
  ```sh
  make test-android android
  ```

## Conventions

- Keep build artifacts and temporary outputs under `.local/` (gitignored).
- Never commit secrets, `.env` files, signing keys, certificates, or `.sqlite` / `.db` files.
- Keep `.github/workflows/release.yml` path and name unchanged because tagged releases query GitHub Actions for passing `release.yml` runs on `main`.
