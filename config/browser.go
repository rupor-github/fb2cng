package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"fbc/common"
)

// LoadBrowserConfiguration merges overrides onto already expanded defaults.
// The filesystem paths used for conversion are supplied by the browser job;
// the effective YAML keeps the original paths for display.
func LoadBrowserConfiguration(
	defaults, overrides []byte, resolveAsset func(string) (string, error),
) (*Config, []byte, []string, error) {
	cfg, err := unmarshalConfig(defaults, &Config{}, false)
	if err != nil {
		return nil, nil, nil, err
	}
	desktop := *cfg
	if len(bytes.TrimSpace(overrides)) > 0 {
		if _, err := unmarshalConfig(overrides, cfg, false); err != nil && !errors.Is(err, io.EOF) {
			return nil, nil, nil, err
		}
	}
	cfg.Logging = desktop.Logging
	cfg.Reporting = desktop.Reporting

	var notices []string
	if cfg.Document.AZW3.APNX != "none" {
		cfg.Document.AZW3.APNX = "none"
		notices = append(notices, "APNX is disabled in the browser.")
	}
	if cfg.Document.Markdown.Images == common.MarkdownImageModeExternal {
		cfg.Document.Markdown.Images = common.MarkdownImageModePlaceholder
		notices = append(notices, "External Markdown images were changed to placeholders.")
	}

	paths := browserAssetPaths(&cfg.Document)
	originals := make([]string, len(paths))
	for i, file := range paths {
		originals[i] = *file.path
		if *file.path == "" || file.allowBuiltin && *file.path == "builtin" {
			continue
		}
		resolved, err := resolveAsset(*file.path)
		if err != nil {
			return nil, nil, notices, err
		}
		*file.path = resolved
	}
	if err := validateConfig(cfg); err != nil {
		return nil, nil, notices, err
	}
	effective := *cfg
	for i, file := range browserAssetPaths(&effective.Document) {
		*file.path = originals[i]
	}
	data, err := Dump(&effective)
	if err != nil {
		return nil, nil, notices, fmt.Errorf("unable to dump browser configuration: %w", err)
	}
	return cfg, data, notices, nil
}

type browserAssetPath struct {
	path         *string
	allowBuiltin bool
}

func browserAssetPaths(doc *DocumentConfig) []browserAssetPath {
	paths := []browserAssetPath{{path: &doc.StylesheetPath}, {path: &doc.Images.Cover.DefaultImagePath}}
	for _, group := range []*VignettePositions{&doc.Vignettes.Book, &doc.Vignettes.Chapter, &doc.Vignettes.Section} {
		for _, field := range []*string{&group.TitleTop, &group.TitleBottom, &group.End} {
			paths = append(paths, browserAssetPath{path: field, allowBuiltin: true})
		}
	}
	return paths
}
