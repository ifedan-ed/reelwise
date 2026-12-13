# Tests

Every test suite in the repository, with its command (run from the
repository's root) and what it needs. This folder holds the browser
flows (Playwright) against the Go server. The public-copy checks are in
scripts/README.md.

| What | Command | Needs |
|---|---|---|
| Server (Go) | `server/scripts/test.sh` | Docker. It starts a throwaway Postgres and Valkey. See [server/README.md](../server/README.md#testing) |
| Browser flows against the Go server: WebKit as an iPhone, Chromium as an Android phone, and a desktop | `e2e/run.sh` | Docker, ffmpeg (it makes the player's test clip) and Playwright. Set `PLAYWRIGHT_DIR` to a `node_modules` that has it, or run `cd e2e && npm install && npx playwright install webkit chromium` |
| Other browser suites: Reelwise's own libraries, profiles, Up next's next episodes, requests to the fake Radarr and Sonarr (Requested, Downloading, Available, then Play once the import is synced), lists hidden from profiles | `E2E_SUITE=libraries e2e/run.sh`, `E2E_SUITE=profiles e2e/run.sh`, `E2E_SUITE=upnext e2e/run.sh`, `E2E_SUITE=requests e2e/run.sh`, `E2E_SUITE=hidden e2e/run.sh` | The same |
| Phone app: types, lint and unit tests | `cd mobile && npm run typecheck && npm run lint && npm test` | `npm install` in `mobile/` |
| Phone app on a simulator, and the App Store screenshots | `mobile/scripts/e2e.sh` | An Expo token |
| Native iPhone app: its XCTest suites (MovieNightKit also on Linux), then every screen and playback on an iPhone simulator, light and dark | `ios-native-sim` EAS build, then `mobile/scripts/e2e.sh <token-file> .eas/workflows/ios-walk-rerun.yml -F build_id=<id> -F flow=walk -F appearance=light` | An Expo token and the screenshot user's token. See [ios/README.md](../ios/README.md#testing) |
| Seeking in the phone player on an Android emulator and an iPhone simulator (positions after ±10 s and a seek-bar tap, with screenshots) | `mobile/scripts/e2e.sh <token-file> .eas/workflows/seek-walk.yml` (`.maestro/player/seek.yaml`) | An Expo token and the screenshot user's token (`mobile/scripts/test-session.sh`) |
| Android TV app on an Android TV emulator: every screen and playback, Search by remote, coming back where it was left, Home rows' See all and every list in My lists, and (on a release build) sign-in by code, lists, Up next and requests | `TV_WALK_FLOWS="native native-see-all" scripts/tv-android-walk.sh OUT` (the flows in `mobile/.maestro/tv`: `native`, `native-see-all`, `search`, `search-timing`, `mkv`, `office-flac`, `file-fallback`, `crash`, `native-cold-return`), and for the release build `TV_WALK_FLOWS="native-release native-release-extras" scripts/tv-android-walk.sh OUT` (results in `OUT/release`), on GitHub's Android TV emulator, Android 14 or (`TV_WALK_API=30`) Android 11 (`public/.github/workflows/android-tv-walk.yml`) | `gh` signed in to the public repository as its owner and the release age key. It builds the test APK there, and the store-signed release APK in the `release` environment (never uploaded); the script makes and deletes a temporary account per flow. See [tv-android/README.md](../tv-android/README.md#testing) |
| The update server from outside, as a phone: protocol headers, the multipart body, the signature with the app's certificate, every asset's hash in Brotli, gzip and plain | `node mobile/scripts/check-update-server.mjs --url URL --certificate mobile/certs/updates-certificate.crt --keyid main --platform android --channel CHANNEL --runtime RUNTIME` | Node 22 and a published update |
| Kodi add-on, against stand-ins for Kodi's modules | `kodi/tests/run.sh` | Docker. It runs pytest in a throwaway Python image |
