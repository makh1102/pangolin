# Clearword

Local transcription workspace.

## Requirements

Go 1.21+, Node.js with npm, [Just](https://just.systems/), Docker, and FFmpeg with `ffprobe`.

## Commands

```sh
# Install workspace dependencies (once).
just setup

# Build the frontend and run the app locally.
just run

# Build and run with Docker Compose.
just docker-up

# Follow Docker Compose logs.
just docker-logs

# Stop Docker Compose and keep its data.
just docker-down

# Build the frontend only.
just build-frontend
```

## Desktop app (Linux and macOS)

Clearword also runs as an Electron app, without Docker or a browser. Building it needs Go and Node.js, plus FFmpeg on Linux.

```sh
just setup            # once
just desktop          # run from the repository
just desktop-install  # install Clearword on this computer
just desktop-dmg      # macOS: build a .dmg installer
```

The app keeps settings, history and audio in `~/.config/Clearword` (macOS: `~/Library/Application Support/Clearword`), separate from the Docker volumes. The Linux build uses the system's FFmpeg. The macOS build bundles FFmpeg and runs on macOS 13.3 or newer, on Macs with the same kind of processor.

### macOS installer

Run the **Desktop (macOS)** workflow from the GitHub Actions tab, then download the artifact for your Mac: `arm64` for Apple Silicon (M1 and newer), `x64` for Intel. Open the `.dmg` and drag Clearword to Applications.

The app is not notarized by Apple, so macOS blocks it the first time. Try to open it, then go to **System Settings → Privacy & Security** and choose **Open Anyway**.

## Nx workspace

The Go server and React frontend are separate Nx projects under `apps/`.

```sh
# List projects and inspect the dependency graph.
npx nx show projects
npx nx graph

# Run project tasks directly.
npx nx run frontend:build
npx nx run frontend:typecheck
npx nx run backend:test
npx nx run backend:build
```

The backend follows dependency-injected boundaries: `cmd/clearword` wires runtime configuration and adapters; `internal/httpapi` handles HTTP; `internal/application` owns settings and job use cases; `internal/storage/sqlite` owns persistence; `internal/transcription` handles media processing and provider integrations; and `internal/domain` contains provider/model rules.

Open [http://clearword.localhost](http://clearword.localhost) after starting the app.
