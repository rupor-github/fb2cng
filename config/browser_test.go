package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fbc/common"
)

func TestLoadBrowserConfiguration(t *testing.T) {
	t.Run("only produces single-file output", func(t *testing.T) {
		cfg, _, notices, err := LoadBrowserConfiguration(ConfigTmpl, []byte(`
document:
  azw3:
    apnx: eink
  markdown:
    images: external
  toc_page:
    placement: before
`), func(path string) (string, error) {
			t.Fatalf("unexpected asset %q", path)
			return "", nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Document.AZW3.APNX != "none" || cfg.Document.Markdown.Images != common.MarkdownImageModePlaceholder {
			t.Fatalf("sidecars remain enabled: %+v, %+v", cfg.Document.AZW3, cfg.Document.Markdown)
		}
		if cfg.Document.TOCPage.Placement != common.TOCPagePlacementBefore || len(notices) != 2 {
			t.Fatalf("unexpected merged configuration or notices: %+v, %v", cfg.Document.TOCPage, notices)
		}
	})

	t.Run("validates selected files and preserves paths in the preview", func(t *testing.T) {
		const desktop = "/desktop/styles/book.css"
		selected := filepath.Join(t.TempDir(), "book.css")
		if err := os.WriteFile(selected, []byte("p { color: red }"), 0644); err != nil {
			t.Fatal(err)
		}
		cfg, effective, _, err := LoadBrowserConfiguration(
			ConfigTmpl, []byte("document:\n  stylesheet_path: "+desktop+"\n"),
			func(path string) (string, error) {
				if path != desktop {
					t.Fatalf("unexpected asset %q", path)
				}
				return selected, nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Document.StylesheetPath != selected || !strings.Contains(string(effective), desktop) {
			t.Fatalf("expected selected path for conversion and desktop path in the preview")
		}
	})

	t.Run("reports missing references", func(t *testing.T) {
		missing := errors.New("select custom.css")
		_, _, _, err := LoadBrowserConfiguration(
			ConfigTmpl, []byte("document:\n  stylesheet_path: custom.css\n"),
			func(string) (string, error) { return "", missing },
		)
		if !errors.Is(err, missing) {
			t.Fatalf("expected missing file error, got %v", err)
		}
	})

	t.Run("rejects unknown YAML keys", func(t *testing.T) {
		_, _, _, err := LoadBrowserConfiguration(ConfigTmpl, []byte("document:\n  unknown: true\n"), nil)
		if err == nil || !strings.Contains(err.Error(), "field unknown not found") {
			t.Fatalf("expected unknown field error, got %v", err)
		}
	})
}
