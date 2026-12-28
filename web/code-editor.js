import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
import { Compartment } from '@codemirror/state';
import { EditorView, keymap, ViewPlugin } from '@codemirror/view';
import goTemplate from '@shikijs/langs/go-template';
import yaml from '@shikijs/langs/yaml';
import dark from '@shikijs/themes/github-dark';
import light from '@shikijs/themes/github-light';
import shiki, { synchronousHighlightEffect } from 'codemirror-shiki';
import { createHighlighterCore } from 'shiki/core';
import { createJavaScriptRegexEngine } from 'shiki/engine/javascript';

// Shiki's Go template grammar covers the contents of actions. Keep surrounding text plain.
const templateLanguage = {
  name: 'fb2cng-template',
  scopeName: 'text.fb2cng-template',
  patterns: [{
    begin: '\\{\\{-?',
    end: '-?\\}\\}',
    beginCaptures: { 0: { name: 'punctuation.section.embedded.begin.go-template' } },
    endCaptures: { 0: { name: 'punctuation.section.embedded.end.go-template' } },
    patterns: [{ include: 'source.go-template' }],
  }],
};
const highlighter = createHighlighterCore({
  langs: [goTemplate, templateLanguage, yaml],
  themes: [light, dark],
  engine: createJavaScriptRegexEngine(),
});
const renderer = await highlighter;

const darkMode = matchMedia('(prefers-color-scheme: dark)');

function appearance(language) {
  const theme = darkMode.matches ? dark : light;
  return [
    EditorView.theme({ '&': { backgroundColor: theme.colors['editor.background'], color: theme.colors['editor.foreground'] } },
      { dark: darkMode.matches }),
    shiki({ highlighter, language, theme: theme.name }),
  ];
}

export function mountCodeEditor(parent, labelId, textarea, language, onChange) {
  const grammar = language === 'go-template' ? templateLanguage.name : language;
  const theme = new Compartment();
  return new EditorView({
    parent,
    doc: textarea.value,
    selection: { anchor: textarea.selectionStart, head: textarea.selectionEnd },
    extensions: [
      history(),
      keymap.of([...defaultKeymap, ...historyKeymap]),
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({ 'aria-labelledby': labelId, spellcheck: 'false', autocapitalize: 'off' }),
      theme.of(appearance(grammar)),
      ViewPlugin.define(view => {
        const update = () => view.dispatch({
          effects: [theme.reconfigure(appearance(grammar)), synchronousHighlightEffect.of(null)],
        });
        darkMode.addEventListener('change', update);
        return { destroy: () => darkMode.removeEventListener('change', update) };
      }),
      EditorView.updateListener.of(update => {
        if (update.docChanged) onChange(update.state.doc.toString());
      }),
    ],
  });
}

export function highlightYAML(source) {
  return renderer.codeToHtml(source, { lang: 'yaml', themes: { light: light.name, dark: dark.name } });
}
