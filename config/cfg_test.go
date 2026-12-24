package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rupor-github/gencfg"

	"github.com/rupor-github/fb2cng/v2/common"
)

func TestLoadConfiguration_NoFile(t *testing.T) {
	cfg, err := LoadConfiguration("")
	if err != nil {
		t.Fatalf("LoadConfiguration() with empty path error = %v", err)
	}

	if cfg == nil {
		t.Fatal("LoadConfiguration() returned nil config")
	}

	if cfg.Version != 1 {
		t.Errorf("Default config version = %d, want 1", cfg.Version)
	}
	if cfg.Document.Images.RasterizeSVG {
		t.Error("SVG rasterization must be opt-in")
	}
	if cfg.Document.Images.RasterFormat != common.RasterFormatAuto {
		t.Error("raster encoding must default to auto")
	}
	if cfg.Document.Markdown.Images != common.MarkdownImageModePlaceholder {
		t.Error("Markdown images must default to placeholders")
	}
}

func TestLoadConfiguration_MarkdownImages(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  common.MarkdownImageMode
		valid bool
	}{
		{value: "placeholder", want: common.MarkdownImageModePlaceholder, valid: true},
		{value: "external", want: common.MarkdownImageModeExternal, valid: true},
		{value: "embedded", want: common.MarkdownImageModeEmbedded, valid: true},
		{value: "invalid"},
		{value: `""`},
		{value: "42"},
		{value: "-1"},
	} {
		t.Run(tt.value, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(file, []byte("document:\n  markdown:\n    images: "+tt.value+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfiguration(file)
			if !tt.valid {
				if err == nil {
					t.Fatal("invalid Markdown image mode must be rejected")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Document.Markdown.Images != tt.want {
				t.Fatalf("Markdown images = %v, want %v", cfg.Document.Markdown.Images, tt.want)
			}
			dumped, err := Dump(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(dumped), "images: "+tt.value) || strings.Contains(string(dumped), "markdown: "+tt.value) {
				t.Fatalf("dump uses the wrong Markdown image configuration path:\n%s", dumped)
			}
			reloaded, err := unmarshalConfig(dumped, &Config{}, true)
			if err != nil {
				t.Fatal(err)
			}
			if reloaded.Document.Markdown.Images != tt.want {
				t.Fatalf("dump/reload changed Markdown images to %v", reloaded.Document.Markdown.Images)
			}
		})
	}
}

func TestLoadConfiguration_RejectsLegacyMarkdownImages(t *testing.T) {
	for _, tt := range []struct {
		name, yaml string
	}{
		{name: "legacy only", yaml: "document:\n  images:\n    markdown: external\n"},
		{name: "both paths", yaml: "document:\n  images:\n    markdown: external\n  markdown:\n    images: embedded\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(file, []byte(tt.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadConfiguration(file); err == nil || !strings.Contains(err.Error(), "field markdown not found") {
				t.Fatalf("legacy key error = %v, want unknown-field error", err)
			}
		})
	}
}

func TestLoadConfiguration_RasterFormat(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  common.RasterFormat
		valid bool
	}{
		{"auto", common.RasterFormatAuto, true},
		{"jpeg", common.RasterFormatJpeg, true},
		{"png", 0, false},
		{"invalid", 0, false},
		{`""`, 0, false},
		{"42", 0, false},
		{"-1", 0, false},
	} {
		t.Run(tt.value, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yaml")
			data := []byte("document:\n  images:\n    raster_format: " + tt.value + "\n")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfiguration(file)
			if !tt.valid {
				if err == nil {
					t.Fatal("invalid raster format must be rejected")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Document.Images.RasterFormat != tt.want {
				t.Fatalf("raster format = %v, want %v", cfg.Document.Images.RasterFormat, tt.want)
			}
			dumped, err := Dump(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(dumped), "raster_format: "+tt.value) {
				t.Fatalf("dump lost raster format: %s", dumped)
			}
		})
	}
}

