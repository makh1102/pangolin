#!/usr/bin/env bash
# Builds everything the desktop app ships: the web UI, the Go backend and
# whisper.cpp's server.
set -euo pipefail

desktop="$(cd "$(dirname "$0")/.." && pwd)"
root="$(cd "$desktop/../.." && pwd)"
# Same whisper.cpp commit as the image in docker-compose.yml.
whisper_commit=c62adfbd1ecdaea9e295c72d672992514a2d887c
whisper="$desktop/.cache/whisper.cpp"

os="$(uname -s)"
tools=(go cmake git)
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

if [[ ! -x "$desktop/resources/bin/whisper-server" ]]; then
  if [[ ! -d "$whisper/.git" ]]; then
    git init -q "$whisper"
    git -C "$whisper" remote add origin https://github.com/ggml-org/whisper.cpp
  fi
  git -C "$whisper" fetch -q --depth 1 origin "$whisper_commit"
  git -C "$whisper" checkout -q "$whisper_commit"
  flags=(-DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF)
  if [[ "$os" == Darwin ]]; then
    # Portable across Macs: no tuning for the build machine, no extra libraries.
    flags+=(-DGGML_NATIVE=OFF -DGGML_OPENMP=OFF -DGGML_METAL_EMBED_LIBRARY=ON -DCMAKE_OSX_DEPLOYMENT_TARGET=13.3)
  fi
  cmake -S "$whisper" -B "$whisper/build" "${flags[@]}"
  cmake --build "$whisper/build" --target whisper-server --parallel
  cp "$whisper/build/bin/whisper-server" "$desktop/resources/bin/"
fi
