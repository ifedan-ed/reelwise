#!/bin/bash
# tv-android/scripts/walk.sh APK OUT FLOW...
#
# The Android TV walkthrough's steps on the emulator, for the workflow
# .github/workflows/android-tv-walk.yml (the emulator action runs each line
# of its script on its own, so the steps live here): installs the APK (the
# test build, or the release build for the native-release flows) and runs
# each named flow of mobile/.maestro/tv in turn. Every flow runs,
# even after one failed. OUT gets:
#
#   result.txt     one line per flow, "<flow> exit=<code>"
#   <flow>.log     Maestro's output
#   maestro/<flow> Maestro's own results (report.xml, the screen at each
#                  failed step, the screen hierarchy)
#   shots/         every takeScreenshot picture, by its name
#   logcat.txt     the emulator's log (the player's mn-sync and mn-play
#                  lines, the search's mn-search lines)
#
# Each flow signs in as a test account of its own (what one flow leaves
# behind, such as Up next after a film, would change the next one's Home),
# found by the flow's name in one of two files:
#
#   TOKENS    "<flow> <device token>" lines: a test build's flows sign in
#             by link, with the token as MAESTRO_E2E_ACCESS and
#             MAESTRO_SERVER (the server's address, URL-encoded);
#   ACCOUNTS  "<flow> <username> <password>" lines: a release build's flows
#             (native-release*) sign in as a TV is set up, the address
#             typed (MAESTRO_HOST, the server's host name) and the code
#             entered with the account's password (MAESTRO_TV_USER,
#             MAESTRO_TV_PASSWORD).
#
# Either file may be missing when no flow needs it; a flow found in
# neither fails (exit=2).
#
# APP_ID, when set, is the APK's package where it is not the flows' appId:
# the release APK carries the install's own id (MN_APP_ID), while the
# public copy's flows name com.example.movienight. The flows are then
# walked from a copy with every appId line set to it (subflows too, whose
# launchApp and killApp use their own appId).
#
# An emulator that has just booted can still drop off adb for a moment, so
# this waits until Android says it has booted, and runs a flow a second
# time only when the first try lost the device, never when the app failed.
set -uo pipefail
apk="${1:?the APK}" out="${2:?the output folder}"
shift 2
[ "$#" -gt 0 ] || { echo "name at least one flow" >&2; exit 2; }
# Two files, one or both: each needs its own address setting.
[ -n "${TOKENS:-}${ACCOUNTS:-}" ] || { echo "set TOKENS, ACCOUNTS or both" >&2; exit 2; }
[ -z "${TOKENS:-}" ] || : "${MAESTRO_SERVER:?MAESTRO_SERVER must be set with TOKENS}"
[ -z "${ACCOUNTS:-}" ] || : "${MAESTRO_HOST:?MAESTRO_HOST must be set with ACCOUNTS}"
flows="$(cd "$(dirname "$0")/../../mobile/.maestro/tv" && pwd)"
if [ -n "${APP_ID:-}" ]; then
  case "$APP_ID" in *[!A-Za-z0-9._]*) echo "APP_ID: a package name" >&2; exit 2 ;; esac
  copy="$(mktemp -d)/tv"
  cp -a "$flows" "$copy"
  sed -i "s/^appId: .*/appId: $APP_ID/" "$copy"/*.yaml
  flows="$copy"
fi
mkdir -p "$out/shots" "$out/maestro"
out="$(cd "$out" && pwd)"

booted() {
  adb wait-for-device
  for _ in $(seq 1 90); do
    [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ] && return 0
    sleep 2
  done
  echo "the emulator did not finish booting" >&2; return 1
}

booted || { echo "boot exit=1" > "$out/result.txt"; exit 0; }
adb install -r "$apk" || { booted && adb install -r "$apk"; } || { echo "install exit=1" > "$out/result.txt"; exit 0; }
adb logcat -c || true
# Android 11's TV image keeps the keyboard the address field opened at
# launch over the player and hands it the remote's keys, so every later
# key press is lost. The flows enter nothing by keyboard on a test build
# (the sign-in is a link), so the on-screen keyboards are switched off
# there; Android 12 and later close it by themselves.
if [ "$(adb shell getprop ro.build.version.sdk | tr -d '\r')" -le 30 ]; then
  # The keyboard app itself is turned off: disabling only its input method
  # does not hold, as the system brings its one keyboard straight back.
  for pkg in $(adb shell pm list packages | tr -d '\r' | sed -n 's/^package://p' | grep -iE 'inputmethod|leanback\.ime|\.ime$'); do
    echo "keyboard app off: $pkg"; adb shell pm disable-user --user 0 "$pkg" || true
  done
  adb shell settings put secure show_ime_with_hard_keyboard 0 || true
fi
: > "$out/result.txt"

for flow in "$@"; do
  case "$flow" in *[!a-z0-9-]*) echo "$flow: flow names are lower-case letters, digits and dashes" >&2; echo "$flow exit=2" >> "$out/result.txt"; continue ;; esac
  [ -f "$flows/$flow.yaml" ] || { echo "$flow exit=2 (no such flow)" >> "$out/result.txt"; continue; }
  # The flow's sign-in, as maestro -e settings (an array: a password may
  # hold anything awk prints, and nothing of it goes through the shell).
  signin=()
  token=$(awk -v f="$flow" '$1 == f { print $2 }' "${TOKENS:-/dev/null}")
  user=$(awk -v f="$flow" '$1 == f { print $2 }' "${ACCOUNTS:-/dev/null}")
  if [ -n "$token" ]; then
    signin=(-e "MAESTRO_E2E_ACCESS=$token" -e "MAESTRO_SERVER=$MAESTRO_SERVER")
  elif [ -n "$user" ]; then
    password=$(awk -v f="$flow" '$1 == f { print $3 }' "$ACCOUNTS")
    signin=(-e "MAESTRO_TV_USER=$user" -e "MAESTRO_TV_PASSWORD=$password" -e "MAESTRO_HOST=$MAESTRO_HOST")
  else
    echo "$flow exit=2 (no token or account)" >> "$out/result.txt"; continue
  fi
  code=1
  for try in 1 2; do
    dir="$out/maestro/$flow"
    rm -rf "$dir"; mkdir -p "$dir"
    # takeScreenshot writes into the folder Maestro runs from: the flow's
    # own folder for each run, so the pictures are found and moved below.
    (cd "$dir" && maestro test "${signin[@]}" \
      "$flows/$flow.yaml" --test-output-dir "$dir" --format junit --output "$dir/report.xml") > "$out/$flow.log" 2>&1
    code=$?
    [ "$code" = 0 ] && break
    grep -qs "device offline\|device not found\|closed" "$out/$flow.log" || break
    echo "$flow: try $try lost the device; once more" >&2
    booted || break
  done
  echo "$flow exit=$code" >> "$out/result.txt"
  # Maestro keeps each takeScreenshot picture under its results
  # (<run>/<flow>/takeScreenshot/<name>.png); its own step pictures (the
  # screen at a failed step) stay there too.
  find "$out/maestro/$flow" -path '*/takeScreenshot/*' -name '*.png' -exec cp -f {} "$out/shots/" \; 2>/dev/null || true
done

adb logcat -d -v time > "$out/logcat.txt" 2>/dev/null || true
cat "$out/result.txt"
exit 0