func TestLoadConfiguration_WithFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	configContent := `version: 1
document:
  fix_zip: true
  images:
    use_broken: false
    remove_transparency: true
    rasterize_svg: true
    scale_factor: 1.5
    optimize: true
    jpeg_quality_level: 85
  footnotes:
    mode: float
    bodies: ["notes", "comments"]
logging:
  console:
    level: normal
  file:
    level: debug
    destination_template: /tmp/test.log
    panic_destination_template: /tmp/test-panic.log
    mode: append
reporting:
  destination_template: /tmp/test-report.zip
`

	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadConfiguration(configPath)
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}

	if cfg.Version != 1 {
		t.Errorf("Version = %d, want 1", cfg.Version)
	}

	if !cfg.Document.FixZip {
		t.Error("Expected FixZip to be true")
	}

	if cfg.Document.Images.ScaleFactor != 1.5 {
		t.Errorf("ScaleFactor = %f, want 1.5", cfg.Document.Images.ScaleFactor)
	}
	if !cfg.Document.Images.RasterizeSVG {
		t.Error("Expected RasterizeSVG to be true")
	}

	if cfg.Document.Images.JPEGQuality != 85 {
		t.Errorf("JPEGQuality = %d, want 85", cfg.Document.Images.JPEGQuality)
	}

	if cfg.Document.Footnotes.Mode != common.FootnotesModeFloat {
		t.Errorf("FootnotesMode = %d, want FootnotesModeFloat", cfg.Document.Footnotes.Mode)
	}

	if cfg.Document.TOCType != common.TOCTypeNormal {
		t.Errorf("Default TOCType = %s, want normal", cfg.Document.TOCType)
	}

	if len(cfg.Document.Footnotes.BodyNames) != 2 {
		t.Errorf("BodyNames length = %d, want 2", len(cfg.Document.Footnotes.BodyNames))
	}
}

func TestLoadConfiguration_TOCType(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want common.TOCType
	}{
		{name: "normal", yaml: "normal", want: common.TOCTypeNormal},
		{name: "old_kindle", yaml: "old_kindle", want: common.TOCTypeOldKindle},
		{name: "flat", yaml: "flat", want: common.TOCTypeFlat},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			configPath := filepath.Join(tmpDir, "config.yaml")
			configContent := `version: 1
document:
  toc_type: ` + tt.yaml + `
`

			if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
				t.Fatalf("Failed to write config file: %v", err)
			}

			cfg, err := LoadConfiguration(configPath)
			if err != nil {
				t.Fatalf("LoadConfiguration() error = %v", err)
			}
			if cfg.Document.TOCType != tt.want {
				t.Errorf("TOCType = %s, want %s", cfg.Document.TOCType, tt.want)
			}
		})
	}
}

func TestLoadConfiguration_NonExistentFile(t *testing.T) {
	_, err := LoadConfiguration("/nonexistent/config.yaml")
	if err == nil {
		t.Error("Expected error for nonexistent file")
	}
}

func TestLoadConfiguration_InvalidYAML(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "invalid.yaml")

	invalidYAML := `version: 1
document:
  fix_zip: true
  invalid indent
`

	if err := os.WriteFile(configPath, []byte(invalidYAML), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	_, err := LoadConfiguration(configPath)
	if err == nil {
		t.Error("Expected error for invalid YAML")
	}
}

func TestLoadConfiguration_UnknownFields(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "unknown.yaml")

	configWithUnknown := `version: 1
unknown_field: value
document:
  fix_zip: true
`

	if err := os.WriteFile(configPath, []byte(configWithUnknown), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	_, err := LoadConfiguration(configPath)
	if err == nil {
		t.Error("Expected error for unknown fields")
	}
}

