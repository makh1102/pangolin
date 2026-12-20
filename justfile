# Install the Node.js dependencies.
setup:
    npm ci
    cd apps/desktop && npm ci

# Build the UI bundle.
build-ui:
    cd apps/desktop && npm run build:ui

# Run the desktop app.
desktop: _desktop-resources
    cd apps/desktop && npm start

# Package the desktop app and install it (Linux app launcher or macOS Applications).
desktop-install: _desktop-resources
    cd apps/desktop && npm run package && ./scripts/install.sh

# Build a .dmg installer (run on a Mac).
desktop-dmg: _desktop-resources
    cd apps/desktop && npm run dist:mac

# Build the UI and backend that the desktop app ships.
_desktop-resources:
    cd apps/desktop && npm install && npm run prepare-resources
