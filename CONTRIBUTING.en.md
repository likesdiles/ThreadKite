# Contributing to ThreadKite

Use a disposable directory and synthetic conversations. See [SECURITY.md](SECURITY.md) for private reporting.

1. Use Go as specified in go.mod, Node 24 and a compatible Codex CLI. Run `npm --prefix web ci --ignore-scripts` and install Chromium and WebKit with Playwright inside web.
2. Run `make verify`. For desktop handoff and macOS work, run `make verify-native verify-mac-ui`. Relay and worker changes require Docker and `make verify-relay verify-workers`.
3. For Android use Java 21, Kotlin 2.1.21, Android platform 36 and Build Tools 36.0.0. Run `make test-android android`. Use `scripts/android.sh qa` and `python3 scripts/android-smoke.py` on a clean English API 36 emulator with ANDROID_SERIAL set. Never run the fixture on a personal device.
4. Review new paths before adding them to scripts/release-files.txt. Stage the intended changes and run `node scripts/test-release.mjs` and `git diff --cached --check`. Keep build outputs under .local. Only the protected tag workflow should use the official signing certificate.

Describe impact, reproduction, tested platforms and rollback. Mention any changes affecting access controls, signing, workflows or dependencies.
