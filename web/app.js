import { parse, stringify } from 'yaml';
import { presetAssets, selectedAssets } from './assets.js';
import { formatHelp } from './help.js';
import { setupPresetAttachments } from './preset-attachments.js';
import { browserYAML, describeSettings, formatSettingsYAML, readYAML, settingText } from './settings.js';

const formats = [
  ['epub2', 'EPUB2'], ['epub3', 'EPUB3'], ['kepub', 'KEPUB'], ['kepub3', 'KEPUB3'],
  ['azw3', 'AZW3'], ['kfx', 'KFX'], ['azw8', 'AZW8'], ['pdf', 'PDF'], ['txt', 'TXT'], ['md', 'Markdown'],
];
const storageKey = 'fb2cng.web.presets.v1';
const builtIn = { id: '', name: 'Defaults', format: 'epub3', yaml: '' };
const $ = id => document.getElementById(id);
const showPresetAttachments = setupPresetAttachments($('preset-attachments'), id =>
  JSON.parse(localStorage.getItem(storageKey) || '{}').presets?.some(preset => preset.id === id));
const expandedEditors = new Set();
const fieldEditors = new Map();
let presets = [];
let defaultID = '';
let editorID = '';
let copyFromID = '';
let chosenBook;
let objectURL;
let reportURL;
let conversionLog = '';
let worker;
let pending;
let defaults;
let fields = [];
let sections = new Map();
let yamlEditor;

function message(text = '', isError = false) {
  $('message').textContent = text;
  $('message').classList.toggle('error', isError);
}

function title(word) {
  return word.charAt(0).toUpperCase() + word.slice(1).replaceAll('_', ' ');
}

function selectOptions(select, choices, selected) {
  select.replaceChildren(...choices.map(([value, label]) => new Option(label, value)));
  select.value = selected;
}

function presetFor(id) {
  return presets.find(preset => preset.id === id) || builtIn;
}

function refreshPresets(active) {
  const choices = [builtIn, ...presets].map(({ id, name }) => [id, `${name}${id && id === defaultID ? ' (default)' : ''}`]);
  selectOptions($('preset'), choices, active);
  selectOptions($('edit-preset'), choices, editorID);
}

function updateStorage(next, nextDefault) {
  localStorage.setItem(storageKey, JSON.stringify({ presets: next, defaultID: nextDefault }));
  presets = next;
  defaultID = nextDefault;
}

function showTab() {
  const settings = location.hash === '#settings';
  $('settings').hidden = !settings;
  $('convert').hidden = settings;
  $('settings-link').setAttribute('aria-current', settings ? 'page' : 'false');
  $('convert-link').setAttribute('aria-current', settings ? 'false' : 'page');
  $('conversion-log').hidden = settings || !conversionLog;
}

function choosePreset(id) {
  const preset = presetFor(id);
  $('format').value = preset.format;
}

async function showYAMLEditor() {
  const details = $('yaml-editor');
  if (!details.open || yamlEditor) return;
  try {
    const { mountCodeEditor } = await import('./code-editor.js');
    if (!details.open || yamlEditor) return;
    const textarea = $('yaml');
    const focused = document.activeElement === textarea;
    yamlEditor = mountCodeEditor($('yaml-input'), 'yaml-label', textarea, 'yaml', value => {
      if (textarea.value === value) return;
      textarea.value = value;
      textarea.dispatchEvent(new Event('input'));
    });
    textarea.hidden = true;
    if (focused) yamlEditor.focus();
  } catch {
    // The textarea remains available if the highlighter cannot load.
  }
}

function setOverrideYAML(value) {
  const textarea = $('yaml');
  textarea.value = value;
  if (yamlEditor && yamlEditor.state.doc.toString() !== textarea.value) {
    yamlEditor.dispatch({ changes: { from: 0, to: yamlEditor.state.doc.length, insert: textarea.value } });
  }
}

