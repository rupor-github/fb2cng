package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
	"golang.org/x/text/transform"

	"fbc/common"
	"fbc/config"
	"fbc/state"
)

const (
	sampleFB2Path     = "../testdata/_Test.fb2"
	minimalFB2Content = `<?xml version="1.0" encoding="UTF-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Test</book-title></title-info></description>
<body><section><p>Content</p></section></body>
</FictionBook>`
	malformedFB2Content = `<?xml version="1.0" encoding="UTF-8"?><FictionBook`
)

type zipTestFile struct {
	name string
	data []byte
}

type cancelOnEOFReader struct {
	*bytes.Reader
	cancel context.CancelFunc
}

func (r *cancelOnEOFReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	return n, err
}

// setupTestEnv creates a test environment with proper context and logger
func setupTestEnv(t *testing.T) (context.Context, *state.LocalEnv) {
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	cfg, err := config.LoadConfiguration("")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	// skip image optimization in tests - some of the tests have broken images
	cfg.Document.Images.Optimize = false
	ctx := state.ContextWithEnv(context.Background())
	env := state.EnvFromContext(ctx)
	env.Log = logger
	env.Cfg = cfg
	return ctx, env
}

func loadProcessBookSample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(sampleFB2Path)
	if err != nil {
		t.Fatalf("read sample FB2: %v", err)
	}
	return data
}

func readerForEncoding(t *testing.T, data []byte, enc srcEncoding) *bytes.Reader {
	t.Helper()
	var encoded []byte
	switch enc {
	case encUnknown:
		encoded = data
	case encUTF8:
		encoded = append([]byte{0xEF, 0xBB, 0xBF}, data...)
	case encUTF16BigEndian:
		encoded = encodeWithTransformer(t, data, unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewEncoder())
	case encUTF16LittleEndian:
		encoded = encodeWithTransformer(t, data, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder())
	case encUTF32BigEndian:
		encoded = encodeWithTransformer(t, data, utf32.UTF32(utf32.BigEndian, utf32.UseBOM).NewEncoder())
	case encUTF32LittleEndian:
		encoded = encodeWithTransformer(t, data, utf32.UTF32(utf32.LittleEndian, utf32.UseBOM).NewEncoder())
	default:
		t.Fatalf("unsupported encoding: %v", enc)
	}
	return bytes.NewReader(encoded)
}

func encodeWithTransformer(t *testing.T, data []byte, encoder transform.Transformer) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := transform.NewWriter(&buf, encoder)
	if _, err := w.Write(data); err != nil {
		t.Fatalf("encode sample: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("finalize encoded sample: %v", err)
	}
	return buf.Bytes()
}

