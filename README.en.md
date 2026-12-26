# ThreadKite

[中文](README.md) · [Latest release](https://github.com/likesdiles/ThreadKite/releases/latest) · [Contributing](CONTRIBUTING.en.md)

Use your phone to review Codex requests, continue conversations, transfer files and preview a local web app. Your computer runs Codex and keeps its existing provider credentials. ThreadKite provides a macOS menu app, Linux and Windows agents, a mobile web interface and an Android client.

## Connect

1. Install the matching desktop package and verify its SHA-256 file. Keep Codex running under your own account. Start with a private project you control.
2. Choose a trusted HTTPS endpoint. For a private network or your own relay, see the [deployment guide in Chinese](docs/deploy.md). No public relay account is included.
3. Create a short-lived invitation on the computer. On Android 9 or later, install the signed APK and scan the code. Check the hostname before pairing. A browser can also open the invitation.
4. Enable background notifications per computer. Open the sound settings to test individual categories. Keep parallel external delivery enabled for critical work. Optional Android-first delivery delays approvals for one minute and questions for two minutes while an owner phone is available.

[Watch the Android notification demo](docs/screens/android-demo.mp4) · [Deployment, privacy and recovery](docs/operations.en.md) · [Android guide in Chinese](docs/android.md)

![Mobile conversation](docs/screens/mobile-markdown.png)

## Access and updates

Owner access includes control of the workstation. Only pair trusted devices. Use separate workers for unrelated users. Never put invitations, webhook URLs, signing keys, private projects or diagnostic archives in public issues. Review the [security policy](SECURITY.md).

Install upgrades over the existing app. Check the [Android certificate fingerprint](android/release-cert.sha256) and the release checksums. The mobile workspace updates with your computer. Native features require the corresponding APK. Android always asks for confirmation before installation through the in-app updater.

## Community

ThreadKite is shared and discussed in the [LINUX DO community](https://linux.do). Thanks to community members for their feedback and suggestions. Issues and pull requests on GitHub are also welcome.

Released under the [Apache License 2.0](LICENSE).
