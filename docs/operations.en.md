# Deploy and recover ThreadKite

## Set up one computer

Download the archive for your operating system and CPU. Compare its SHA-256 to the release checksum before extracting it. On Apple Silicon, open Install.command and launch ThreadKite from Applications. On Linux or Windows, sign in to the Codex CLI first. Run install-linux.sh or install-windows.ps1 as your regular desktop user. Choose a dedicated project directory. Keep the service on your local network unless you have configured a trusted HTTPS endpoint.

Start on the same private network. Use the invitation from the computer and check the exact hostname before scanning. Use a new invitation for each device. Keep pairing links out of tickets, screenshots and logs. If you deploy a relay, use the supplied setup script, keep the relay credential on the host and allow WebSocket upgrades. Do not expose the Codex control socket. Disable previews when finished.

## Android notifications

Install the signed APK over the existing app. Enable background reception for each computer and allow notifications. Use the built-in approval test and inspect the Android notification category, volume, vibration, Do Not Disturb and vendor battery settings. The connection indicator is silent by design. A successful system submission does not confirm sound, vibration or that a person saw it.

Smart mode reduces idle traffic when the screen is off. Real-time mode retries more often. Battery saver can wait up to five minutes after repeated failures. Change networks or reconnect manually to retry sooner. HTTPS fallback still receives events. Temporary access denial can indicate a proxy error or clock skew. Check both clocks and the proxy before pairing again. Explicit revocation requires a new invitation. Keep external delivery in parallel for critical work.

## Privacy

The computer retains local pairing records and a bounded notification journal with identifiers, times, event types and scope. A delayed external fallback references this journal. The phone stores encrypted pairing data and recent reminders per station. Review the diagnostic preview before sharing. The system notification shade, enabled integrations and shared files may expose information outside the app. Revoke a lost device from the computer.

## Upgrade and rollback

Finish uploads before updating. Save the prior archive and retain the local profile. Check the release asset and its SHA-256, then install over the existing version. Android verifies the package name, signature, digest and increasing version before opening the system installer. Pause and resume the same download within a day. Never uninstall to fix a signature mismatch.

On macOS quit the menu app, copy the installer backup previous.app back to Applications as ThreadKite.app and reopen it. On Windows or Linux stop the user service with the installer stop option, reinstall the previous archive and start the service. Confirm the project list, pairing and notification settings after restarting. Android normally blocks downgrades. Keep the newer client and roll forward with a signed fix to retain data.
