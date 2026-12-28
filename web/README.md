# Browser converter

Build from the repository root on Linux with the project's Go toolchain and Node.js 24:

```sh
env -u TERM go tool task web-build
python3 -m http.server 8080 --bind 127.0.0.1 --directory build/site
```

Open [http://127.0.0.1:8080/fb2cng/](http://127.0.0.1:8080/fb2cng/).
The server only hosts static files. The first conversion or configuration preview
loads the WebAssembly converter. All conversion happens in the browser.

Select `testdata/_Test.fb2` (or a ZIP containing one FB2) and try the format
picker. In Settings, import a YAML file or edit the options and save a preset.
For example, this override requests a visible contents page:

```yaml
document:
  toc_page:
    placement: before
```

Use **Show effective YAML** to check the merged configuration. Under Settings,
save a preset and then open its **Saved attachments** to add any stylesheet,
cover, or vignette the configuration refers to. Use the listed paths in the
settings. Add a folder if a stylesheet uses relative paths to fonts or images.
**Replace** keeps a file's saved path; **Replace folder** updates the entire
folder under its original path. The browser uses these files automatically,
including after reload. Files attached under Convert are temporary and take
precedence at matching paths.

Presets and their attachments remain in this browser. **Export YAML** exports
only the settings for reuse in the CLI, where you pick the format separately.
Clearing this site's browser data removes both presets and saved attachments.

The browser downloads one file per converted book. Imported requests for AZW3 APNX files
are disabled; Markdown external images become placeholders. Select embedded
images to keep Markdown images in its single download.

Under **Convert → Diagnostics**, choose which messages appear in the
**Conversion log**. Enable **Create a debug report** to make a separate ZIP
available after the conversion succeeds or reports an error. The ZIP includes
a full debug log regardless of the display level, the configuration, and any
available conversion files. It stays in the browser until you download it.
Review it before sharing it, since it can include book content.

## Configuration editor metadata

Maintain the editor in [`config/config.yaml.tmpl`](../config/config.yaml.tmpl).
YAML mappings form the groups, YAML values supply defaults and basic control
types, and ordinary comments are help text. Rewording a help comment cannot
change the control. For exceptions, put one inline `@web:` directive on the
setting:

```yaml
document:
  # Optional replacement stylesheet. Leave empty to use the default.
  stylesheet_path: "" # @web: {asset: true}
  toc_page:
    placement: none # @web: {title: "TOC placement", choices: [none, before, after]}
  page_map:
    adobe_de: false # @web: {title: "Adobe DE"}
  azw3:
    apnx: none # @web: {hidden: true}
```

- `choices` supplies the dropdown values in order. They must be distinct
  strings and include the YAML default.
- `asset: true` marks a string as the name or path of a file the user can attach.
  Use an empty string as the default for an optional file.
- `hidden: true` skips a setting in the editor. Browser conversion rules are
  still enforced by Go.
- `title` changes the field's display name and is searchable in the editor.
  It keeps the original YAML key and can be combined with another property.

The web build checks the directives after `fbc dumpconfig --default` so an
invalid directive fails the build with the setting path.

### Writing help

Write help as Markdown in the comments above the setting. Begin with a short
paragraph that fits next to the control. Use a blank `#` comment to separate
paragraphs, `###` headings to organize longer explanations, bulleted lists for
choices or variables, and backticks for setting names and code. Write named
list items as `` - `name`: description `` so the browser can highlight the name:

```yaml
# Choose where to add the visible table of contents.
#
# - `none`: do not add one.
# - `before`: add it at the beginning of the book.
# - `after`: add it at the end of the book.
placement: none # @web: {choices: [none, before, after]}
```

Longer details appear under **More help**. Within a paragraph, the browser
rewraps the source lines to fit the screen. `NOTE:` is emphasized in prose.

For section help, put the comments just below the section key and leave a
blank YAML line before the first setting's help. Use a bare `#` between
paragraphs within the same help block:

```yaml
metainformation:
  # These settings control the book metadata.

  # Format the title stored in the ebook.
  title_template: ""
```

Start each line of a CLI-only paragraph with `##`. Use `##` by itself for
a blank line in CLI-only help. These lines stay in `fbc dumpconfig --default`
and are skipped by the browser. Use `# ## Heading` or `# ### Heading` (with
a space after the YAML comment marker) for a heading shown in the web editor.

## Checking downloads

Use the validators in `testdata/`: `run_epubcheck.sh` for EPUB and KEPUB,
`run_kindleunpack.sh` for AZW3, `run_kfx_input.py` for KFX and AZW8, and
`run_pdf_check.sh --require-metadata` for PDF. Open TXT and Markdown in a text
editor. Check both a valid single-book ZIP and rejection of a multi-book ZIP.

## Pages

In repository **Settings → Pages**, set the publishing source to
**GitHub Actions**. In **Settings → Environments → github-pages**, add a
**Tag** rule for `v*` under **Selected branches and tags**. The workflows
still filter for `v*.*.*`. Keep the default branch allowed if you want to
deploy from a manual run.

Push a new `v*.*.*` tag on a release commit that contains both workflow files.
The release workflow publishes the native packages, and the **Browser
converter** workflow builds and deploys Pages from the same tag. You can also
run **Browser converter** manually; a manual run deploys only from the
default branch.