func TestLoadConfiguration_ValidationError(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "invalid_values.yaml")

	// Invalid version number
	configWithInvalidVersion := `version: 2
document:
  fix_zip: true
`

	if err := os.WriteFile(configPath, []byte(configWithInvalidVersion), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	_, err := LoadConfiguration(configPath)
	if err == nil {
		t.Error("Expected validation error for invalid version")
	}
}

func TestLoadConfiguration_WithOptions(t *testing.T) {
	option := func(opts *gencfg.ProcessingOptions) {
		// Options are opaque, just test that we can pass them
	}

	cfg, err := LoadConfiguration("", option)
	if err != nil {
		t.Fatalf("LoadConfiguration() with options error = %v", err)
	}

	if cfg == nil {
		t.Fatal("LoadConfiguration() returned nil config")
	}
}

func TestPrepare(t *testing.T) {
	data, err := Prepare()
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}

	if len(data) == 0 {
		t.Error("Prepare() returned empty data")
	}

	// Verify it's valid YAML by trying to unmarshal
	cfg := &Config{}
	_, err = unmarshalConfig(data, cfg, true)
	if err != nil {
		t.Errorf("Prepared config is not valid: %v", err)
	}
}

func TestDump(t *testing.T) {
	cfg := &Config{
		Version: 1,
		Document: DocumentConfig{
			FixZip: true,
			Images: ImagesConfig{
				UseBroken:          false,
				RemoveTransparency: true,
				ScaleFactor:        1.0,
				Optimize:           true,
				JPEGQuality:        80,
			},
			Footnotes: FootnotesConfig{
				Mode:      0,
				BodyNames: []string{"notes"},
			},
		},
	}

	data, err := Dump(cfg)
	if err != nil {
		t.Fatalf("Dump() error = %v", err)
	}

	if len(data) == 0 {
		t.Error("Dump() returned empty data")
	}

	// Verify we can load it back
	cfg2 := &Config{}
	_, err = unmarshalConfig(data, cfg2, false)
	if err != nil {
		t.Errorf("Dumped config cannot be loaded: %v", err)
	}

	if cfg2.Version != cfg.Version {
		t.Errorf("Version mismatch after dump/load: got %d, want %d", cfg2.Version, cfg.Version)
	}
}

func TestUnmarshalConfig(t *testing.T) {
	t.Run("valid config without processing", func(t *testing.T) {
		data := []byte(`version: 1`)
		cfg := &Config{}

		result, err := unmarshalConfig(data, cfg, false)
		if err != nil {
			t.Errorf("unmarshalConfig() error = %v", err)
		}

		if result == nil {
			t.Fatal("unmarshalConfig() returned nil")
		}

		if result.Version != 1 {
			t.Errorf("Version = %d, want 1", result.Version)
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		data := []byte(`invalid: [yaml`)
		cfg := &Config{}

		_, err := unmarshalConfig(data, cfg, false)
		if err == nil {
			t.Error("Expected error for invalid YAML")
		}
	})
}

func TestConfig_DefaultValues(t *testing.T) {
	cfg, err := LoadConfiguration("")
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}

	// Check that default values are reasonable
	if cfg.Document.Images.ScaleFactor < 0 {
		t.Error("ScaleFactor should not be negative")
	}

	if cfg.Document.Images.JPEGQuality < 40 || cfg.Document.Images.JPEGQuality > 100 {
		t.Errorf("JPEGQuality = %d, should be between 40 and 100", cfg.Document.Images.JPEGQuality)
	}

	if cfg.Document.Images.Screen.DPI != 300 {
		t.Errorf("Screen.DPI = %d, want 300", cfg.Document.Images.Screen.DPI)
	}

	if cfg.Document.Footnotes.BodyNames == nil {
		t.Error("BodyNames should not be nil")
	}
}

