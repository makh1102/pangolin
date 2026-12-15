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

Clearword also runs as an Electron app, without Docker or a browser. Building it needs Go, Node.js, CMake, a C++ compiler and Git, plus FFmpeg on Linux.

```sh
just setup            # once
just desktop          # run from the repository
just desktop-install  # install Clearword on this computer
just desktop-dmg      # macOS: build a .dmg installer
```

The app keeps settings, history, audio and the Whisper model in `~/.config/Clearword` (macOS: `~/Library/Application Support/Clearword`), separate from the Docker volumes. The model downloads on first launch. The Linux build uses the system's FFmpeg and compiles `whisper-server` for this computer's CPU, so it is not meant to be copied to other machines. The macOS build bundles FFmpeg and runs on macOS 13.3 or newer, on Macs with the same kind of processor.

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

## Local transcription

Select **Local Whisper (no API fee)** under Settings to transcribe audio on this computer without an OpenAI or AssemblyAI key. Clearword runs [whisper.cpp](https://github.com/ggml-org/whisper.cpp) locally through its Go backend. On first start, Docker downloads the multilingual Base model and keeps it in a persistent volume. The model is downloaded once; using the local provider does not send audio to a transcription API. The Base model does not provide speaker diarization.
