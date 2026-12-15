#!/usr/bin/env bash
# Launches a packaged app with a throwaway profile and transcribes a sample clip
# with local Whisper. Usage: smoke-test.sh <path to the app's executable>
set -euo pipefail

app="$1"
desktop="$(cd "$(dirname "$0")/.." && pwd)"
sample="$desktop/.cache/whisper.cpp/samples/jfk.wav"
work="$(mktemp -d)"
"$app" --user-data-dir="$work/profile" >"$work/app.log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true; sleep 3; cat "$work/app.log"; rm -rf "$work"' EXIT

# Wait for this run's Whisper server, which starts after the model download.
whisper=
for _ in $(seq 300); do
  port="$(ps -Awwo args | grep '[w]hisper-server ' | grep -F "$work/profile" | sed -n 's/.*--port \([0-9]*\).*/\1/p' | head -1 || true)"
  if [[ -n "$port" ]] && curl -sf "http://127.0.0.1:$port/health" >/dev/null; then whisper=ready; break; fi
  sleep 1
done
[[ -n "$whisper" ]] || { echo "Whisper did not start" >&2; exit 1; }

url="$(sed -n 's/.*listening address=\(http:\/\/[0-9.:]*\).*/\1/p' "$work/app.log")"
curl -sf -X POST "$url/api/config" -d '{"provider":"local","model":"whisper.cpp-base","language":"en"}' >/dev/null
created="$(curl -sf -X POST "$url/api/v1/transcriptions" -H 'X-Filename: jfk.wav' --data-binary "@$sample")"
id="$(sed -n 's/.*"id":"\([0-9a-f]*\)".*/\1/p' <<<"$created")"

for _ in $(seq 120); do
  jobs="$(curl -sf "$url/api/jobs")"
  if grep -q '"status":"complete"' <<<"$jobs"; then
    job="$(curl -sf "$url/api/v1/transcriptions/$id?detail=1")"
    grep -qi 'your country' <<<"$job" || { echo "Unexpected transcript: $job" >&2; exit 1; }
    echo "Smoke test passed."
    exit 0
  fi
  if grep -q '"status":"error"' <<<"$jobs"; then break; fi
  sleep 1
done
echo "Transcription failed: $jobs" >&2
exit 1
