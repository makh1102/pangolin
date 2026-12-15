#!/usr/bin/env bash
# Launches a packaged app with a throwaway profile and checks that its server
# comes up with the UI. Also runs any bundled FFmpeg tools. Transcription needs a
# provider API key, so it is not exercised here.
# Usage: smoke-test.sh <path to the app's executable>
set -euo pipefail

app="$1"
work="$(mktemp -d)"
"$app" --user-data-dir="$work/profile" >"$work/app.log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true; sleep 3; cat "$work/app.log"; rm -rf "$work"' EXIT

url=
for _ in $(seq 60); do
  url="$(sed -n 's/.*listening address=\(http:\/\/[0-9.:]*\).*/\1/p' "$work/app.log")"
  [[ -n "$url" ]] && curl -sf "$url/api/jobs" >/dev/null && break
  sleep 1
done
[[ -n "$url" ]] || { echo "The server did not start" >&2; exit 1; }

page="$(curl -sf "$url/")"
grep -q '<title>Clearword' <<<"$page" || { echo "The UI was not served" >&2; exit 1; }
curl -sf "$url/app.js" >/dev/null

# macOS bundles FFmpeg next to the server.
bin="$(dirname "$app")/../Resources/bin"
if [[ -x "$bin/ffmpeg" ]]; then
  "$bin/ffmpeg" -v error -f lavfi -i sine=duration=2 -b:a 128k "$work/tone.mp3"
  "$bin/ffprobe" -v error -show_entries format=duration -of csv=p=0 "$work/tone.mp3"
fi
echo "Smoke test passed."
