# Apps, Android TV, Apple TV and Kodi

| Device | App | Code |
|---|---|---|
| iPhone and iPad | Native, SwiftUI, played with AVPlayer | [`ios/`](https://github.com/ifedan-ed/reelwise/tree/main/ios) |
| Android phones | Expo (React Native), played with mpv | [`mobile/`](https://github.com/ifedan-ed/reelwise/tree/main/mobile) |
| Android TV | Native, Kotlin with Compose for TV, played with Media3 | [`tv-android/`](https://github.com/ifedan-ed/reelwise/tree/main/tv-android) |
| Apple TV | Native, SwiftUI, played with tvOS's own player | [`ios/MovieNightTV`](https://github.com/ifedan-ed/reelwise/tree/main/ios/MovieNightTV) |
| Kodi | An add-on that reports what you watch | [`kodi/`](https://github.com/ifedan-ed/reelwise/tree/main/kodi) |

The iPhone, Apple TV, Android TV and Android phone apps are called Reelwise on screen, as are the website, the Kodi add-on and the Jellyfin plugin. All of them talk only to your Reelwise server. In the iPhone and Android apps, Profile → Signed-in devices lists every phone and TV of the account and signs any of them out; on the website, Profile → Kodi and other players does the same for Kodi. An app's own Sign out also signs its token out on the server. A phone, TV or Kodi sign-in ends after 90 days unused, or a year after it was made. Every app shows "Who's watching?" with the PIN pad on an account with more than one profile ([Profiles](profiles.md)).

The iPhone and Android phone apps report the device's time zone to your server when they start and when they come back to the front (the TV apps don't), so your days, "this year" and digest weeks follow where you are. To keep another zone whatever your devices are set to, pick it in Profile → Time zone; "Automatic (this device)" there follows the device again.

## iPhone and iPad

- Sign in with a username and password, through your sign-in page in a private sheet, or with a code approved on another device.
- "Who's watching?" with the PIN pad, and Switch profile in Profile.
- Home with For You, Movies and Shows, See all on each row, and pull to refresh.
- Search for titles, people or a described plot, with Movies and Shows filters, spelling fixes ("Showing results for ...") and Show more.
- Discover by Movies or Shows, sorted by Popular, Top rated or Newest, with genre filters; Your top rated.
- Title, season and person pages, with the trailer, everyone's ratings and their average.
- Rate from 1 to 10 with a comment; mark watched just now, yesterday or on a date you pick, watched again, or remove a past watch; tick, heart and rate single episodes.
- Watchlist, Favorites and lists: your own and everyone's, starred lists, smart lists, sorting, Copy to my lists, a list on Home, and a new list straight from Add to a list.
- Requests for a film, a season or single episodes, followed to Available; Asked by a kid, answered with Request it or Say no.
- The player: every film as HLS; a seek lands on a keyframe near the second asked for (a 10-second skip on the exact second when that part is loaded); double tap to jump 10 seconds, audio and subtitle tracks, subtitle delay, Download subtitles (machine-translated ones on request), speed, chapters, Skip intro, recap and credits, picture in picture, AirPlay, lock-screen controls, and Up next at the end of an episode.
- Profile: subtitle language and when subtitles show, the weekly, monthly and yearly emails, time zone, Jellyfin, signed-in devices, and Sign in a TV (type the TV's code or scan its QR code).
- Notifications, sent by your server straight to Apple: a request ready to watch, a new episode of a show you watch, a kid asking for a title (answered from the notification with Request it or Say no), and a TV asking to sign in (signed in from the notification). Each kind can be switched off per profile in Profile → Notifications.
- Offline: answers are kept for a week, and changes wait on the phone until your server has them.

Building it yourself needs an Apple Developer account. On a Mac, run `ios/scripts/xcodegen.sh`, open `ios/MovieNight.xcodeproj`, and set your own team, bundle ID (`PRODUCT_BUNDLE_IDENTIFIER` in `ios/project.yml`) and host (`webcredentials:movies.example.com` in `ios/MovieNight/MovieNight.entitlements`). For notifications, make an APNs key for your team and put it in the server's `APNS_*` settings, with your bundle ID as `APNS_TOPIC` ([configuration](configuration.md#notifications)). For password autofill, put your team ID and bundle ID in `APPLE_APP_ID` (`ABCDE12345.com.example.movienight`). Details: [ios/README.md](https://github.com/ifedan-ed/reelwise/blob/main/ios/README.md).

## Android phones

- Sign in with a username and password or through your sign-in page.
- "Who's watching?" with the PIN pad, and Switch profile.
- Home with Up next and your rows, See all on each row.
- Search for titles, people or a described plot, with the AI's best guess when the server has one.
- Discover, title and season pages, person pages, Watchlist, Favorites and Ratings.
- Ratings with a comment, and marking something watched on a day you pick.
- Lists: All, Starred, Yours, shared and MDBList lists, smart lists, and the MDBList finder.
- Requests for a film, a whole show, a season or single episodes; a kid's request shows as asked of a grown-up.
- Play in the app's own player (mpv, on Android 8 and later; older phones play on the website): audio and subtitle tracks, subtitle delay and size, Download subtitles, speed, picture fit, chapters, Skip intro and credits, resume, the next episode, and a lock for the screen.
- Profile: subtitles, emails (weekly digest, month and year in review), time zone, Jellyfin, signed-in devices, and Sign in a TV.
- Save offline, on a film's page and on each episode: films and episodes of your [media libraries](self-hosting.md#5-media-libraries), at their own quality or smaller, over Wi-Fi unless you allow mobile data. They are under Profile → Saved on this phone and play without a connection; what you watched reaches your server when the phone is online again. Signing out removes them.
- Old video files (AVI, WMV, DivX, Xvid) play as they are, without your server converting them.
- Offline: changes wait on the phone until your server has them.
- Crash reports through your server, when it has them set up ([configuration](configuration.md#error-reports)).

Signing in: type your server's address on the first screen ("Your Reelwise address"). Where the server has password sign-in on, the app shows username and password fields; otherwise, or with the browser button under them, your sign-in page opens, and after you sign in you confirm "Sign in the app?" and you're back in the app. More in [Sign-in](sign-in.md#in-the-phone-app).

Building it yourself, with no Expo account: a quick APK on your own machine (signed with the debug key),

```sh
cd mobile
npm ci
npx expo prebuild -p android --clean
cd android && ./gradlew assembleRelease   # android/app/build/outputs/apk/release/
```

or a signed one with fastlane: `fastlane android phone` (repository root, `fastlane/Fastfile`) builds
it the way the release workflow does, and `.github/workflows/release.yml` runs it on GitHub's runners
with your keystore in the `release` environment's secrets. Set your own package (`android.package`)
in `mobile/app.json` first. Details: [mobile/README.md](https://github.com/ifedan-ed/reelwise/blob/main/mobile/README.md).

### Over-the-air updates from your own server

Reelwise serves updates for your builds of the app, with the Expo
Updates protocol, so a JavaScript change reaches phones without a new
build and without Expo's update service. Every update is signed with your
key, and the app runs only updates that verify with the certificate built
into it.

1. Make a key and a certificate, and keep the key out of the repository:
   `npx expo-updates codesigning:generate --key-output-directory ~/mn-keys --certificate-output-directory certs --certificate-validity-duration-years 15 --certificate-common-name "My Reelwise"`.
2. In `mobile/app.json`, under `expo.updates`, set `url` to
   `https://<your server>/updates/manifest`, `codeSigningCertificate` to
   `./certs/certificate.pem` and `codeSigningMetadata` to
   `{"keyid": "main", "alg": "rsa-v1_5-sha256"}`, then build. The build
   sends its channel with every update request: the fastlane phone lane writes the `channel` you
   give it into the manifest after prebuild (`fastlane android phone channel:preview ...`).
3. Publish from `mobile/`:
   `scripts/publish-update.sh --stack /path/to/movienight --key ~/mn-keys/private-key.pem --channel preview --platform android --message "what changed"`.
   Until a phone with the build has asked once, add `--unseen-ok`.
   `docker compose exec api admin updates list` shows what is published
   and what phones ask for, and `--rollback` takes a bad update back.

## Android TV

- Sign in with a code, as with Jellyfin's Quick Connect, or with a username and password.
- Home with a spotlight on the focused title over rows of posters, Movies and Shows, My lists, and Profile.
- Search with its own on-screen keyboard. The D-pad moves between the keys and the results as you type, and Back works without pressing search.
- Describe a film into the remote's microphone and, with an AI endpoint set up, a "Best guess" row names it once the normal results are on screen.
- Back returns where you were: each row keeps its place, and the player resumes at the same second, even after Android has closed the app.
- Title pages with seasons and episodes, Start over, and More like this. Moving up to the buttons scrolls the page to its top.
- Favourites, Watchlist and your own lists, with Add to list and New list.
- Requests for a film, a whole season or single episodes.
- Profile with what you watched lately and your requests, and "Who's watching?" with the PIN pad.
- The player: audio and subtitle tracks, Download subtitles, subtitle delay, chapters, speed, an info screen, and Up next at the end of an episode. The remote's play, pause and skip keys work, and so does the Google Assistant.

Ratings, comments, settings and kids' requests are done on the website or the phone.

Signing in: the first time, the TV asks for your server's address ("Reelwise address", https only). It then shows a code, like `ABCD-2345`, and a QR code. Scan the QR code with a phone signed in to the website and press Sign in, or type the code on the website at `/link` (Profile → Sign in a TV) or in a phone app (Profile → Sign in a TV). The TV signs in to that account a few seconds later. A code lasts 5 minutes and works once; the TV shows a new one by itself. A TV that was signed in before names that account when it asks for a code, so the account's iPhones get the "TV asking to sign in" notification.

Building it yourself (JDK 17 and the Android SDK):

```sh
cd tv-android
./gradlew assembleRelease -PtvApplicationId=com.example.movienight.tv
```

Without the `MN_TV_KEYSTORE`, `MN_TV_KEYSTORE_PASSWORD`, `MN_TV_KEY_ALIAS` and `MN_TV_KEY_PASSWORD` environment variables the APK is signed with the debug key. Install it on the TV with `adb install`. Details: [tv-android/README.md](https://github.com/ifedan-ed/reelwise/blob/main/tv-android/README.md).

## Apple TV

- Sign in with a code and its QR code, or with a username and password.
- "Who's watching?" with the PIN pad, and Switch Profile.
- Home with the focused title's picture behind the rows; Movies and Shows, each with a Browse grid sorted and filtered by genre; Search with tvOS's own keyboard and spelling fixes; My lists with your ratings and requests; and Profile with what you watched lately and your requests.
- Describe a film with the Siri Remote's dictation and, with an AI endpoint set up, a "Best Guess" row names it once the normal results are on screen.
- Title, season and person pages; Watchlist, Favorite, Add to list; requests for a film, a season or one episode.
- tvOS's own player, with Reelwise's Subtitles menu (tracks, subtitles found online, the delay, Download subtitles), audio for a converted stream, speed, chapters, an info panel with the cast, Skip intro and recap, Next Episode, and Up next at the end of an episode. The TV switches to the film's frame rate and dynamic range.

Ratings, marking watched, settings and kids' requests are done on the website or the phone.

It is the tvOS side of the iPhone app (the same bundle id and App Store app). Signing in works as on Android TV below the address step.

Getting it: Reelwise for Apple TV is on the App Store, [apps.apple.com/app/reelwise/id6819115915](https://apps.apple.com/app/reelwise/id6819115915). Install it on the Apple TV from the App Store app (search Reelwise) and type your own server's address when it asks. The iPhone app is not on the App Store yet; build it yourself as above.

Building it yourself: on a Mac with Xcode, `ios/scripts/xcodegen.sh`, then open `ios/MovieNight.xcodeproj` and run the `MovieNightTV` scheme on an Apple TV or its simulator, with your own team and bundle id in `ios/project.yml`.

## Kodi

The Reelwise add-on puts what you finish in Kodi into your history.

1. Kodi: Settings → System → Add-ons → Unknown sources on.
2. Settings → File manager → Add source: `https://<your movie night>/kodi/`, named Reelwise.
3. Settings → Add-ons → Install from zip file → Reelwise → the zip.
4. In the add-on's settings, set Reelwise address to your address, then choose Connect to Reelwise: it shows a code like `ABCD-2345` for 10 minutes. Type it on the website in Profile → Kodi and other players → Connect a Kodi (or at `/link`).

It reports a film or episode once 85% has played (Count it as watched after, 50% to 100%), never anything under 5 minutes, and keeps reports that can't be sent until your server is back, trying again every 5 minutes. A title is matched by its TMDB, IMDb or TheTVDB id, or by name for items in Kodi's own library; a stream or home video with none of them is not reported. A notice shows on the TV when something is added (it can be switched off), and when the add-on was signed out it says why. It plays nothing itself.

## Other apps

Profile → Kodi and other players → Other apps makes a personal token. Anything can then report a watch:

```http
POST /api/v1/scrobble
Authorization: Bearer mn_…
Content-Type: application/json

{"media_type": "movie", "tmdb_id": 603, "source": "kodi", "ref": "<your id for this play>"}
```

An episode is `{"media_type": "episode", "tmdb_id": 1399, "season": 1, "episode": 2}` (the show's id). `imdb_id`, `tvdb_id`, `title` and `watched_at` are accepted too. New token in the same place replaces the old one, and Turn off ends it.
