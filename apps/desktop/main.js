// Desktop shell: runs the Go backend and a local whisper.cpp server as child
// processes, and shows the web UI they serve in a window.
const { app, BrowserWindow, dialog, shell } = require('electron');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const net = require('node:net');
const path = require('node:path');
const { Readable } = require('node:stream');
const { pipeline } = require('node:stream/promises');

const resources = app.isPackaged ? process.resourcesPath : path.join(__dirname, 'resources');
const MODEL_URL = 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin';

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
  // The macOS build ships its own ffmpeg next to the servers; Linux uses the system's.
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

// Downloads the Whisper model on first launch.
async function ensureModel() {
  const model = path.join(app.getPath('userData'), 'models', 'ggml-base.bin');
  if (fs.existsSync(model)) return model;
  fs.mkdirSync(path.dirname(model), { recursive: true });
  const response = await fetch(MODEL_URL);
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  const total = Number(response.headers.get('content-length'));
  let received = 0;
  await pipeline(
    Readable.fromWeb(response.body),
    async function* (source) {
      for await (const chunk of source) {
        received += chunk.length;
        if (total) window?.setProgressBar(received / total);
        yield chunk;
      }
    },
    fs.createWriteStream(`${model}.part`),
  );
  if (total && received !== total) throw new Error('The download was incomplete.');
  fs.renameSync(`${model}.part`, model);
  window?.setProgressBar(-1);
  return model;
}

async function startWhisper(port) {
  const model = await ensureModel();
  if (quitting) return;
  // --convert writes temporary files to the working directory.
  const cwd = path.join(app.getPath('temp'), 'clearword-whisper');
  fs.mkdirSync(cwd, { recursive: true });
  start('whisper-server', [
    '--host', '127.0.0.1', '--port', String(port), '--model', model,
    '--no-gpu', '--no-timestamps', '--convert',
  ], { cwd });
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
  window = new BrowserWindow({ width: 1200, height: 840, autoHideMenuBar: true, title: 'Clearword' });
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
  const [port, whisperPort] = [await freePort(), await freePort()];
  baseURL = `http://127.0.0.1:${port}`;
  start('clearword', [], {
    env: {
      ...process.env,
      HOST: '127.0.0.1',
      PORT: String(port),
      DATA_DIR: path.join(app.getPath('userData'), 'data'),
      WEB_DIR: path.join(resources, 'web'),
      WHISPER_URL: `http://127.0.0.1:${whisperPort}`,
    },
  });
  await waitFor(`${baseURL}/api/jobs`);
  createWindow();
  // The cloud providers work without Whisper, so a failure here is not fatal.
  startWhisper(whisperPort).catch((error) => {
    window?.setProgressBar(-1);
    dialog.showErrorBox('Clearword', `Local Whisper is unavailable: the model could not be downloaded (${error.message}). Restart Clearword to try again.`);
  });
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