func TestImagesConfig(t *testing.T) {
	img := ImagesConfig{
		UseBroken:          true,
		RemoveTransparency: false,
		ScaleFactor:        2.0,
		Optimize:           true,
		JPEGQuality:        90,
	}

	if !img.UseBroken {
		t.Error("UseBroken should be true")
	}
	if img.RemoveTransparency {
		t.Error("RemoveTransparency should be false")
	}
	if img.ScaleFactor != 2.0 {
		t.Errorf("ScaleFactor = %f, want 2.0", img.ScaleFactor)
	}
	if !img.Optimize {
		t.Error("Optimize should be true")
	}
	if img.JPEGQuality != 90 {
		t.Errorf("JPEGQuality = %d, want 90", img.JPEGQuality)
	}
}

func TestFootnotesConfig(t *testing.T) {
	fn := FootnotesConfig{
		Mode:      1,
		BodyNames: []string{"notes", "comments", "footnotes"},
	}

	if fn.Mode != 1 {
		t.Errorf("Mode = %d, want 1", fn.Mode)
	}

	if len(fn.BodyNames) != 3 {
		t.Errorf("BodyNames length = %d, want 3", len(fn.BodyNames))
	}

	expected := []string{"notes", "comments", "footnotes"}
	for i, name := range fn.BodyNames {
		if name != expected[i] {
			t.Errorf("BodyNames[%d] = %s, want %s", i, name, expected[i])
		}
	}
}

func TestDocumentConfig(t *testing.T) {
	doc := DocumentConfig{
		FixZip: true,
		Images: ImagesConfig{
			ScaleFactor: 1.5,
		},
		Footnotes: FootnotesConfig{
			Mode: 2,
		},
	}

	if !doc.FixZip {
		t.Error("FixZip should be true")
	}
	if doc.Images.ScaleFactor != 1.5 {
		t.Errorf("Images.ScaleFactor = %f, want 1.5", doc.Images.ScaleFactor)
	}
	if doc.Footnotes.Mode != 2 {
		t.Errorf("Footnotes.Mode = %d, want 2", doc.Footnotes.Mode)
	}
}

func TestLoadConfiguration_MergeWithDefaults(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "partial.yaml")

	// Partial config that only overrides some values
	partialConfig := `version: 1
document:
  fix_zip: false
`

	if err := os.WriteFile(configPath, []byte(partialConfig), 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	cfg, err := LoadConfiguration(configPath)
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}

	// Check that explicitly set value is used
	if cfg.Document.FixZip {
		t.Error("Expected FixZip to be false from config file")
	}

	// Check that default values are still present for unspecified fields
	if cfg.Document.Images.ScaleFactor < 0 {
		t.Error("ScaleFactor should have default value")
	}
}

