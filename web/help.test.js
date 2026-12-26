import assert from 'node:assert/strict';
import test from 'node:test';
import { formatHelp } from './help.js';
import { describeSettings } from './settings.js';

test('renders a short introduction and expandable Markdown details from YAML comments', () => {
  const { fields: [field] } = describeSettings(`
document:
  # Choose where to put
  # the table of contents.
  #
  # ### Choices
  #
  # - \`none\`: leave the book unchanged.
  #   The reader's navigation is still available.
  # - \`before\`: add a page at the beginning.
  placement: none # @web: {choices: [none, before]}
`);
  const { introduction, details } = formatHelp(field.description);
  assert.match(introduction, /^<p>Choose where to put\s+the table of contents\.<\/p>/);
  assert.match(details, /<h3>Choices<\/h3>\s*<ul>/);
  assert.match(details, /<li><code class="help-list-name">none<\/code>: leave the book unchanged\.\s+The reader's navigation/);
  assert.doesNotMatch(details, /@web/);
});

test('keeps short help inline and long text in the disclosure', () => {
  assert.deepEqual(formatHelp('Only one sentence.'), {
    introduction: '<p>Only one sentence.</p>\n',
    details: '',
  });
  const long = 'A very long explanation. '.repeat(10).trim();
  assert.deepEqual(formatHelp(long), {
    introduction: '',
    details: `<p>${long}</p>\n`,
  });
});

test('renders raw HTML as text', () => {
  const { introduction } = formatHelp('The `<aside>` element is not <strong>raw HTML</strong>.');
  assert.match(introduction, /<code>&lt;aside&gt;<\/code>/);
  assert.match(introduction, /&lt;strong&gt;raw HTML&lt;\/strong&gt;/);
});

test('emphasizes NOTE: in prose without changing code or longer labels', () => {
  const { introduction, details } = formatHelp(
    'First line.\nNOTE: Visible in prose beside `NOTE:` and FOOTNOTE:.\n\n```\nNOTE: inside a code sample.\n```',
  );
  assert.match(introduction, /<em class="help-note">NOTE:<\/em> Visible in prose beside <code>NOTE:<\/code> and FOOTNOTE:/);
  assert.doesNotMatch(details, /help-note/);
});

test('highlights only the name at the start of a labeled list item', () => {
  const { introduction, details } = formatHelp([
    '`Choice`: ordinary prose.',
    '',
    '- `.Title`: (string) title from the book.',
    '  - `.FirstName`: (string) given name.',
    '- Use `standard`: the default.',
    '',
    '1. `none`: no compression.',
  ].join('\n'));

  assert.doesNotMatch(introduction, /help-list-name/);
  assert.deepEqual(
    [...details.matchAll(/<code class="help-list-name">([^<]+)<\/code>:/g)].map(match => match[1]),
    ['.Title', '.FirstName', 'none'],
  );
});