async function showEffectiveYAML(value) {
  const preview = $('effective');
  const plain = document.createElement('pre');
  plain.textContent = value;
  preview.replaceChildren(plain);
  preview.hidden = false;
  try {
    const { highlightYAML } = await import('./code-editor.js');
    if (!preview.hidden && preview.firstChild === plain) preview.innerHTML = highlightYAML(value);
  } catch {
    // Keep the plain preview if syntax highlighting is unavailable.
  }
}

function edit(preset, active = $('preset').value, copyFrom = '') {
  editorID = preset.id;
  copyFromID = copyFrom;
  refreshPresets(active);
  $('preset-name').value = preset.name;
  $('preset-format').value = preset.format;
  // Start a fresh undo history for the newly loaded preset.
  yamlEditor?.destroy();
  yamlEditor = undefined;
  $('yaml').hidden = false;
  setOverrideYAML(preset.yaml);
  showYAMLEditor();
  $('effective').hidden = true;
  $('delete-preset').disabled = !editorID;
  $('default-preset').disabled = !editorID && !defaultID;
  showPresetAttachments(editorID);
  renderOptions();
}

function updateField(field, control, reset) {
  try {
    const tree = readYAML($('yaml').value);
    let value = control.value;
    if (!reset) {
      if (control.type === 'checkbox') value = control.checked;
      else if (control.type === 'number' || Array.isArray(field.value)) {
        value = parse(value, { intAsBigInt: true });
        if (Array.isArray(field.value) && !Array.isArray(value)) throw new Error('Enter a YAML list.');
        if (control.type === 'number' && !['number', 'bigint'].includes(typeof value)) throw new Error('Enter a number.');
      }
    }
    if (reset || stringify(value) === stringify(field.value)) {
      if (tree.hasIn(field.key)) tree.deleteIn(field.key);
      for (let i = field.key.length - 1; i > 0; i--) {
        const parent = field.key.slice(0, i);
        if (tree.getIn(parent, true)?.items?.length !== 0) break;
        tree.deleteIn(parent);
      }
    } else {
      tree.setIn(field.key, value);
    }
    setOverrideYAML(formatSettingsYAML(tree));
    $('effective').hidden = true;
    const changed = tree.hasIn(field.key);
    if (!reset && control.type === 'textarea' && (changed || !$('changed-only').checked || fieldEditors.has(control))) {
      // Keep the editor in place while editing, including when the value returns to its default.
      const row = control.closest('.option');
      row.classList.toggle('changed', changed);
      row.querySelector('.option-reset').hidden = !changed;
    } else {
      renderOptions();
    }
    message();
  } catch (err) {
    message(err.message, true);
  }
}

