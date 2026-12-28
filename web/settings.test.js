import assert from 'node:assert/strict';
import test from 'node:test';
import { browserYAML, describeSettings, formatSettingsYAML, readYAML } from './settings.js';

test('formats multiline templates consistently in overrides and effective YAML', () => {
  const output = '{{- $name := "A" -}}\n{{ printf "%s" $name }}';
  const label = '  {{ .Title }}\n\n  {{ .Format }}\n\n';
  const source = `document: {output_name_template: ${JSON.stringify(output)}, footnotes: {label_template: ${JSON.stringify(label)}}}\n`;
  const formatted = browserYAML(source).yaml;

  assert.match(formatted, /output_name_template: \|-\n/);
  assert.match(formatted, /label_template: \|2\+\n/);
  assert.deepEqual(readYAML(formatted).toJS(), readYAML(source).toJS());
  assert.equal(formatSettingsYAML(readYAML(formatted)), formatted);
});

test('template formatting preserves trailing whitespace and characters that need YAML escapes', () => {
  const values = ['{{ .Title }}  \n\n{{ .Format }}\n', 'line one\n  ', 'line one\r\nline two\n', 'line\n\u0001'];
  for (const value of values) {
    const tree = readYAML('');
    const key = ['document', 'output_name_template'];
    tree.setIn(key, value);
    assert.equal(readYAML(formatSettingsYAML(tree)).getIn(key), value);
  }
});

test('uses only explicit comments to choose browser controls', () => {
  const { fields } = describeSettings(`
document:
  # An ordinary example:
  # "normal" - use the normal layout
  # "other" - use another layout
  layout: normal
  # Browser help.
  # @cli: This option also supports an external file.
  images: placeholder # @web: {choices: [placeholder, embedded]}
  stylesheet: "" # @web: {asset: true}
  sidecar: none # @web: {hidden: true}
  bodies: [notes, comments]
`);
  assert.deepEqual(fields.map(({ key }) => key.at(-1)), ['layout', 'images', 'stylesheet', 'bodies']);
  assert.deepEqual(fields[0].options, []);
  assert.deepEqual(fields[1].options, ['placeholder', 'embedded']);
  assert.equal(fields[1].description, 'Browser help.');
  assert.equal(fields[2].asset, true);
  assert.deepEqual(fields[3].value, ['notes', 'comments']);
});

test('rejects invalid annotations with the setting path', () => {
  for (const directive of [
    '@web: {choice: [none, before]}',
    '@web: {choices: [before, after]}',
    '@web: {choices: [none, none]}',
    '@web: {asset: false}',
    '@web: {hidden: true, asset: true}',
    '@web: {title: " "}',
    '@web: {title: 42}',
    '@web: {title: "TOC", hidden: false}',
    '@web: {}',
    '@web {hidden: true}',
  ]) {
    assert.throws(
      () => describeSettings(`document:\n  placement: none # ${directive}\n`),
      /document\.placement: invalid @web metadata/,
      directive,
    );
  }
});

test('uses optional display titles without changing keys or controls', () => {
  const { fields } = describeSettings(`
document:
  adobe_de: false # @web: {title: "Adobe DE"}
  placement: none # @web: {title: "TOC placement", choices: [none, before]}
  stylesheet_path: "" # @web: {title: "Custom CSS", asset: true}
`);
  assert.deepEqual(fields.map(field => [field.key.at(-1), field.title]), [
    ['adobe_de', 'Adobe DE'], ['placement', 'TOC placement'], ['stylesheet_path', 'Custom CSS'],
  ]);
  assert.equal(fields[0].value, false);
  assert.deepEqual(fields[1].options, ['none', 'before']);
  assert.equal(fields[2].asset, true);
});

test('omits double-hash CLI paragraphs and preserves Markdown headings', () => {
  const { fields: [field] } = describeSettings(`
document:
  compression:
    # Choose how to compress the book.
    ##
    ## Applies to the CLI.
    ##
    ## A command-line flag can override this setting.
    #
    # ## Details
    # - Details for everyone.
    mode: none # @web: {choices: [none, standard]}
`);
  assert.equal(field.description, 'Choose how to compress the book.\n\n## Details\n- Details for everyone.');
  assert.deepEqual(field.options, ['none', 'standard']);
});

test('separates section help from the first setting at a blank YAML line', () => {
  const { fields, sections } = describeSettings(`
document:
  metainformation:
    # Section overview.
    #
    # Second overview paragraph.
    ## CLI-only overview.

    # First setting help.
    #
    # More about the setting.
    title_template: ""
    # Second setting help.
    creator_name_template: ""
  footnotes:
    # First setting's summary.
    #
    # This still belongs to the first setting.
    mode: default
`);
  assert.equal(sections.get('metainformation'), 'Section overview.\n\nSecond overview paragraph.');
  assert(!sections.has('footnotes'));
  assert.deepEqual(fields.map(field => field.description), [
    'First setting help.\n\nMore about the setting.',
    'Second setting help.',
    "First setting's summary.\n\nThis still belongs to the first setting.",
  ]);
});

test('keeps an overview on a section that contains only subsections', () => {
  const { fields, sections } = describeSettings(`
document:
  transformations:
    # Overview of transformations.

    # About dialogue transformations.
    dialogue:
      # Toggles dialogue transformations.
      enable: false
`);
  assert.equal(sections.get('transformations'), 'Overview of transformations.');
  assert.equal(sections.get('transformations.dialogue'), 'About dialogue transformations.');
  assert.equal(fields[0].description, 'Toggles dialogue transformations.');
});