func TestOutputFmt_String(t *testing.T) {
	tests := []struct {
		fmt      common.OutputFmt
		expected string
	}{
		{common.OutputFmtEpub2, "epub2"},
		{common.OutputFmtEpub3, "epub3"},
		{common.OutputFmtKepub, "kepub"},
		{common.OutputFmtKepub3, "kepub3"},
		{common.OutputFmtKfx, "kfx"},
		{common.OutputFmtAzw8, "azw8"},
		{common.OutputFmtPdf, "pdf"},
		{common.OutputFmtTxt, "txt"},
		{common.OutputFmtMd, "md"},
		{common.OutputFmt(99), "OutputFmt(99)"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			got := tt.fmt.String()
			if got != tt.expected {
				t.Errorf("String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestMarkdownImageMode_String(t *testing.T) {
	tests := []struct {
		mode     common.MarkdownImageMode
		expected string
	}{
		{common.MarkdownImageModePlaceholder, "placeholder"},
		{common.MarkdownImageModeExternal, "external"},
		{common.MarkdownImageModeEmbedded, "embedded"},
		{common.MarkdownImageMode(99), "MarkdownImageMode(99)"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.mode.String(); got != tt.expected {
				t.Errorf("String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestOutputFmt_IsValid(t *testing.T) {
	tests := []struct {
		fmt   common.OutputFmt
		valid bool
	}{
		{common.OutputFmtEpub2, true},
		{common.OutputFmtEpub3, true},
		{common.OutputFmtKepub, true},
		{common.OutputFmtKepub3, true},
		{common.OutputFmtKfx, true},
		{common.OutputFmtAzw8, true},
		{common.OutputFmtPdf, true},
		{common.OutputFmtTxt, true},
		{common.OutputFmtMd, true},
		{common.OutputFmt(99), false},
		{common.OutputFmt(-1), false},
	}

	for _, tt := range tests {
		t.Run(tt.fmt.String(), func(t *testing.T) {
			got := tt.fmt.IsValid()
			if got != tt.valid {
				t.Errorf("IsValid() = %v, want %v", got, tt.valid)
			}
		})
	}
}

func TestParseOutputFmt(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		expected  common.OutputFmt
		shouldErr bool
	}{
		{"epub2 lowercase", "epub2", common.OutputFmtEpub2, false},
		{"EPUB2 uppercase", "EPUB2", common.OutputFmtEpub2, false},
		{"epub3", "epub3", common.OutputFmtEpub3, false},
		{"kepub", "kepub", common.OutputFmtKepub, false},
		{"kepub3", "kepub3", common.OutputFmtKepub3, false},
		{"kfx", "kfx", common.OutputFmtKfx, false},
		{"azw8", "azw8", common.OutputFmtAzw8, false},
		{"pdf", "pdf", common.OutputFmtPdf, false},
		{"txt", "txt", common.OutputFmtTxt, false},
		{"md", "md", common.OutputFmtMd, false},
		{"invalid", "invalid", common.OutputFmt(0), true},
		{"empty", "", common.OutputFmt(0), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := common.ParseOutputFmt(tt.input)
			if tt.shouldErr {
				if err == nil {
					t.Error("Expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if got != tt.expected {
					t.Errorf("common.ParseOutputFmt(%q) = %v, want %v", tt.input, got, tt.expected)
				}
			}
		})
	}
}

func TestMustParseOutputFmt(t *testing.T) {
	t.Run("valid value", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("common.MustParseOutputFmt panicked unexpectedly: %v", r)
			}
		}()
		got := common.MustParseOutputFmt("epub2")
		if got != common.OutputFmtEpub2 {
			t.Errorf("common.MustParseOutputFmt(\"epub2\") = %v, want %v", got, common.OutputFmtEpub2)
		}
	})

	t.Run("invalid value panics", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("common.MustParseOutputFmt should have panicked")
			}
		}()
		common.MustParseOutputFmt("invalid")
	})
}

func TestOutputFmt_MarshalText(t *testing.T) {
	tests := []struct {
		fmt      common.OutputFmt
		expected string
	}{
		{common.OutputFmtEpub2, "epub2"},
		{common.OutputFmtEpub3, "epub3"},
		{common.OutputFmtKepub, "kepub"},
		{common.OutputFmtKepub3, "kepub3"},
		{common.OutputFmtKfx, "kfx"},
		{common.OutputFmtAzw8, "azw8"},
		{common.OutputFmtPdf, "pdf"},
		{common.OutputFmtTxt, "txt"},
		{common.OutputFmtMd, "md"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			got, err := tt.fmt.MarshalText()
			if err != nil {
				t.Errorf("MarshalText() error = %v", err)
			}
			if string(got) != tt.expected {
				t.Errorf("MarshalText() = %q, want %q", string(got), tt.expected)
			}
		})
	}
}