function buildEditor(field, label, editor) {
  const key = field.key.join('.');
  const isList = Array.isArray(field.value);
  let language;
  if (isList) language = 'yaml';
  else if (field.key.at(-1).endsWith('_template')) language = 'go-template';
  const container = document.createElement('div');
  container.className = 'option-editor';
  container.id = `${editor.id}-body`;
  container.append(editor);
  label.id = `${editor.id}-label`;

  const header = document.createElement('div');
  header.className = 'option-editor-header';
  const toggle = document.createElement('button');
  toggle.type = 'button';
  toggle.setAttribute('aria-controls', container.id);
  let generation = 0;
  let committedList;

  function resize() {
    editor.rows = expandedEditors.has(key) ? Math.max(8, editor.value.split('\n').length) : 3;
  }

  function commitList() {
    if (!isList || !fieldEditors.has(editor) || editor.value === committedList) return;
    committedList = editor.value;
    updateField(field, editor, false);
  }

  async function showExpansion() {
    const current = ++generation;
    const expanded = expandedEditors.has(key);
    toggle.textContent = expanded ? 'Collapse editor' : 'Expand editor';
    toggle.setAttribute('aria-label', `${toggle.textContent} for ${label.textContent}`);
    toggle.setAttribute('aria-expanded', String(expanded));
    editor.style.height = '';
    resize();
    if (!language) return;

    if (!expanded) {
      commitList();
      const view = fieldEditors.get(editor);
      fieldEditors.delete(editor);
      view?.destroy();
      editor.hidden = false;
      return;
    }

    try {
      const { mountCodeEditor } = await import('./code-editor.js');
      if (current !== generation || !editor.isConnected) return;
      const focused = document.activeElement === editor;
      committedList = editor.value;
      const view = mountCodeEditor(container, label.id, editor, language, value => {
        editor.value = value;
        if (!isList) updateField(field, editor, false);
      });
      fieldEditors.set(editor, view);
      editor.hidden = true;
      if (focused) view.focus();
    } catch {
      if (current === generation && editor.isConnected) {
        message('Syntax highlighting is unavailable. You can still edit this setting.', true);
      }
    }
  }

  toggle.addEventListener('click', () => {
    if (expandedEditors.has(key)) expandedEditors.delete(key);
    else expandedEditors.add(key);
    showExpansion();
  });
  label.addEventListener('click', event => {
    const view = fieldEditors.get(editor);
    if (!view) return;
    event.preventDefault();
    view.focus();
  });
  container.addEventListener('focusout', event => {
    if (container.contains(event.relatedTarget)) return;
    commitList();
    if (fieldEditors.has(editor) && $('changed-only').checked && !container.closest('.option')?.classList.contains('changed')) {
      queueMicrotask(() => {
        if (editor.isConnected) renderOptions();
      });
    }
  });
  editor.addEventListener('input', resize);
  showExpansion();
  header.append(label, toggle);
  return [header, container];
}

function buildControl(field, tree, helpOpen) {
  const existing = tree.getIn(field.key, true);
  const changed = tree.hasIn(field.key);
  const row = document.createElement('div');
  row.className = changed ? 'option changed' : 'option';
  const label = document.createElement('label');
  label.textContent = field.title ?? title(field.key.at(-1));
  let control;
  if (field.options.length) {
    control = document.createElement('select');
    const value = changed ? settingText(existing) : field.value;
    selectOptions(control, field.options.map(value => [value, value]), value);
    if (!field.options.includes(value)) {
      const invalid = new Option('Choose a supported value', '', true, true);
      invalid.disabled = true;
      control.prepend(invalid);
    }
  } else if (Array.isArray(field.value) ||
      typeof field.value === 'string' && (field.value.includes('\n') || field.key.at(-1).endsWith('_template'))) {
    control = document.createElement('textarea');
    control.value = changed ? settingText(existing) : Array.isArray(field.value) ? stringify(field.value).trim() : field.value;
    control.spellcheck = false;
  } else {
    control = document.createElement('input');
    const kind = typeof field.value;
    if (kind === 'boolean') {
      control.type = 'checkbox';
      control.checked = changed ? existing?.value === true : field.value;
    } else {
      control.type = kind === 'number' || kind === 'bigint' ? 'number' : 'text';
      if (control.type === 'number') control.step = kind === 'bigint' ? '1' : 'any';
      control.value = changed ? settingText(existing) : String(field.value ?? '');
    }
  }
  control.id = `option-${field.key.join('-')}`;
  label.htmlFor = control.id;
  if (control.type === 'checkbox') {
    label.className = 'option-checkbox';
    label.prepend(control);
    row.append(label);
  } else if (field.options.length) {
    const inline = document.createElement('div');
    inline.className = 'option-select';
    inline.append(label, control);
    row.append(inline);
  } else if (control.type === 'textarea') {
    row.append(...buildEditor(field, label, control));
  } else {
    row.append(label, control);
  }
  control.addEventListener('change', () => updateField(field, control, false));
  if (changed || control.type === 'textarea') {
    const reset = document.createElement('button');
    reset.type = 'button';
    reset.className = 'option-reset';
    reset.textContent = 'Reset';
    reset.hidden = !changed;
    reset.addEventListener('click', () => updateField(field, control, true));
    row.append(reset);
  }
  if (field.help.introduction) {
    const intro = document.createElement('div');
    intro.className = 'option-description';
    intro.innerHTML = field.help.introduction;
    row.append(intro);
  }
  if (field.help.details) {
    const help = document.createElement('details');
    help.className = 'option-help';
    help.dataset.help = field.key.join('.');
    help.open = helpOpen;
    const summary = document.createElement('summary');
    summary.textContent = field.help.introduction ? 'More help' : 'Help';
    summary.setAttribute('aria-label', `${summary.textContent} for ${label.textContent}`);
    const body = document.createElement('div');
    body.className = 'option-help-body';
    body.innerHTML = field.help.details;
    help.append(summary, body);
    row.append(help);
  }
  return row;
}