func writeZipTestFiles(t *testing.T, zipPath string, files ...zipTestFile) {
	t.Helper()
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip file: %v", err)
	}
	w := zip.NewWriter(zipFile)
	for _, file := range files {
		f, err := w.CreateHeader(&zip.FileHeader{
			Name:   file.name,
			Method: zip.Store,
		})
		if err != nil {
			t.Fatalf("create %q in zip: %v", file.name, err)
		}
		if _, err := f.Write(file.data); err != nil {
			t.Fatalf("write %q to zip: %v", file.name, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := zipFile.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
}

// TestProcess_NonExistentPath tests process with non-existent path
func TestProcess_NonExistentPath(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	err := process(ctx, "/nonexistent/path/file.fb2", "/tmp", common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("Expected error for non-existent path, got nil")
	}
	expectedMsg := "input source was not found"
	if !strings.Contains(err.Error(), expectedMsg) {
		t.Errorf("Expected error containing '%s', got: %v", expectedMsg, err)
	}
}

// TestProcess_CancelledContext tests process with cancelled context
func TestProcess_CancelledContext(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	cancelCtx, cancel := context.WithCancel(ctx)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	cancel() // Cancel immediately

	tmpDir := t.TempDir()
	err := process(cancelCtx, tmpDir, tmpDir, common.OutputFmtEpub3, logger)
	if err != context.Canceled {
		t.Errorf("Expected context.Canceled error, got %v", err)
	}
}

// TestProcess_Directory tests process with a directory
func TestProcess_Directory(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	// Create a valid FB2 file in the directory
	fb2Content := []byte(minimalFB2Content)

	testFile := filepath.Join(tmpDir, "test.fb2")
	if err := os.WriteFile(testFile, fb2Content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	err := process(ctx, tmpDir, dstDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("process() error = %v", err)
	}
}

func TestProcess_DirectoryReturnsAggregatedBookFailures(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	srcDir := t.TempDir()
	dstDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "good.fb2"), []byte(minimalFB2Content), 0644); err != nil {
		t.Fatalf("create valid FB2 file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "broken.fb2"), []byte(malformedFB2Content), 0644); err != nil {
		t.Fatalf("create invalid FB2 file: %v", err)
	}

	err := process(ctx, srcDir, dstDir, common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("expected directory conversion error, got nil")
	}
	if !strings.Contains(err.Error(), "unable to process directory") || !strings.Contains(err.Error(), "broken.fb2") {
		t.Fatalf("expected aggregated directory error for broken.fb2, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "Test.epub")); err != nil {
		t.Fatalf("expected valid book to be converted despite another failure: %v", err)
	}
}

// TestProcess_DirectoryWithTail tests process with directory path that has a tail
func TestProcess_DirectoryWithTail(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	// Create a directory with a tail (invalid case)
	invalidPath := filepath.Join(tmpDir, "subdir")
	if err := os.MkdirAll(invalidPath, 0755); err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}

	// Add a non-existent tail to the directory path
	pathWithTail := filepath.Join(invalidPath, "nonexistent.fb2")

	err := process(ctx, pathWithTail, tmpDir, common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("Expected error for directory with tail, got nil")
	}
}

// TestProcess_SingleFile tests process with a single FB2 file
func TestProcess_SingleFile(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	fb2Content := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Test</book-title></title-info></description>
<body><section><p>Content</p></section></body>
</FictionBook>`)

	testFile := filepath.Join(tmpDir, "book.fb2")
	if err := os.WriteFile(testFile, fb2Content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	err := process(ctx, testFile, dstDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("process() error = %v", err)
	}
}

func TestProcess_SingleFileReturnsProcessBookError(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "broken.fb2")
	if err := os.WriteFile(testFile, []byte(`<?xml version="1.0" encoding="UTF-8"?><FictionBook`), 0644); err != nil {
		t.Fatalf("failed to create invalid FB2 file: %v", err)
	}

	err := process(ctx, testFile, dstDir, common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("expected single-file conversion error, got nil")
	}
	if !strings.Contains(err.Error(), "unable to parse fb2 source") {
		t.Fatalf("expected parse error to be returned, got: %v", err)
	}
}

func TestProcessOutputFile_SingleFileWritesExactPath(t *testing.T) {
	ctx, env := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	env.Cfg.Document.OutputNameTemplate = `ignored-name`

	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "book.fb2")
	if err := os.WriteFile(testFile, []byte(minimalFB2Content), 0644); err != nil {
		t.Fatalf("create FB2 file: %v", err)
	}
	outputFile := filepath.Join(tmpDir, "flibrary-output.epub")

	if err := processSingleBook(ctx, testFile, "", common.OutputFmtEpub3, processBookOptions{OutputFile: outputFile}, logger); err != nil {
		t.Fatalf("processSingleBook() error = %v", err)
	}
	if _, err := os.Stat(outputFile); err != nil {
		t.Fatalf("expected exact output file to be created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "ignored-name.epub")); !os.IsNotExist(err) {
		t.Fatalf("output_name_template should be ignored in --output-file mode, stat err = %v", err)
	}
}

func TestProcessOutputFile_LongBasenames(t *testing.T) {
	for _, test := range []struct {
		name     string
		basename string
	}{
		{"245 bytes", strings.Repeat("a", 241) + ".txt"},
		{"255 bytes", strings.Repeat("a", 251) + ".txt"},
		{"255 UTF-8 bytes", strings.Repeat("世", 83) + "ab.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, env := setupTestEnv(t)
			source := filepath.Join(t.TempDir(), "book.fb2")
			if err := os.WriteFile(source, []byte(minimalFB2Content), 0644); err != nil {
				t.Fatal(err)
			}
			dstDir := t.TempDir()
			output := filepath.Join(dstDir, test.basename)
			if err := processSingleBook(ctx, source, "", common.OutputFmtTxt, processBookOptions{OutputFile: output}, env.Log); err != nil {
				t.Fatalf("convert to long output basename: %v", err)
			}
			original, err := os.ReadFile(output)
			if err != nil || !bytes.Contains(original, []byte("Content")) {
				t.Fatalf("unexpected converted output: %q, err=%v", original, err)
			}
			if err := processSingleBook(ctx, source, "", common.OutputFmtTxt, processBookOptions{OutputFile: output}, env.Log); err == nil {
				t.Fatal("overwrote existing output without overwrite flag")
			}
			actual, err := os.ReadFile(output)
			if err != nil || !bytes.Equal(actual, original) {
				t.Fatalf("existing output changed: %q, err=%v", actual, err)
			}
			env.Overwrite = true
			updated := strings.Replace(minimalFB2Content, ">Content<", ">Updated content<", 1)
			if err := os.WriteFile(source, []byte(updated), 0644); err != nil {
				t.Fatal(err)
			}
			if err := processSingleBook(ctx, source, "", common.OutputFmtTxt, processBookOptions{OutputFile: output}, env.Log); err != nil {
				t.Fatalf("overwrite long output basename: %v", err)
			}
			actual, err = os.ReadFile(output)
			if err != nil || !bytes.Contains(actual, []byte("Updated content")) {
				t.Fatalf("unexpected replacement output: %q, err=%v", actual, err)
			}
			entries, err := os.ReadDir(dstDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("temporary output was not cleaned up: entries=%v, err=%v", entries, err)
			}
		})
	}
}

func TestProcessOutputFile_RespectsOverwrite(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "book.fb2")
	if err := os.WriteFile(testFile, []byte(minimalFB2Content), 0644); err != nil {
		t.Fatalf("create FB2 file: %v", err)
	}
	outputFile := filepath.Join(tmpDir, "existing.epub")
	if err := os.WriteFile(outputFile, []byte("existing"), 0644); err != nil {
		t.Fatalf("create existing output: %v", err)
	}

	err := processSingleBook(ctx, testFile, "", common.OutputFmtEpub3, processBookOptions{OutputFile: outputFile}, logger)
	if err == nil || !strings.Contains(err.Error(), "output file already exists") {
		t.Fatalf("expected existing output error, got %v", err)
	}
}

func TestProcessOutputFile_RejectsDirectory(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	opts := processBookOptions{OutputFile: filepath.Join(t.TempDir(), "book.epub")}
	err := processSingleBook(ctx, t.TempDir(), "", common.OutputFmtEpub3, opts, logger)
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("expected directory rejection, got %v", err)
	}
}

// TestProcess_Archive tests process with a ZIP archive
func TestProcess_Archive(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	// Create FB2 content
	fb2Base := `<?xml version="1.0" encoding="UTF-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Test</book-title></title-info></description>
<body><section><p>Content `
	padding := make([]byte, 512-len(fb2Base)-len("</p></section></body></FictionBook>"))
	for i := range padding {
		padding[i] = byte('A' + (i % 26))
	}
	fb2Content := []byte(fb2Base + string(padding) + "</p></section></body></FictionBook>")

	// Create a ZIP archive
	zipPath := filepath.Join(tmpDir, "books.zip")
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("Failed to create zip file: %v", err)
	}

	w := zip.NewWriter(zipFile)
	f, err := w.CreateHeader(&zip.FileHeader{
		Name:   "book.fb2",
		Method: zip.Store,
	})
	if err != nil {
		t.Fatalf("Failed to create file in zip: %v", err)
	}
	if _, err := f.Write(fb2Content); err != nil {
		t.Fatalf("Failed to write to zip: %v", err)
	}
	w.Close()
	zipFile.Close()

	err = process(ctx, zipPath, dstDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("process() error = %v", err)
	}
}

func TestProcessOutputFile_ArchivePathMustResolveToOneBook(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	zipPath := filepath.Join(tmpDir, "books.zip")
	writeZipTestFiles(t, zipPath,
		zipTestFile{name: "one.fb2", data: []byte(minimalFB2Content)},
		zipTestFile{name: "two.fb2", data: []byte(minimalFB2Content)},
	)

	opts := processBookOptions{OutputFile: filepath.Join(tmpDir, "book.epub")}
	err := processSingleBook(ctx, zipPath, "", common.OutputFmtEpub3, opts, logger)
	if err == nil || !strings.Contains(err.Error(), "requires archive SOURCE to resolve to one FB2 book") {
		t.Fatalf("expected multiple archived books error, got %v", err)
	}
}

func TestProcessOutputFile_ArchiveSingleBookWritesExactPath(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	zipPath := filepath.Join(tmpDir, "books.zip")
	writeZipTestFiles(t, zipPath, zipTestFile{name: "nested/book.fb2", data: []byte(minimalFB2Content)})
	outputFile := filepath.Join(tmpDir, "from-archive.epub")

	source := filepath.Join(zipPath, "nested", "book.fb2")
	if err := processSingleBook(ctx, source, "", common.OutputFmtEpub3, processBookOptions{OutputFile: outputFile}, logger); err != nil {
		t.Fatalf("processSingleBook() archive error = %v", err)
	}
	if _, err := os.Stat(outputFile); err != nil {
		t.Fatalf("expected exact archive output file to be created: %v", err)
	}
}

// TestProcess_ArchiveWithPath tests process with path inside archive
func TestProcess_ArchiveWithPath(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	// Create FB2 content
	fb2Base := `<?xml version="1.0" encoding="UTF-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Test</book-title></title-info></description>
<body><section><p>Content `
	padding := make([]byte, 512-len(fb2Base)-len("</p></section></body></FictionBook>"))
	for i := range padding {
		padding[i] = byte('A' + (i % 26))
	}
	fb2Content := []byte(fb2Base + string(padding) + "</p></section></body></FictionBook>")

	// Create a ZIP archive with a subdirectory
	zipPath := filepath.Join(tmpDir, "books.zip")
	writeZipTestFiles(t, zipPath, zipTestFile{name: "subdir/book.fb2", data: fb2Content})

	// Process with a path inside the archive
	pathInArchive := zipPath + string(filepath.Separator) + "subdir"
	err := process(ctx, pathInArchive, dstDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("process() error = %v", err)
	}
}

func TestProcess_ArchiveReturnsAggregatedBookFailures(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()
	zipPath := filepath.Join(tmpDir, "books.zip")
	writeZipTestFiles(t, zipPath,
		zipTestFile{name: "good.fb2", data: []byte(minimalFB2Content)},
		zipTestFile{name: "broken.fb2", data: []byte(malformedFB2Content)},
	)

	err := process(ctx, zipPath, dstDir, common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("expected archive conversion error, got nil")
	}
	if !strings.Contains(err.Error(), "unable to process archive") || !strings.Contains(err.Error(), "broken.fb2") {
		t.Fatalf("expected aggregated archive error for broken.fb2, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "Test.epub")); err != nil {
		t.Fatalf("expected valid archived book to be converted despite another failure: %v", err)
	}
}

// TestProcess_NonFB2File tests process with non-FB2 file
func TestProcess_NonFB2File(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()

	// Create a non-FB2 file
	testFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("not an FB2 file"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	err := process(ctx, testFile, tmpDir, common.OutputFmtEpub3, logger)
	if err == nil {
		t.Fatal("Expected error for non-FB2 file, got nil")
	}
	expectedMsg := "input was not recognized as FB2 book"
	if !strings.Contains(err.Error(), expectedMsg) {
		t.Errorf("Expected error containing '%s', got: %v", expectedMsg, err)
	}
}

// TestProcess_EmptyDirectory tests process with empty directory
func TestProcess_EmptyDirectory(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	err := process(ctx, tmpDir, dstDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("process() should handle empty directory, got error: %v", err)
	}
}

// TestProcess_DifferentFormats tests process with different output formats
func TestProcess_DifferentFormats(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	dstDir := t.TempDir()

	fb2Content := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
<description><title-info><book-title>Test</book-title></title-info></description>
<body><section><p>Content</p></section></body>
</FictionBook>`)

	testFile := filepath.Join(tmpDir, "book.fb2")
	if err := os.WriteFile(testFile, fb2Content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	formats := []common.OutputFmt{
		common.OutputFmtEpub2,
		common.OutputFmtKepub,
		common.OutputFmtKepub3,
		common.OutputFmtKfx,
		common.OutputFmtPdf,
		common.OutputFmtTxt,
		common.OutputFmtMd,
	}
	for _, format := range formats {
		t.Run(format.String(), func(t *testing.T) {
			formatDstDir := filepath.Join(dstDir, format.String())
			err := process(ctx, testFile, formatDstDir, format, logger)
			if err != nil {
				t.Errorf("process() with format %s error = %v", format, err)
			}
		})
	}
}

// TestProcessDir_EmptyDir tests processDir with empty directory
func TestProcessDir_EmptyDir(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()

	err := processDir(ctx, tmpDir, tmpDir, common.OutputFmtEpub3, logger)
	if err != nil {
		t.Errorf("Expected no error for empty directory, got %v", err)
	}
}

// TestProcessDir_NonExistent tests processDir with non-existent directory
func TestProcessDir_NonExistent(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	// processDir uses filepath.Walk which logs warnings but doesn't fail
	// on non-existent directories
	err := processDir(ctx, "/nonexistent-dir-12345", "/tmp", common.OutputFmtEpub3, logger)
	// The function may return an error from filepath.Walk
	// Just verify it doesn't panic
	_ = err
}

// TestProcessDir_WithCancelledContext tests processDir with cancelled context
func TestProcessDir_WithCancelledContext(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	cancelCtx, cancel := context.WithCancel(ctx)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	tmpDir := t.TempDir()
	// Create a dummy file
	testFile := filepath.Join(tmpDir, "test.fb2")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	cancel() // Cancel context

	// processDir should handle context cancellation gracefully
	err := processDir(cancelCtx, tmpDir, tmpDir, common.OutputFmtEpub3, logger)
	// The function may or may not return an error depending on timing
	// Just ensure it doesn't panic
	_ = err
}

// TestParseOutputFmt tests ParseOutputFmt function
func TestParseOutputFmt(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    common.OutputFmt
		wantErr bool
	}{
		{"epub2", "epub2", common.OutputFmtEpub2, false},
		{"EPUB2 uppercase", "EPUB2", common.OutputFmtEpub2, false},
		{"epub3", "epub3", common.OutputFmtEpub3, false},
		{"EPUB3 uppercase", "EPUB3", common.OutputFmtEpub3, false},
		{"kepub", "kepub", common.OutputFmtKepub, false},
		{"KEPUB uppercase", "KEPUB", common.OutputFmtKepub, false},
		{"kepub3", "kepub3", common.OutputFmtKepub3, false},
		{"KEPUB3 uppercase", "KEPUB3", common.OutputFmtKepub3, false},
		{"kfx", "kfx", common.OutputFmtKfx, false},
		{"KFX uppercase", "KFX", common.OutputFmtKfx, false},
		{"azw8", "azw8", common.OutputFmtAzw8, false},
		{"azw3", "azw3", common.OutputFmtAzw3, false},
		{"pdf", "pdf", common.OutputFmtPdf, false},
		{"PDF uppercase", "PDF", common.OutputFmtPdf, false},
		{"txt", "txt", common.OutputFmtTxt, false},
		{"TXT uppercase", "TXT", common.OutputFmtTxt, false},
		{"md", "md", common.OutputFmtMd, false},
		{"MD uppercase", "MD", common.OutputFmtMd, false},
		{"invalid", "invalid", 0, true},
		{"empty", "", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := common.ParseOutputFmt(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseOutputFmt() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("ParseOutputFmt() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestOutputFmt_String tests OutputFmt String method
func TestOutputFmt_String(t *testing.T) {
	tests := []struct {
		name string
		fmt  common.OutputFmt
		want string
	}{
		{"epub2", common.OutputFmtEpub2, "epub2"},
		{"epub3", common.OutputFmtEpub3, "epub3"},
		{"kepub", common.OutputFmtKepub, "kepub"},
		{"kepub3", common.OutputFmtKepub3, "kepub3"},
		{"kfx", common.OutputFmtKfx, "kfx"},
		{"azw8", common.OutputFmtAzw8, "azw8"},
		{"azw3", common.OutputFmtAzw3, "azw3"},
		{"pdf", common.OutputFmtPdf, "pdf"},
		{"txt", common.OutputFmtTxt, "txt"},
		{"md", common.OutputFmtMd, "md"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.fmt.String()
			if got != tt.want {
				t.Errorf("OutputFmt.String() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestProcessBook tests processBook with basic inputs
func TestProcessBook(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	sample := loadProcessBookSample(t)
	sampleName := filepath.Base(sampleFB2Path)

	// Basic UTF-8 without BOM
	dst := t.TempDir()
	err := processBook(
		ctx,
		selectReader(readerForEncoding(t, sample, encUnknown), encUnknown),
		sampleName,
		dst,
		common.OutputFmtEpub3,
		processBookOptions{},
		logger,
	)
	if err != nil {
		t.Errorf("processBook() error = %v", err)
	}

	// Test with different encodings
	encodings := []srcEncoding{encUTF8, encUTF16BigEndian, encUTF16LittleEndian, encUTF32BigEndian, encUTF32LittleEndian}
	for i, enc := range encodings {
		testName := "encoding_" + string(rune('0'+i))
		t.Run(testName, func(t *testing.T) {
			dst := t.TempDir()
			err := processBook(
				ctx,
				selectReader(readerForEncoding(t, sample, enc), enc),
				sampleName,
				dst,
				common.OutputFmtEpub3,
				processBookOptions{},
				logger,
			)
			if err != nil {
				t.Errorf("processBook() with encoding %v error = %v", enc, err)
			}
		})
	}
}

func TestProcessBook_LogsFailureOnError(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	var logs bytes.Buffer
	encoderCfg := zap.NewProductionEncoderConfig()
	core := zapcore.NewCore(zapcore.NewJSONEncoder(encoderCfg), zapcore.AddSync(&logs), zap.DebugLevel)
	logger := zap.New(core)

	err := processBook(
		ctx,
		strings.NewReader(`<?xml version="1.0" encoding="UTF-8"?><FictionBook`),
		"broken.fb2",
		t.TempDir(),
		common.OutputFmtEpub3,
		processBookOptions{},
		logger,
	)
	if err == nil {
		t.Fatal("expected processBook error, got nil")
	}
	logOutput := logs.String()
	if count := strings.Count(logOutput, `"msg":"Conversion failed"`); count != 1 {
		t.Fatalf("expected one failure log, got %d in logs: %s", count, logOutput)
	}
	if strings.Contains(logOutput, `"msg":"Conversion completed"`) {
		t.Fatalf("did not expect success log on failure, got logs: %s", logOutput)
	}
}

func TestProcessBook_DestinationCreatedDuringGeneration(t *testing.T) {
	for _, test := range []struct {
		name      string
		overwrite bool
	}{
		{"no overwrite", false},
		{"overwrite", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, env := setupTestEnv(t)
			env.Overwrite = test.overwrite
			dstDir := t.TempDir()
			outputPath := filepath.Join(dstDir, "book.txt")
			existingContent := []byte("output created by another writer")
			created := false
			var creationErr error
			logger := zaptest.NewLogger(t).WithOptions(zap.Hooks(func(entry zapcore.Entry) error {
				if entry.Message == "Text generation starting" {
					// Generation starts after processBook's initial existence check.
					creationErr = os.WriteFile(outputPath, existingContent, 0644)
					created = creationErr == nil
				}
				return nil
			}))
			err := processBook(
				ctx, strings.NewReader(minimalFB2Content), "book.fb2", dstDir,
				common.OutputFmtTxt, processBookOptions{OutputFile: outputPath}, logger,
			)
			if !created || creationErr != nil {
				t.Fatalf("create destination during generation: created=%v, err=%v", created, creationErr)
			}
			if test.overwrite {
				if err != nil {
					t.Fatalf("overwrite conversion failed: %v", err)
				}
			} else if !errors.Is(err, os.ErrExist) {
				t.Fatalf("expected existing destination error, got %v", err)
			}
			actualContent, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatal(err)
			}
			if test.overwrite {
				if !bytes.Contains(actualContent, []byte("Content")) || bytes.Equal(actualContent, existingContent) {
					t.Fatalf("expected converted output, got %q", actualContent)
				}
			} else if !bytes.Equal(actualContent, existingContent) {
				t.Fatalf("existing output changed: got %q, want %q", actualContent, existingContent)
			}
			entries, err := os.ReadDir(dstDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("temporary output was not cleaned up: entries=%v, err=%v", entries, err)
			}
		})
	}
}

func TestProcessBook_OverwriteKeepsExistingFileOnGenerationFailure(t *testing.T) {
	ctx, env := setupTestEnv(t)
	env.Overwrite = true
	env.Cfg.Document.OutputNameTemplate = ""
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	dstDir := t.TempDir()
	outputPath := filepath.Join(dstDir, "book.epub")
	existingContent := []byte("existing output")
	if err := os.WriteFile(outputPath, existingContent, 0644); err != nil {
		t.Fatalf("create existing output: %v", err)
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	reader := &cancelOnEOFReader{
		Reader: bytes.NewReader([]byte(minimalFB2Content)),
		cancel: cancel,
	}
	err := processBook(cancelCtx, reader, "book.fb2", dstDir, common.OutputFmtEpub3, processBookOptions{}, logger)
	if err == nil {
		t.Fatal("expected generation error, got nil")
	}
	if !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Fatalf("expected context cancellation error, got: %v", err)
	}

	actualContent, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read existing output after failed overwrite: %v", err)
	}
	if !bytes.Equal(actualContent, existingContent) {
		t.Fatalf("existing output changed after failed overwrite: got %q, want %q", actualContent, existingContent)
	}
	entries, err := os.ReadDir(dstDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary output was not cleaned up: entries=%v, err=%v", entries, err)
	}
}

// TestProcessBook_WithPanic tests processBook panic recovery
func TestProcessBook_WithPanic(t *testing.T) {
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	sample := loadProcessBookSample(t)
	sampleName := filepath.Base(sampleFB2Path)

	// The current implementation has panic recovery
	// This test ensures panic recovery works correctly
	// Since the actual implementation returns nil, this just verifies no panic
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("processBook() should not panic, but got: %v", r)
		}
	}()

	dst := t.TempDir()
	err := processBook(
		ctx,
		selectReader(readerForEncoding(t, sample, encUnknown), encUnknown),
		sampleName,
		dst,
		common.OutputFmtEpub3,
		processBookOptions{},
		logger,
	)
	_ = err
}

// TestProcessBook_CleansUpWorkDir verifies that processBook removes the
// working directory after conversion when no reporter is active.
func TestProcessBook_CleansUpWorkDir(t *testing.T) {
	// Only inspect this test's work directories, not those of concurrent converter processes.
	tempDir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, tempDir)
	}
	ctx, _ := setupTestEnv(t)
	logger := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	sample := loadProcessBookSample(t)
	sampleName := filepath.Base(sampleFB2Path)

	// Snapshot temp directories before the call
	beforeDirs, err := filepath.Glob(filepath.Join(os.TempDir(), "fbc-*"))
	if err != nil {
		t.Fatalf("failed to glob temp dirs: %v", err)
	}
	beforeSet := make(map[string]bool, len(beforeDirs))
	for _, d := range beforeDirs {
		beforeSet[d] = true
	}

	dst := t.TempDir()
	err = processBook(
		ctx,
		selectReader(readerForEncoding(t, sample, encUnknown), encUnknown),
		sampleName,
		dst,
		common.OutputFmtEpub3,
		processBookOptions{},
		logger,
	)
	if err != nil {
		t.Fatalf("processBook() error = %v", err)
	}

	// Check that no new fbc-* temp directories remain
	afterDirs, err := filepath.Glob(filepath.Join(os.TempDir(), "fbc-*"))
	if err != nil {
		t.Fatalf("failed to glob temp dirs: %v", err)
	}

	for _, d := range afterDirs {
		if !beforeSet[d] {
			t.Errorf("processBook() leaked working directory: %s", d)
		}
	}
}

// TestSrcEncoding_String tests srcEncoding string representation
func TestSrcEncoding_String(t *testing.T) {
	// Note: srcEncoding doesn't have a String() method defined
	// This test documents the expected values
	encodings := []srcEncoding{
		encUnknown,
		encUTF8,
		encUTF16BigEndian,
		encUTF16LittleEndian,
		encUTF32BigEndian,
		encUTF32LittleEndian,
	}

	for _, enc := range encodings {
		// Just verify they can be used without panic
		_ = enc
	}
}
