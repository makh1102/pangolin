#!/usr/bin/env bash
# Builds everything the desktop app ships: the web UI and the Go backend.
set -euo pipefail

desktop="$(cd "$(dirname "$0")/.." && pwd)"
root="$(cd "$desktop/../.." && pwd)"
os="$(uname -s)"
tools=(go)
# macOS bundles FFmpeg from npm; Linux uses the system's.
[[ "$os" == Darwin ]] || tools+=(ffmpeg ffprobe)
for tool in "${tools[@]}"; do
  command -v "$tool" >/dev/null || { echo "Missing required tool: $tool" >&2; exit 1; }
done

mkdir -p "$desktop/resources/bin" "$desktop/resources/web"

(cd "$root" && npx nx run frontend:build)
cp "$root"/apps/frontend/web/{index.html,app.js,app.css,openapi.json} "$desktop/resources/web/"

(cd "$root/apps/backend" && CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$desktop/resources/bin/clearword" ./cmd/clearword)

if [[ "$os" == Darwin ]]; then
  # ffmpeg-static downloads its binary in an install script, which npm may skip.
  [[ -x "$desktop/node_modules/ffmpeg-static/ffmpeg" ]] ||
    (cd "$desktop/node_modules/ffmpeg-static" && node install.js)
  cp "$desktop/node_modules/ffmpeg-static/ffmpeg" "$desktop/resources/bin/ffmpeg"
  ffprobe="$(cd "$desktop" && node -p "require('@ffprobe-installer/ffprobe').path")"
  cp "$ffprobe" "$desktop/resources/bin/ffprobe"
  chmod +x "$desktop/resources/bin/ffmpeg" "$desktop/resources/bin/ffprobe"
fi