function renderOptions() {
  const container = $('options');
  const openGroups = new Set([...container.querySelectorAll('[data-group][open]')].map(detail => detail.dataset.group));
  const openHelp = new Set([...container.querySelectorAll('[data-help][open]')].map(detail => detail.dataset.help));
  for (const [control, view] of fieldEditors) {
    fieldEditors.delete(control);
    view.destroy();
  }
  container.replaceChildren();
  let tree;
  try {
    tree = readYAML($('yaml').value);
  } catch {
    container.textContent = 'Fix the YAML overrides to continue editing options.';
    return;
  }
  const search = $('search').value.trim().toLowerCase();
  const changedOnly = $('changed-only').checked;
  const documentedSections = [...sections];
  const groups = new Map();
  function showGroup(group) {
    if (groups.has(group)) return groups.get(group);
    const detail = document.createElement('details');
    detail.dataset.group = group;
    detail.open = Boolean(search || changedOnly || openGroups.has(group));
    const summary = document.createElement('summary');
    summary.textContent = group.split('.').map(title).join(' › ');
    detail.append(summary);
    if (sections.has(group)) {
      const help = document.createElement('div');
      help.className = 'section-description';
      help.innerHTML = sections.get(group).markup;
      detail.append(help);
    }
    container.append(detail);
    groups.set(group, detail);
    return detail;
  }

  for (const field of fields) {
    const key = field.key.join('.');
    if (changedOnly && !tree.hasIn(field.key)) continue;
    const group = field.key.slice(1, -1).join('.') || 'general';
    const documented = documentedSections.filter(([name]) => group === name || group.startsWith(`${name}.`));
    if (search && !`${key} ${field.title ?? ''} ${field.description}`.toLowerCase().includes(search) &&
        !documented.some(([, section]) => section.description.toLowerCase().includes(search))) {
      continue;
    }
    for (const [name] of documented) showGroup(name);
    showGroup(group).append(buildControl(field, tree, openHelp.has(key)));
  }
  if (!groups.size && defaults) container.textContent = 'No settings match.';
}

function action(fn) {
  return async event => {
    try {
      await fn(event);
    } catch (err) {
      message(err.message, true);
    }
  };
}

async function savePreset(name, source, format, id = crypto.randomUUID(), copyFrom = '') {
  if (!name.trim()) throw new Error('Enter a preset name.');
  const { yaml, notices } = browserYAML(source);
  const preset = { id, name: name.trim(), format, yaml };
  let copies = [];
  if (copyFrom) {
    try {
      copies = await presetAssets(copyFrom);
    } catch (error) {
      notices.push(`Saved attachments could not be copied: ${error.message}`);
    }
    if (copies.length) await presetAssets(id, () => copies);
  }
  try {
    updateStorage([...presets.filter(item => item.id !== id), preset], defaultID);
  } catch (error) {
    if (copies.length) {
      try {
        await presetAssets(id, () => []);
      } catch (cleanupError) {
        throw new Error(`${error.message} Copied attachments could not be removed: ${cleanupError.message}`);
      }
    }
    throw error;
  }
  edit(preset, id);
  choosePreset(id);
  message(['Preset saved.', ...notices].join('\n'));
}

