import assert from 'node:assert/strict';
import test from 'node:test';
import { mergeAssets, replaceAssetFolder, selectedAssets } from './assets.js';

const asset = (path, value = path) => ({ path, file: new File([value], path.split('/').at(-1)) });

test('captures relative paths before files go to the worker', () => {
  const file = new File(['css'], 'style.css');
  Object.defineProperty(file, 'webkitRelativePath', { value: 'theme/style.css' });
  const [selection] = structuredClone(selectedAssets([file]));
  assert.equal(selection.path, 'theme/style.css');
  assert.equal(selection.file.name, 'style.css');
});

test('temporary files replace saved files at the same path and reject collisions', () => {
  const stylesheet = asset('theme/style.css');
  const unrelated = asset('theme/fonts/body.ttf');
  const replacement = asset('theme\\style.css', 'updated');
  const saved = [stylesheet, unrelated];

  assert.deepEqual(mergeAssets(saved, [replacement]), [{ path: stylesheet.path, file: replacement.file }, unrelated]);
  assert.throws(() => mergeAssets(saved, [stylesheet, replacement]), /More than one selected file/);
  assert.throws(() => mergeAssets(saved, [asset('theme')]), /used as both a file and a folder/);
  assert.throws(() => mergeAssets(saved, [asset('../style.css')]), /Invalid file path/);
});

test('replacing a folder keeps its saved name and removes files missing from the new version', () => {
  const cover = asset('cover.png');
  const saved = [cover, asset('theme/style.css'), asset('theme/fonts/obsolete.ttf')];
  const stylesheet = asset('theme-v2/style.css');
  const font = asset('theme-v2/fonts/body.ttf');
  const replacement = replaceAssetFolder(saved, 'theme', [stylesheet, font]);

  assert.deepEqual(replacement, [cover, { path: 'theme/style.css', file: stylesheet.file }, { path: 'theme/fonts/body.ttf', file: font.file }]);
  assert.throws(() => replaceAssetFolder(saved, 'theme', [stylesheet, asset('other/style.css')]), /Select one folder/);
  assert.throws(() => replaceAssetFolder(saved, 'missing', [stylesheet]), /is no longer saved/);
});
