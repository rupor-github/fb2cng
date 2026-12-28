import { mergeAssets, presetAssets, replaceAssetFolder, selectedAssets } from './assets.js';

function onSelection(input, useFiles) {
  input.addEventListener('change', () => {
    const files = selectedAssets(input.files);
    input.value = '';
    if (files.length) useFiles(files);
  });
}

function button(text, label, click) {
  const control = document.createElement('button');
  control.type = 'button';
  control.textContent = text;
  control.setAttribute('aria-label', label);
  control.addEventListener('click', click);
  return control;
}

function attachmentRow(path, isFolder, onReplace, onRemove) {
  const row = document.createElement('div');
  row.className = 'attachment-row';
  const name = document.createElement('code');
  name.textContent = isFolder ? `${path}/` : path;
  const picker = document.createElement('input');
  picker.type = 'file';
  if (isFolder) picker.setAttribute('webkitdirectory', '');
  picker.hidden = true;
  onSelection(picker, onReplace);
  row.append(name,
    button(isFolder ? 'Replace folder' : 'Replace', `Replace ${path}`, () => picker.click()),
    button(isFolder ? 'Remove folder' : 'Remove', `Remove ${path}`, onRemove),
    picker);
  return row;
}

export function setupPresetAttachments(panel, presetExists) {
  const controls = panel.querySelector('#saved-attachment-controls');
  const status = panel.querySelector('#saved-attachment-status');
  const list = panel.querySelector('#saved-attachment-list');
  let activeID;
  let revision = 0;
  let writes = Promise.resolve();

  function change(id, notice, update, files = []) {
    status.textContent = 'Saving attachments…';
    writes = writes.then(async () => {
      try {
        const copies = [];
        for (const { path, file } of files) {
          // Materialize the bytes; a picked File can still refer to an editable disk file.
          copies.push({ path, file: new Blob([await file.arrayBuffer()], { type: file.type }) });
        }
        const assets = await presetAssets(id, saved => {
          if (!presetExists(id)) throw new Error('This preset is no longer saved.');
          return update(saved, copies);
        });
        if (id !== activeID) return;
        ++revision;
        render(id, assets, notice);
      } catch (error) {
        if (id === activeID) status.textContent = `Could not update saved attachments: ${error.message}`;
      }
    });
  }

  function render(id, assets, notice) {
    const count = assets.length ? `${assets.length} ${assets.length === 1 ? 'file' : 'files'} saved.` : 'No saved attachments.';
    status.textContent = [notice, count].filter(Boolean).join(' ');
    list.replaceChildren();
    const folders = new Map();
    for (const { path } of [...assets].sort((a, b) => a.path.localeCompare(b.path))) {
      const item = document.createElement('li');
      const replace = files => change(id, `Replaced ${path}.`, (saved, [{ file }]) => {
        if (!saved.some(asset => asset.path === path)) throw new Error(`${path} is no longer saved.`);
        return mergeAssets(saved, [{ path, file }]);
      }, files);
      const remove = () => change(id, `Removed ${path}.`, saved => saved.filter(asset => asset.path !== path));
      item.append(attachmentRow(path, false, replace, remove));

      const slash = path.indexOf('/');
      if (slash === -1) {
        list.append(item);
        continue;
      }
      const folder = path.slice(0, slash);
      if (!folders.has(folder)) {
        const group = document.createElement('li');
        const children = document.createElement('ul');
        children.className = 'attachment-files';
        const replaceFolder = files => change(id, `Replaced ${folder}/.`,
          (saved, copies) => replaceAssetFolder(saved, folder, copies), files);
        const removeFolder = () => change(id, `Removed ${folder}/.`,
          saved => saved.filter(asset => !asset.path.startsWith(`${folder}/`)));
        group.append(attachmentRow(folder, true, replaceFolder, removeFolder), children);
        list.append(group);
        folders.set(folder, children);
      }
      folders.get(folder).append(item);
    }
  }

  for (const input of controls.querySelectorAll('input[type="file"]')) {
    onSelection(input, files => {
      if (activeID) change(activeID, 'Attachments saved.', mergeAssets, files);
    });
  }

  return async id => {
    activeID = id;
    const current = ++revision;
    list.replaceChildren();
    controls.hidden = !id;
    status.textContent = id ? 'Loading saved attachments…' : 'Save this preset before adding attachments.';
    if (!id) return;
    try {
      const assets = await presetAssets(id);
      if (current === revision) render(id, assets);
    } catch (error) {
      if (current === revision) status.textContent = `Could not read saved attachments: ${error.message}`;
    }
  };
}