func TestOutputFmt_UnmarshalText(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		expected  common.OutputFmt
		shouldErr bool
	}{
		{"epub2", "epub2", common.OutputFmtEpub2, false},
		{"epub3", "epub3", common.OutputFmtEpub3, false},
		{"kepub", "kepub", common.OutputFmtKepub, false},
		{"kepub3", "kepub3", common.OutputFmtKepub3, false},
		{"kfx", "kfx", common.OutputFmtKfx, false},
		{"azw8", "azw8", common.OutputFmtAzw8, false},
		{"pdf", "pdf", common.OutputFmtPdf, false},
		{"txt", "txt", common.OutputFmtTxt, false},
		{"md", "md", common.OutputFmtMd, false},
		{"invalid", "invalid", common.OutputFmt(0), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fmt common.OutputFmt
			err := fmt.UnmarshalText([]byte(tt.input))
			if tt.shouldErr {
				if err == nil {
					t.Error("Expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("UnmarshalText() error = %v", err)
				}
				if fmt != tt.expected {
					t.Errorf("UnmarshalText(%q) = %v, want %v", tt.input, fmt, tt.expected)
				}
			}
		})
	}
}

func TestOutputFmtNames(t *testing.T) {
	names := common.OutputFmtNames()
	expected := []string{"epub2", "epub3", "kepub", "kepub3", "kfx", "azw8", "pdf", "txt", "md", "azw3"}

	if len(names) != len(expected) {
		t.Errorf("common.OutputFmtNames() length = %d, want %d", len(names), len(expected))
	}

	for i, name := range expected {
		if names[i] != name {
			t.Errorf("common.OutputFmtNames()[%d] = %q, want %q", i, names[i], name)
		}
	}
}

