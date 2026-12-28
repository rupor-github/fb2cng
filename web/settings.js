import { isCollection, isMap, isScalar, parseDocument, Scalar, stringify, visit } from 'yaml';

export function readYAML(source) {
  const tree = parseDocument(source, { intAsBigInt: true });
  if (tree.errors.length) throw new Error(tree.errors[0].message);
  if (tree.contents && !isMap(tree.contents)) throw new Error('Configuration YAML must be a mapping.');
  return tree;
}

export function get(config, key) {
  return key.split('.').reduce((value, part) => value?.[part], config);
}

export function formatSettingsYAML(tree) {
  visit(tree, {
    Pair(_, { key, value }, parents) {
      if (!isScalar(key) || typeof key.value !== 'string' || !key.value.endsWith('_template') ||
          !isScalar(value) || typeof value.value !== 'string' || !value.value.includes('\n')) return;
      value.type = Scalar.BLOCK_LITERAL;
      // Literal strings need block style even if the input used an inline mapping.
      for (const parent of parents) {
        if (isCollection(parent)) parent.flow = false;
      }
    },
  });
  return tree.contents ? tree.toString({ lineWidth: 0 }) : '';
}

export function browserYAML(source) {
  const tree = readYAML(source);
  const notices = [];
  const apnx = ['document', 'azw3', 'apnx'];
  if (tree.hasIn(apnx)) {
    if (tree.getIn(apnx) !== 'none') notices.push('APNX is disabled in the browser.');
    tree.deleteIn(apnx);
  }
  if (tree.getIn(['document', 'markdown', 'images']) === 'external') {
    tree.setIn(['document', 'markdown', 'images'], 'placeholder');
    notices.push('External Markdown images were changed to placeholders.');
  }
  if (tree.contents) {
    const logging = tree.delete('logging');
    const reporting = tree.delete('reporting');
    if (logging || reporting) notices.push('Desktop logging and report destinations were omitted.');
  }
  for (const key of ['azw3', 'markdown']) {
    const group = tree.getIn(['document', key], true);
    if (isMap(group) && group.items.length === 0) tree.deleteIn(['document', key]);
  }
  return { yaml: formatSettingsYAML(tree), notices };
}

export function describeSettings(source) {
  const defaults = readYAML(source);
  const values = defaults.toJS();
  const fields = [];
  const sections = new Map();
  function visit(node, path, sectionComment = '') {
    if (!isMap(node)) return;
    const opening = (node.commentBefore ?? '').split('\n');
    const divider = opening.indexOf('');
    if (divider > 0) {
      // An empty YAML line separates section help; a blank "#" is Markdown inside it.
      const sectionOpening = opening.splice(0, divider + 1).slice(0, -1).join('\n');
      sectionComment = [sectionComment, sectionOpening].filter(Boolean).join('\n\n');
    }
    const section = helpDescription(sectionComment.split('\n'));
    if (section) sections.set(path.slice(1).join('.') || 'general', section);

    for (const [index, pair] of node.items.entries()) {
      const key = [...path, pair.key.value];
      const group = isMap(pair.value);
      const keyComment = [index === 0 && opening.join('\n'), pair.key.commentBefore].filter(Boolean).join('\n');
      const comments = [keyComment, !group && pair.value?.commentBefore, pair.value?.comment]
        .filter(Boolean).join('\n').split('\n');
      const value = get(values, key.join('.'));
      const metadata = webMetadata(comments, key.join('.'), value, group);
      if (metadata.hidden) continue;
      if (group) {
        visit(pair.value, key, keyComment);
        continue;
      }
      fields.push({
        key, title: metadata.title, description: helpDescription(comments),
        value, options: metadata.choices ?? [], asset: metadata.asset === true,
      });
    }
  }
  visit(defaults.get('document', true), ['document']);
  return { fields, sections };
}

function helpDescription(comments) {
  return comments.filter(line => {
    const text = line.trimStart();
    // YAML has removed the first #. A second, adjacent # marks CLI help.
    const cliOnly = /^#(?:\s|$)/.test(line) || text.startsWith('@cli:');
    return !cliOnly && !text.startsWith('@web');
  }).map(line => line.replace(/^ /, '')).join('\n').trim();
}

function webMetadata(comments, path, value, group) {
  const directives = comments.map(line => line.trim()).filter(line => line.startsWith('@web'));
  if (!directives.length) return {};
  try {
    if (directives.length !== 1 || !directives[0].startsWith('@web:')) {
      throw new Error('expected one @web: directive');
    }
    const tree = readYAML(directives[0].slice('@web:'.length).trim());
    const hints = tree.toJS();
    const keys = Object.keys(hints ?? {});
    if (!keys.length) throw new Error('expected title, choices, asset, or hidden');
    const unknown = keys.find(key => !['title', 'choices', 'asset', 'hidden'].includes(key));
    if (unknown) throw new Error(`unknown property ${unknown}`);
    if (keys.filter(key => key !== 'title').length > 1) throw new Error('choices, asset, and hidden are mutually exclusive');

    if (Object.hasOwn(hints, 'title')) {
      if (group || typeof hints.title !== 'string' || !hints.title.trim()) {
        throw new Error('title must be a non-empty string on a field');
      }
      hints.title = hints.title.trim();
    }

    if (hints.choices !== undefined) {
      const options = hints.choices;
      if (!Array.isArray(options) || options.length < 2 || options.some(option => typeof option !== 'string' || !option) ||
          new Set(options).size !== options.length || !options.includes(value)) {
        throw new Error('choices must be distinct strings and include the default value');
      }
    } else if (hints.asset !== undefined) {
      if (hints.asset !== true || typeof value !== 'string') throw new Error('asset: true requires a string setting');
    } else if (Object.hasOwn(hints, 'hidden') && hints.hidden !== true) {
      throw new Error('hidden must be true');
    }
    return hints;
  } catch (error) {
    throw new Error(`${path}: invalid @web metadata: ${error.message}`, { cause: error });
  }
}

export function settingText(node) {
  if (node?.items) return stringify(node, { lineWidth: 0 }).trim();
  return String(node?.value ?? '');
}
