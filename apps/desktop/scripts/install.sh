#!/usr/bin/env bash
# Installs the packaged app for the current user and adds it to the app launcher.
set -euo pipefail

desktop="$(cd "$(dirname "$0")/.." && pwd)"

if [[ "$(uname -s)" == Darwin ]]; then
  # electron-builder writes to dist/mac (Intel) or dist/mac-arm64.
  arch_dir=mac
  [[ "$(uname -m)" != arm64 ]] || arch_dir=mac-arm64
  rm -rf /Applications/Clearword.app
  cp -R "$desktop/dist/$arch_dir/Clearword.app" /Applications/
  echo "Installed Clearword in /Applications."
  exit
fi

data_home="${XDG_DATA_HOME:-$HOME/.local/share}"
target="$data_home/clearword-app"

rm -rf "$target"
mkdir -p "$data_home/applications"
cp -a "$desktop/dist/linux-unpacked" "$target"
cp "$desktop/assets/icon.svg" "$target/icon.svg"

cat > "$data_home/applications/clearword.desktop" <<ENTRY
[Desktop Entry]
Type=Application
Name=Clearword
Comment=Transcribe audio and video
Exec="$target/clearword"
Icon=$target/icon.svg
Terminal=false
Categories=AudioVideo;
StartupWMClass=Clearword
ENTRY

echo "Installed Clearword. Open it from the app launcher."
