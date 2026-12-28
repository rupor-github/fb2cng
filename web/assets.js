const storeName = 'attachments';
let database;

function openAssets() {
  database ??= new Promise((resolve, reject) => {
    const request = indexedDB.open('fb2cng.web.assets', 1);
    request.onupgradeneeded = () => request.result.createObjectStore(storeName);
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      const db = request.result;
      db.onclose = () => { database = undefined; };
      db.onversionchange = () => {
        db.close();
        database = undefined;
      };
      resolve(db);
    };
  }).catch(error => {
    database = undefined;
    throw error;
  });
  return database;
}

// If supplied, update runs inside the same transaction as the read.
export async function presetAssets(id, update) {
  const db = await openAssets();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, update ? 'readwrite' : 'readonly');
    const store = tx.objectStore(storeName);
    const request = store.get(id);
    let assets;
    tx.oncomplete = () => resolve(assets);
    tx.onabort = () => reject(tx.error ?? new Error('Attachment storage was interrupted.'));
    request.onsuccess = () => {
      try {
        assets = request.result ?? [];
        if (update) {
          assets = update(assets);
          if (assets.length) store.put(assets, id);
          else store.delete(id);
        }
      } catch (error) {
        tx.abort();
        reject(error);
      }
    };
  });
}

export function localPath(filename) {
  const parts = filename.replaceAll('\\', '/').split('/');
  if (parts.some(part => !part || part === '.' || part === '..')) {
    throw new Error(`Invalid file path: ${filename}`);
  }
  return parts.join('/');
}

export function selectedAssets(files) {
  // File's webkitRelativePath does not survive structured cloning.
  return Array.from(files, file => ({ path: file.webkitRelativePath || file.name, file }));
}

export function mergeAssets(saved, selected) {
  const paths = new Map(saved.map(({ path, file }) => [localPath(path), file]));
  const added = new Set();
  for (const { path, file } of selected) {
    const name = localPath(path);
    if (added.has(name)) throw new Error(`More than one selected file has path ${name}.`);
    added.add(name);
    paths.set(name, file);
  }
  for (const path of paths.keys()) {
    for (let end = path.indexOf('/'); end !== -1; end = path.indexOf('/', end + 1)) {
      const parent = path.slice(0, end);
      if (paths.has(parent)) throw new Error(`The path ${parent} is used as both a file and a folder.`);
    }
  }
  return [...paths].map(([path, file]) => ({ path, file }));
}

export function replaceAssetFolder(saved, folder, files) {
  const retained = saved.filter(asset => !asset.path.startsWith(`${folder}/`));
  if (retained.length === saved.length) throw new Error(`${folder}/ is no longer saved.`);
  const root = localPath(files[0].path).split('/')[0];
  const selected = files.map(({ path, file }) => {
    const name = localPath(path);
    if (!name.startsWith(`${root}/`)) throw new Error('Select one folder to replace the saved folder.');
    return { path: folder + name.slice(root.length), file };
  });
  return mergeAssets(retained, selected);
}
