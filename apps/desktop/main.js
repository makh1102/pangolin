// Desktop shell: runs the Go backend as a child process and shows the web UI it
// serves in a window.
const { app, BrowserWindow, dialog, nativeTheme, shell } = require('electron');
const { spawn } = require('node:child_process');
const net = require('node:net');
const path = require('node:path');

const resources = app.isPackaged ? process.resourcesPath : path.join(__dirname, 'resources');

const children = [];
let window = null;
let baseURL = '';
let quitting = false;

function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

function start(name, args, { env = process.env, ...options } = {}) {
  const bin = path.join(resources, 'bin');
  // The macOS build ships its own ffmpeg next to the server; Linux uses the system's.
  const child = spawn(path.join(bin, name), args, {
    stdio: 'inherit',
    ...options,
    env: { ...env, PATH: `${bin}${path.delimiter}${env.PATH}` },
  });
  child.on('error', (error) => fail(`Could not start ${name}: ${error.message}`));
  child.on('exit', (code, signal) => {
    if (!quitting) fail(`${name} stopped unexpectedly (${signal || `exit code ${code}`}).`);
  });
  children.push(child);
}

function fail(message) {
  if (quitting) return;
  dialog.showErrorBox('Clearword', message);
  app.quit();
}

async function waitFor(url) {
  for (let attempt = 0; attempt < 150; attempt++) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      // Not listening yet.
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error('The transcription server did not start.');
}

async function hasActiveJobs() {
  try {
    const jobs = await (await fetch(`${baseURL}/api/jobs`)).json();
    return jobs.some((job) => job.status === 'queued' || job.status === 'processing');
  } catch {
    return false;
  }
}

function createWindow() {
  window = new BrowserWindow({
    width: 1200,
    height: 840,
    minWidth: 760,
    minHeight: 520,
    autoHideMenuBar: true,
    title: 'Clearword',
    // Matches the page background, so there is no flash while it loads.
    backgroundColor: nativeTheme.shouldUseDarkColors ? '#0e0f11' : '#f6f6f7',
    // macOS: the traffic lights sit on the sidebar instead of a title bar.
    ...(process.platform === 'darwin' && { titleBarStyle: 'hiddenInset' }),
  });
  window.on('closed', () => { window = null; });
  // Links such as "Get an API key" open in the user's browser.
  window.webContents.setWindowOpenHandler(({ url }) => {
    if (url.startsWith('https://')) shell.openExternal(url);
    return { action: 'deny' };
  });

  let confirmed = false;
  window.on('close', (event) => {
    if (confirmed) return;
    event.preventDefault();
    const closing = window;
    hasActiveJobs().then((active) => {
      const leave = !active || dialog.showMessageBoxSync(closing, {
        type: 'warning',
        message: 'A transcription is still running.',
        detail: 'Quitting now will interrupt it.',
        buttons: ['Keep running', 'Quit anyway'],
        defaultId: 0,
        cancelId: 0,
      }) === 1;
      if (leave) {
        confirmed = true;
        closing.close();
      }
    });
  });
  window.loadURL(baseURL);
}

async function main() {
  const port = await freePort();
  baseURL = `http://127.0.0.1:${port}`;
  start('clearword', [], {
    env: {
      ...process.env,
      HOST: '127.0.0.1',
      PORT: String(port),
      DATA_DIR: path.join(app.getPath('userData'), 'data'),
      WEB_DIR: path.join(resources, 'web'),
    },
  });
  await waitFor(`${baseURL}/api/jobs`);
  createWindow();
}

if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on('second-instance', () => {
    if (!window) return;
    if (window.isMinimized()) window.restore();
    window.focus();
  });
  app.on('window-all-closed', () => app.quit());
  app.on('will-quit', () => {
    quitting = true;
    for (const child of children) child.kill();
  });
  for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => app.quit());
  app.whenReady().then(main).catch((error) => fail(error.message));
}