function download(name, blob) {
  if (objectURL) URL.revokeObjectURL(objectURL);
  objectURL = URL.createObjectURL(blob);
  const link = $('download');
  link.href = objectURL;
  link.download = name;
  link.hidden = false;
  link.click();
}

function setBusy(busy) {
  $('convert-button').disabled = busy || !defaults;
  $('preview').disabled = busy || !defaults;
  $('cancel-button').hidden = !busy;
}

function stopWorker() {
  worker?.terminate();
  worker = undefined;
}

function request(yaml, format, presetID, book) {
  if (!defaults || pending) return;
  if (!worker) {
    worker = new Worker(new URL('./worker.js', import.meta.url), { type: 'module' });
    const current = worker;
    worker.onerror = event => {
      if (worker !== current) return;
      stopWorker();
      pending = undefined;
      setBusy(false);
      message(event.message || 'Unable to start the converter.', true);
    };
    worker.onmessage = ({ data }) => {
      if (worker !== current) return;
      const operation = pending;
      pending = undefined;
      setBusy(false);
      if (data.reset || data.fatal) stopWorker();
      if (operation === 'convert') {
        conversionLog = data.log || '';
        $('log').textContent = conversionLog;
        $('conversion-log').hidden = $('convert').hidden || !conversionLog;
        if (data.report) {
          reportURL = URL.createObjectURL(data.report);
          $('download-report').href = reportURL;
          $('download-report').hidden = false;
        }
      }
      if (data.error || data.fatal) {
        message([data.error || data.fatal, data.notices, data.reportError].filter(Boolean).join('\n'), true);
        return;
      }
      if (operation === 'preview') {
        showEffectiveYAML(browserYAML(data.yaml).yaml);
      } else if (data.file) {
        download(data.name, data.file);
      }
      message([
        data.file ? `Converted to ${data.name}` : 'Configuration is valid.', data.notices, data.reportError,
      ].filter(Boolean).join('\n'));
    };
  }
  pending = book ? 'convert' : 'preview';
  if (book) {
    $('download').hidden = true;
    $('download-report').hidden = true;
    $('download-report').removeAttribute('href');
    if (reportURL) URL.revokeObjectURL(reportURL);
    reportURL = undefined;
    conversionLog = '';
    $('log').textContent = '';
    $('conversion-log').hidden = true;
  }
  setBusy(true);
  message(book ? 'Loading converter and converting…' : 'Validating configuration…');
  worker.postMessage({
    defaults, yaml, format, book, presetID,
    assets: selectedAssets([...$('assets').files, ...$('asset-folder').files]),
    logLevel: $('log-level').value,
    debugReport: Boolean(book) && $('debug-report').checked,
  });
}