func TestOutputFmt_IsKindle(t *testing.T) {
	tests := []struct {
		fmt      common.OutputFmt
		expected bool
	}{
		{common.OutputFmtEpub2, false},
		{common.OutputFmtEpub3, false},
		{common.OutputFmtKepub, false},
		{common.OutputFmtKepub3, false},
		{common.OutputFmtKfx, true},
		{common.OutputFmtAzw8, true},
		{common.OutputFmtPdf, false},
		{common.OutputFmtTxt, false},
		{common.OutputFmtMd, false},
	}

	for _, tt := range tests {
		t.Run(tt.fmt.String(), func(t *testing.T) {
			got := tt.fmt.IsKindle()
			if got != tt.expected {
				t.Errorf("IsKindle() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestOutputFmt_EPUBHelpers(t *testing.T) {
	tests := []struct {
		fmt   common.OutputFmt
		epub3 bool
		kobo  bool
	}{
		{common.OutputFmtEpub2, false, false},
		{common.OutputFmtEpub3, true, false},
		{common.OutputFmtKepub, false, true},
		{common.OutputFmtKepub3, true, true},
		{common.OutputFmtKfx, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.fmt.String(), func(t *testing.T) {
			if got := tt.fmt.IsEPUB3(); got != tt.epub3 {
				t.Errorf("IsEPUB3() = %v, want %v", got, tt.epub3)
			}
			if got := tt.fmt.IsKobo(); got != tt.kobo {
				t.Errorf("IsKobo() = %v, want %v", got, tt.kobo)
			}
		})
	}
}

func TestOutputFmt_Ext(t *testing.T) {
	tests := []struct {
		fmt      common.OutputFmt
		expected string
	}{
		{common.OutputFmtEpub2, ".epub"},
		{common.OutputFmtEpub3, ".epub"},
		{common.OutputFmtKepub, ".kepub.epub"},
		{common.OutputFmtKepub3, ".kepub.epub"},
		{common.OutputFmtKfx, ".kfx"},
		{common.OutputFmtAzw8, ".azw8"},
		{common.OutputFmtPdf, ".pdf"},
		{common.OutputFmtTxt, ".txt"},
		{common.OutputFmtMd, ".md"},
	}

	for _, tt := range tests {
		t.Run(tt.fmt.String(), func(t *testing.T) {
			got := tt.fmt.Ext()
			if got != tt.expected {
				t.Errorf("Ext() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestOutputFmt_Ext_Panic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("Ext() should panic for invalid format")
		}
	}()
	invalidFmt := common.OutputFmt(99)
	invalidFmt.Ext()
}

func TestUnmarshalConfig_WrapsValidationError(t *testing.T) {
	// version: 99 will fail validation (validate:"eq=1").
	// unmarshalConfig should wrap the validation error with context.
	data := []byte("version: 99\n")
	cfg := &Config{}

	_, err := unmarshalConfig(data, cfg, true)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	// After the fix, the error should be wrapped so that the underlying
	// validation error is reachable via errors.Unwrap / errors.Is.
	// At minimum, the message should contain wrapping context.
	if !strings.Contains(err.Error(), "validat") {
		t.Errorf("expected error to mention validation, got: %v", err)
	}

	// The error should preserve the chain — errors.Unwrap should return non-nil.
	if errors.Unwrap(err) == nil {
		t.Errorf("expected wrapped error (errors.Unwrap non-nil), got bare error: %v", err)
	}
}

func TestResolveArtifactTemplates(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	started := time.Date(2026, 6, 25, 14, 30, 12, 0, time.UTC)
	cfg := &Config{
		Logging: LoggingConfig{
			FileLogger: LoggerConfig{
				DestinationTemplate:      `logs/{{ .SourceFile }}.{{ .Format }}.{{ .Unique }}.log`,
				PanicDestinationTemplate: `logs/{{ .SourceFile }}.{{ .Unique }}.panic.log`,
			},
		},
		Reporting: ReporterConfig{
			DestinationTemplate: `reports/{{ .SourceFile }}.{{ .Command }}.zip`,
		},
	}

	err := cfg.ResolveArtifactTemplates(ArtifactTemplateValues{
		Started: started,
		Command: "convert",
		Format:  common.OutputFmtPdf,
		Source:  "/books/Test Book.fb2",
	})
	if err != nil {
		t.Fatalf("ResolveArtifactTemplates() error = %v", err)
	}

	pid := os.Getpid()
	if want := fmt.Sprintf("logs/Test Book.pdf.20260625T143012.%d.log", pid); cfg.Logging.FileLogger.Destination() != want {
		t.Errorf("log destination = %q, want %q", cfg.Logging.FileLogger.Destination(), want)
	}
	if want := fmt.Sprintf("logs/Test Book.20260625T143012.%d.panic.log", pid); cfg.Logging.FileLogger.PanicDestination() != want {
		t.Errorf("panic destination = %q, want %q", cfg.Logging.FileLogger.PanicDestination(), want)
	}
	if want := "reports/Test Book.convert.zip"; cfg.Reporting.Destination() != want {
		t.Errorf("report destination = %q, want %q", cfg.Reporting.Destination(), want)
	}
	for _, name := range []string{"logs", "reports"} {
		if info, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("artifact directory %q was not created in the test temporary directory: %v", name, err)
		} else if !info.IsDir() {
			t.Errorf("artifact path %q is not a directory", name)
		}
	}
}

func TestResolveArtifactTemplates_DefaultsPanicDestination(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := &Config{
		Logging: LoggingConfig{
			FileLogger: LoggerConfig{DestinationTemplate: `{{ .AppName }}.log`},
		},
		Reporting: ReporterConfig{DestinationTemplate: `{{ .AppName }}-report.zip`},
	}

	if err := cfg.ResolveArtifactTemplates(ArtifactTemplateValues{}); err != nil {
		t.Fatalf("ResolveArtifactTemplates() error = %v", err)
	}
	if got, want := cfg.Logging.FileLogger.PanicDestination(), "fbc-panic.log"; got != want {
		t.Errorf("panic destination = %q, want %q", got, want)
	}
}

func TestCleanFileName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"normal", "book.fb2", "book.fb2"},
		{"NUL stripped", "book\x00.fb2", "book.fb2"},
		{"all invalid", "\x00\x00\x00", "_bad_file_name_"},
		{"empty", "", "_bad_file_name_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CleanFileName(tt.in)
			if got != tt.want {
				t.Errorf("CleanFileName(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
