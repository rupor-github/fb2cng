import { configure, fs, InMemory, vfs } from '@zenfs/core';
import { describeSettings, get, readYAML } from './settings.js';

const job = '/job';
const files = `${job}/files`;
const output = `${job}/output`;
let cwd = files;
let ready;
let busy = false;
let assetKeys;

function resolve(...parts) {
  const path = parts.join('/');
  const resolved = [];
  for (const part of (path.startsWith('/') ? path : `${cwd}/${path}`).split('/')) {
    if (part === '..') resolved.pop();
    else if (part && part !== '.') resolved.push(part);
  }
  return `/${resolved.join('/')}`;
}

async function init() {
  await configure({ mounts: { '/': InMemory } });
  const goFS = { ...fs };
  for (const name of ['chmod', 'lstat', 'mkdir', 'readdir', 'rmdir', 'stat', 'unlink', 'utimes']) {
    goFS[name] = (path, ...args) => fs[name](resolve(path), ...args);
  }
  // ZenFS can allocate descriptors 0–2; Go reserves them for standard I/O.
  goFS.open = (path, flags, mode, callback) => {
    // Go opens directories like files before reading their entries.
    const { O_WRONLY, O_RDWR, O_CREAT, O_TRUNC } = fs.constants;
    const allowDirectory = !(flags & (O_WRONLY | O_RDWR | O_CREAT | O_TRUNC));
    vfs.open(fs, resolve(path), { flag: flags, mode, allowDirectory })
      .then(handle => callback(null, vfs.toFD(handle) + 3), callback);
  };
  for (const name of ['close', 'fchmod', 'fchown', 'fstat', 'fsync', 'ftruncate', 'read']) {
    goFS[name] = (fd, ...args) => fs[name](fd - 3, ...args);
  }
  goFS.link = (from, to, cb) => fs.link(resolve(from), resolve(to), cb);
  goFS.rename = (from, to, cb) => fs.rename(resolve(from), resolve(to), cb);
  goFS.writeSync = (fd, buffer) => {
    if (fd !== 1 && fd !== 2) return fs.writeSync(fd - 3, buffer);
    console[fd === 2 ? 'error' : 'log'](new TextDecoder().decode(buffer));
    return buffer.length;
  };
  goFS.write = (fd, buffer, offset, length, position, callback) => {
    if (fd !== 1 && fd !== 2) return fs.write(fd - 3, buffer, offset, length, position, callback);
    callback(null, goFS.writeSync(fd, buffer.subarray(offset, offset + length)));
  };
  globalThis.fs = goFS;
  globalThis.path = { resolve };
  globalThis.process = { cwd: () => cwd, getuid: () => -1, geteuid: () => -1, getgid: () => -1, getegid: () => -1, pid: -1 };
  await import('./wasm_exec.js');
  const go = new globalThis.Go();
  go.env = { TMPDIR: `${job}/tmp` };
  const response = await fetch(new URL('./fbc.wasm', import.meta.url));
  if (!response.ok) throw new Error(`Unable to load the converter (HTTP ${response.status}).`);
  const { instance } = response.headers.get('Content-Type')?.includes('application/wasm')
    ? await WebAssembly.instantiateStreaming(response, go.importObject)
    : await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
  await new Promise((resolve, reject) => {
    globalThis.fbcReady = resolve;
    go.run(instance).then(() => {
      reject(new Error('The converter stopped during startup.'));
      self.postMessage({ fatal: 'The converter stopped. Please try again.' });
    }, reject);
  });
}

function localPath(filename) {
  const parts = filename.replaceAll('\\', '/').split('/');
  if (parts.some(part => !part || part === '.' || part === '..')) {
    throw new Error(`Invalid file path: ${filename}`);
  }
  return parts.join('/');
}

async function copyFile(file, path) {
  fs.mkdirSync(path.slice(0, path.lastIndexOf('/')), { recursive: true });
  fs.writeFileSync(path, new Uint8Array(await file.arrayBuffer()));
}

async function run(request) {
  cwd = files;
  try {
    fs.mkdirSync(files, { recursive: true });
    fs.mkdirSync(output);
    fs.mkdirSync(`${job}/tmp`);
    const attachments = new Map();
    const selected = new Set();
    for (const file of request.assets) {
      const name = localPath(file.webkitRelativePath || file.name);
      if (selected.has(name)) throw new Error(`More than one selected file has path ${name}.`);
      selected.add(name);
      await copyFile(file, `${files}/${name}`);
      attachments.set(name, `${files}/${name}`);
    }
    const assetPaths = new Map();
    const overrides = readYAML(request.yaml).toJS();
    assetKeys ??= describeSettings(request.defaults).fields.filter(field => field.asset).map(field => field.key.join('.'));
    for (const key of assetKeys) {
      const value = get(overrides, key);
      if (typeof value !== 'string' || !value) continue;
      const clean = value.replaceAll('\\', '/').replace(/^(?:\.\/)+/, '');
      const name = clean.split('/').pop();
      const matches = [...attachments.entries()].filter(([path]) => path === name || path.endsWith(`/${name}`));
      const match = attachments.get(clean) || (matches.length === 1 ? matches[0][1] : null);
      if (match) assetPaths.set(value, match);
    }

    let source = '';
    if (request.book) {
      const name = localPath(request.book.name);
      if (!/\.(fb2|zip)$/i.test(name)) throw new Error('Choose an FB2 file or a ZIP containing one FB2 book.');
      if (attachments.has(name)) throw new Error(`An attached asset has the same name as the book: ${name}`);
      source = `${files}/${name}`;
      await copyFile(request.book, source);
    }
    const stylesheet = assetPaths.get(get(overrides, 'document.stylesheet_path'));
    if (stylesheet) cwd = stylesheet.slice(0, stylesheet.lastIndexOf('/'));
    const result = await new Promise(resolve => globalThis.fbcRequest({
      defaults: request.defaults, yaml: request.yaml, assetPaths,
      source, format: request.format, destination: output,
      logLevel: request.logLevel, reportPath: request.debugReport ? `${job}/debug-report.zip` : '',
    }, resolve));
    if (result.reportPath) {
      try {
        result.report = new Blob([fs.readFileSync(result.reportPath)], { type: 'application/zip' });
      } catch (err) {
        result.reportError = `Unable to read the debug report: ${err.message}`;
      }
      delete result.reportPath;
    }
    if (result.error || !source) return result;
    try {
      const paths = fs.readdirSync(output, { recursive: true, withFileTypes: true }).filter(entry => entry.isFile());
      if (paths.length !== 1) throw new Error(`Expected one converted file, found ${paths.length}.`);
      const entry = paths[0];
      const file = new Blob([fs.readFileSync(`${entry.parentPath}/${entry.name}`)]);
      if (!file.size) throw new Error('The converter produced an empty file.');
      result.name = entry.name;
      result.file = file;
    } catch (err) {
      result.error = err.message;
      result.reset = true;
    }
    return result;
  } finally {
    cwd = files;
    fs.rmSync(job, { recursive: true, force: true });
  }
}

self.onmessage = async ({ data }) => {
  if (busy) {
    self.postMessage({ error: 'A conversion or configuration check is already running.' });
    return;
  }
  busy = true;
  try {
    ready ??= init();
    await ready;
    self.postMessage(await run(data));
  } catch (err) {
    self.postMessage({ error: err.message, reset: true });
  } finally {
    busy = false;
  }
};