function start() {
  try {
    const stored = JSON.parse(localStorage.getItem(storageKey) || '{}');
    presets = stored.presets || [];
    defaultID = stored.defaultID || '';
  } catch {
    message('Saved presets could not be read.');
  }
  selectOptions($('format'), formats, builtIn.format);
  selectOptions($('preset-format'), formats, builtIn.format);
  edit(presetFor(defaultID), presetFor(defaultID).id);
  choosePreset(defaultID);
  showTab();
  window.addEventListener('hashchange', showTab);

  $('preset').onchange = () => choosePreset($('preset').value);
  $('edit-preset').onchange = () => edit(presetFor($('edit-preset').value));
  $('search').oninput = $('changed-only').onchange = renderOptions;
  $('yaml').oninput = () => { $('effective').hidden = true; renderOptions(); };
  $('yaml-editor').ontoggle = showYAMLEditor;
  $('yaml-label').onclick = event => {
    if (!yamlEditor) return;
    event.preventDefault();
    yamlEditor.focus();
  };
  $('new-preset').onclick = () => { edit({ ...builtIn, name: '' }); $('preset-name').focus(); };
  $('duplicate-preset').onclick = () => {
    edit(
      { ...builtIn, name: `${$('preset-name').value} copy`, format: $('preset-format').value, yaml: $('yaml').value },
      $('preset').value, editorID || copyFromID,
    );
    $('preset-name').focus();
  };
  $('save-preset').onclick = action(async () => {
    $('save-preset').disabled = true;
    try {
      await savePreset(
        $('preset-name').value === 'Defaults' && !editorID ? 'Custom' : $('preset-name').value,
        $('yaml').value, $('preset-format').value, editorID || undefined, copyFromID,
      );
    } finally {
      $('save-preset').disabled = false;
    }
  });
  $('default-preset').onclick = action(() => {
    updateStorage(presets, editorID);
    refreshPresets(editorID);
    choosePreset(editorID);
    message('Default preset updated.');
  });
  $('delete-preset').onclick = action(async () => {
    const id = editorID;
    if (!confirm(`Delete ${presetFor(id).name} and its saved attachments?`)) return;
    updateStorage(presets.filter(item => item.id !== id), defaultID === id ? '' : defaultID);
    edit(presetFor(defaultID), defaultID);
    choosePreset(defaultID);
    message('Preset deleted.');
    try {
      await presetAssets(id, () => []);
    } catch (error) {
      message(`Preset deleted, but its saved attachments could not be removed: ${error.message}`, true);
    }
  });
  $('import').onchange = action(async () => {
    const file = $('import').files[0];
    if (!file) return;
    try {
      await savePreset(file.name.replace(/\.ya?ml$/i, ''), await file.text(), $('preset-format').value);
    } finally {
      $('import').value = '';
    }
  });
  $('export').onclick = action(() => {
    const { yaml, notices } = browserYAML($('yaml').value);
    const url = URL.createObjectURL(new Blob([yaml || '{}\n'], { type: 'text/yaml' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'fb2cng.yaml';
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    message(notices.join('\n'));
  });
  $('preview').onclick = () => request($('yaml').value, $('preset-format').value, editorID || copyFromID);

  $('book').onchange = () => {
    chosenBook = $('book').files[0];
    $('book-name').textContent = chosenBook?.name || '';
  };
  $('dropzone').ondragover = event => {
    event.preventDefault();
    $('dropzone').classList.add('is-dragging');
  };
  $('dropzone').ondragleave = () => $('dropzone').classList.remove('is-dragging');
  $('dropzone').ondrop = event => {
    event.preventDefault();
    $('dropzone').classList.remove('is-dragging');
    if (event.dataTransfer.files.length !== 1) {
      message('Drop one FB2 or one ZIP.', true);
      return;
    }
    $('book').files = event.dataTransfer.files;
    $('book').onchange();
  };
  $('clear-assets').onclick = () => { $('assets').value = ''; $('asset-folder').value = ''; };
  $('convert-form').onsubmit = event => {
    event.preventDefault();
    const preset = presetFor($('preset').value);
    if (chosenBook) request(preset.yaml, $('format').value, preset.id, chosenBook);
  };
  $('cancel-button').onclick = () => {
    stopWorker();
    pending = undefined;
    setBusy(false);
    message('Cancelled.');
  };
}

start();
try {
  const response = await fetch(new URL('./defaults.yaml', import.meta.url));
  if (!response.ok) throw new Error(`Unable to load converter settings (HTTP ${response.status}).`);
  defaults = await response.text();
  const settings = describeSettings(defaults);
  fields = settings.fields.map(field => ({ ...field, help: formatHelp(field.description) }));
  sections = new Map([...settings.sections].map(([name, description]) => {
    const { introduction, details } = formatHelp(description);
    return [name, { description, markup: introduction + details }];
  }));
  renderOptions();
  setBusy(false);
} catch (err) {
  defaults = undefined;
  setBusy(false);
  message(err.message, true);
}
