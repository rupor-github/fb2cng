import MarkdownIt from 'markdown-it';

const markdown = new MarkdownIt({ html: false }).disable('image');
const renderText = markdown.renderer.rules.text;
markdown.renderer.rules.text = (...args) =>
  renderText(...args).replace(/\bNOTE:(?=\s|$)/g, '<em class="help-note">NOTE:</em>');

// Keep a short opening paragraph beside the control and put the remaining
// Markdown blocks in the expandable help.
export function formatHelp(description) {
  const env = {};
  const tokens = markdown.parse(description, env);
  for (const [index, token] of tokens.entries()) {
    if (token.type !== 'list_item_open' || tokens[index + 1]?.type !== 'paragraph_open') continue;
    const [name, separator] = tokens[index + 2].children ?? [];
    if (name?.type === 'code_inline' && separator?.type === 'text' && /^:(?:\s|$)/.test(separator.content)) {
      name.attrSet('class', 'help-list-name');
    }
  }
  const hasIntro = tokens[0]?.type === 'paragraph_open' && tokens[1].content.length <= 180;
  const introduction = hasIntro ? tokens.splice(0, 3) : [];
  return {
    introduction: markdown.renderer.render(introduction, markdown.options, env),
    details: markdown.renderer.render(tokens, markdown.options, env),
  };
}
