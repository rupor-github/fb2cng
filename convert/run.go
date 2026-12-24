package convert

import (
	"archive/zip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	cli "github.com/urfave/cli/v3"
	"go.uber.org/zap"
	"golang.org/x/text/encoding/ianaindex"

	"github.com/rupor-github/fb2cng/v2/archive"
	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
	"github.com/rupor-github/fb2cng/v2/content"
	"github.com/rupor-github/fb2cng/v2/convert/azw3"
	"github.com/rupor-github/fb2cng/v2/convert/epub"
	"github.com/rupor-github/fb2cng/v2/convert/kfx"
	"github.com/rupor-github/fb2cng/v2/convert/pdf"
	"github.com/rupor-github/fb2cng/v2/convert/textout"
	"github.com/rupor-github/fb2cng/v2/state"
	"github.com/rupor-github/fb2cng/v2/utils/filepub"
	imgutil "github.com/rupor-github/fb2cng/v2/utils/images"
)

//go:embed default-cover.svg
var defaultCoverSVG []byte

//go:embed default.css
var defaultStylesheet []byte

func Run(ctx context.Context, cmd *cli.Command) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}

	env := state.EnvFromContext(ctx)
	log := env.Log.Named("convert")

	src := cmd.Args().Get(0)
	if len(src) == 0 {
		return errors.New("no input source has been specified")
	}
	src, err = filepath.Abs(src)
	if err != nil {
		return err
	}

	outputFile := cmd.String("output-file")
	if outputFile != "" {
		if cmd.Args().Len() > 1 {
			return errors.New("--output-file cannot be used with DESTINATION")
		}
		outputFile, err = filepath.Abs(outputFile)
		if err != nil {
			return err
		}
	}

	dst := cmd.Args().Get(1)
	if len(dst) == 0 && outputFile == "" {
		if dst, err = os.Getwd(); err != nil {
			return fmt.Errorf("unable to get working directory: %w", err)
		}
	}
	if dst != "" {
		if dst, err = filepath.Abs(dst); err != nil {
			return err
		}
	}
	if outputFile == "" && cmd.Args().Len() > 2 {
		log.Warn("Mailformed command line, too many destinations", zap.Strings("ignoring", cmd.Args().Slice()[2:]))
	}

	format, err := common.ParseOutputFmt(cmd.String("to"))
	if err != nil {
		log.Warn("Unknown output format requested, switching to epub2", zap.Error(err))
		format = common.OutputFmtEpub2
	}
	if err := configureCompression(cmd, format, &env.Cfg.Document, log); err != nil {
		return err
	}

	env.NoCover = cmd.Bool("no-cover") && !format.IsKindle()
	if cmd.Bool("no-cover") && format.IsKindle() {
		log.Warn("Ignoring --no-cover for Kindle output: a cover is required", zap.Stringer("format", format))
	}

	// Amazon formats must always have valid cover page
	if format.IsKindle() {
		env.Cfg.Document.Images.Cover.Generate = true
		if env.Cfg.Document.Images.Cover.Resize == common.ImageResizeModeNone {
			env.Cfg.Document.Images.Cover.Resize = common.ImageResizeModeKeepAR
		}
		env.Cfg.Document.Images.Cover.Generate = true
	}

	if env.Cfg.Document.Images.Cover.Generate && !env.NoCover {
		switch {
		case env.Cfg.Document.Images.Cover.DefaultImagePath != "":
			data, err := os.ReadFile(env.Cfg.Document.Images.Cover.DefaultImagePath)
			if err != nil {
				return fmt.Errorf("unable to read default cover image from %q: %w", env.Cfg.Document.Images.Cover.DefaultImagePath, err)
			}
			env.DefaultCover = data
		case format == common.OutputFmtPdf:
			// Keep the source artwork so PDF image preparation can choose vectors or
			// configuration-requested rasterization without changing logical sizing.
			env.DefaultCover = defaultCoverSVG
		default:
			img, err := imgutil.RasterizeSVGToImage(defaultCoverSVG,
				env.Cfg.Document.Images.Screen.Width, env.Cfg.Document.Images.Screen.Height, 0)
			if err != nil {
				return fmt.Errorf("unable to rasterize embedded default cover svg: %w", err)
			}
			density := imgutil.JPEGDensityFromDPI(env.Cfg.Document.Images.Screen.DPI)
			jpegData, err := imgutil.EncodeJPEGWithDPI(img, env.Cfg.Document.Images.JPEGQuality, imgutil.DpiPxPerInch, density, density)
			if err != nil {
				return fmt.Errorf("unable to encode embedded default cover jpeg: %w", err)
			}
			env.DefaultCover = jpegData
		}
	}

	env.DefaultStyle = defaultStylesheet
	if env.Cfg.Document.StylesheetPath != "" {
		data, err := os.ReadFile(env.Cfg.Document.StylesheetPath)
		if err != nil {
			return fmt.Errorf("unable to read style css from %q: %w", env.Cfg.Document.StylesheetPath, err)
		}
		env.DefaultStyle = data
		log.Debug("Using user stylesheet", zap.String("path", env.Cfg.Document.StylesheetPath), zap.Int("bytes", len(data)))
	} else {
		log.Debug("Using embedded default stylesheet", zap.Int("bytes", len(env.DefaultStyle)))
	}

	env.NoDirs, env.Overwrite = cmd.Bool("nodirs"), cmd.Bool("overwrite")
	env.KindleEbook = cmd.Bool("ebook")

	as, err := common.NormalizeASIN(cmd.String("asin"))
	if err != nil {
		return fmt.Errorf("invalid --asin: %w", err)
	}
	if as != "" && !format.IsKindle() {
		log.Warn("Ignoring --asin for non-Kindle output", zap.String("format", format.String()))
		as = ""
	}
	env.KindleASIN = as

	// Since zip "standard" does not define file name encoding we may need to
	// force archaic code page for old archives
	cp := cmd.String("force-zip-cp")
	if len(cp) > 0 {
		env.CodePage, err = ianaindex.IANA.Encoding(cp)
		if err != nil {
			log.Warn("Unknown character set specification. Ignoring...", zap.String("charset", cp), zap.Error(err))
			env.CodePage = nil
		} else {
			n, _ := ianaindex.IANA.Name(env.CodePage)
			log.Debug("Forcefully converting all non UTF-8 file names in archives", zap.String("charset", n))
		}
	}

	logDestination := dst
	if outputFile != "" {
		logDestination = outputFile
	}
	log.Info("Processing starting", zap.String("source", src), zap.String("destination", logDestination), zap.Stringer("format", format))
	if outputFile != "" {
		log.Info("Using exact output file", zap.String("output_file", outputFile))
	}
	defer func(start time.Time) {
		log.Info("Processing completed", zap.Duration("elapsed", time.Since(start)))
	}(time.Now())

	if outputFile != "" {
		return processOutputFile(ctx, src, outputFile, format, log)
	}
	return process(ctx, src, dst, format, log)
}

func configureCompression(cmd *cli.Command, format common.OutputFmt, cfg *config.DocumentConfig, log *zap.Logger) error {
	var compression, compressionSource *string
	var modes []string
	var target string
	switch format {
	case common.OutputFmtKfx, common.OutputFmtAzw8:
		compression, modes, target = &cfg.KFX.Compression, []string{"none", "lzma"}, "KFX"
		compressionSource = &cfg.KFX.CompressionSource
	case common.OutputFmtAzw3:
		compression, modes, target = &cfg.AZW3.Compression, []string{"none", "standard", "huffdic"}, "AZW3"
		compressionSource = &cfg.AZW3.CompressionSource
	default:
		if cmd.IsSet("compression") {
			log.Warn("Ignoring --compression for non-Kindle output", zap.Stringer("format", format))
		}
		return nil
	}
	source := "default"
	if cmd.String("config") != "" {
		source = "configuration"
	}
	if cmd.IsSet("compression") {
		mode := cmd.String("compression")
		if !slices.Contains(modes, mode) {
			return fmt.Errorf("invalid --compression %q for %s: expected %s", mode, format, strings.Join(modes, " or "))
		}
		*compression = mode
		source = "cli"
	}
	*compressionSource = source
	log.Info(target+" compression selected", zap.String("compression", *compression), zap.String("source", source))
	return nil
}

// process handles the core conversion logic independently of CLI framework. It
// determines the input type (directory, archive, or single file) and processes
// accordingly.
func process(ctx context.Context, src, dst string, format common.OutputFmt, log *zap.Logger) error {
	var head, tail string
	for head = src; len(head) != 0; head, tail = filepath.Split(head) {
		if err := ctx.Err(); err != nil {
			return err
		}

		head = strings.TrimSuffix(head, string(filepath.Separator))

		fi, err := os.Stat(head)
		if err != nil {
			// does not exists - probably path in archive
			continue
		}

		if fi.Mode().IsDir() {
			if len(tail) != 0 {
				// directory cannot have tail - it would be simple file
				return fmt.Errorf("input source was not found (%s) => (%s)", head, strings.TrimPrefix(src, head))
			}
			if err := processDir(ctx, head, dst, format, log); err != nil {
				return fmt.Errorf("unable to process directory: %w", err)
			}
			break
		}

		if !fi.Mode().IsRegular() {
			return fmt.Errorf("unexpected path mode for (%s) => (%s)", head, strings.TrimPrefix(src, head))
		}

		archive, err := isArchiveFile(head)
		if err != nil {
			// checking format - but cannot open target file
			return fmt.Errorf("unable to check archive type: %w", err)
		}
		if archive {
			// we need to look inside to see if path makes sense
			tail = strings.TrimPrefix(strings.TrimPrefix(src, head), string(filepath.Separator))
			if err := processArchive(ctx, head, tail, "", dst, format, log); err != nil {
				return fmt.Errorf("unable to process archive: %w", err)
			}
			break
		}

		book, enc, err := isBookFile(head)
		if err != nil {
			// checking format - but cannot open target file
			return fmt.Errorf("unable to check file type: %w", err)

		}
		if book && len(tail) == 0 {
			// we have book, it cannot have tail
			// encoding will be handled properly by processBook
			file, err := os.Open(head)
			if err != nil {
				return fmt.Errorf("unable to process file %q: %w", head, err)
			}
			defer file.Close()
			if err := processBook(ctx, selectReader(file, enc), filepath.Base(head), dst, format, processBookOptions{}, log); err != nil {
				return fmt.Errorf("unable to process file %q: %w", head, err)
			}
			break
		}
		return fmt.Errorf("input was not recognized as FB2 book (%s)", head)

	}
	if len(head) == 0 {
		return fmt.Errorf("input source was not found (%s)", src)
	}
	return nil
}

func processOutputFile(ctx context.Context, src, outputFile string, format common.OutputFmt, log *zap.Logger) error {
	var head, tail string
	for head = src; len(head) != 0; head, tail = filepath.Split(head) {
		if err := ctx.Err(); err != nil {
			return err
		}

		head = strings.TrimSuffix(head, string(filepath.Separator))

		fi, err := os.Stat(head)
		if err != nil {
			continue
		}

		if fi.Mode().IsDir() {
			if len(tail) != 0 {
				return fmt.Errorf("input source was not found (%s) => (%s)", head, strings.TrimPrefix(src, head))
			}
			return errors.New("--output-file requires SOURCE to resolve to a single FB2 book, not a directory")
		}

		if !fi.Mode().IsRegular() {
			return fmt.Errorf("unexpected path mode for (%s) => (%s)", head, strings.TrimPrefix(src, head))
		}

		archiveFile, err := isArchiveFile(head)
		if err != nil {
			return fmt.Errorf("unable to check archive type: %w", err)
		}
		if archiveFile {
			tail = strings.TrimPrefix(strings.TrimPrefix(src, head), string(filepath.Separator))
			if err := processSingleBookArchiveOutputFile(ctx, head, tail, outputFile, format, log); err != nil {
				return fmt.Errorf("unable to process archive: %w", err)
			}
			return nil
		}

		book, enc, err := isBookFile(head)
		if err != nil {
			return fmt.Errorf("unable to check file type: %w", err)
		}
		if book && len(tail) == 0 {
			file, err := os.Open(head)
			if err != nil {
				return fmt.Errorf("unable to process file %q: %w", head, err)
			}
			defer file.Close()
			if err := processBook(
				ctx,
				selectReader(file, enc),
				filepath.Base(head),
				filepath.Dir(outputFile),
				format,
				processBookOptions{OutputFile: outputFile},
				log,
			); err != nil {
				return fmt.Errorf("unable to process file %q: %w", head, err)
			}
			return nil
		}
		return fmt.Errorf("input was not recognized as a single FB2 book (%s)", head)
	}
	return fmt.Errorf("input source was not found (%s)", src)
}

func processSingleBookArchiveOutputFile(
	ctx context.Context,
	archivePath string,
	pathInArchive string,
	outputFile string,
	format common.OutputFmt,
	log *zap.Logger,
) error {
	var matches []string
	if err := archive.Walk(archivePath, pathInArchive, func(_ string, f *zip.File) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		book, _, err := isBookInArchive(f)
		if err != nil {
			return err
		}
		if book {
			matches = append(matches, f.FileHeader.Name)
		}
		return nil
	}); err != nil {
		return err
	}
	if len(matches) == 0 {
		return fmt.Errorf("no FB2 books found in archive path %q", pathInArchive)
	}
	if len(matches) > 1 {
		return fmt.Errorf("--output-file requires archive SOURCE to resolve to one FB2 book, found %d", len(matches))
	}

	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileHeader.Name != matches[0] {
			continue
		}
		book, enc, err := isBookInArchive(f)
		if err != nil {
			return err
		}
		if !book {
			break
		}
		reader, err := f.Open()
		if err != nil {
			return fmt.Errorf("open archive entry: %w", err)
		}
		err = processBook(
			ctx,
			selectReader(reader, enc),
			f.FileHeader.Name,
			filepath.Dir(outputFile),
			format,
			processBookOptions{OutputFile: outputFile},
			log,
		)
		if closeErr := reader.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close archive entry: %w", closeErr))
		}
		return err
	}
	return fmt.Errorf("archive entry %q disappeared", matches[0])
}

// processDir walks directory tree finding fb2 files and processes them.
func processDir(ctx context.Context, dir, dst string, format common.OutputFmt, log *zap.Logger) (err error) {
	count := 0
	var failures []error
	defer func() {
		if err == nil && count == 0 {
			log.Debug("Nothing to process", zap.String("dir", dir))
		}
	}()

	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err != nil {
			log.Warn("Skipping path", zap.String("path", path), zap.Error(err))
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		archive, err := isArchiveFile(path)
		if err != nil {
			// checking format - but cannot open target file
			log.Warn("Skipping file", zap.String("file", path), zap.Error(err))
			return nil
		}
		if archive {
			if err := processArchive(ctx, path, "", filepath.Dir(strings.TrimPrefix(path, dir)), dst, format, log); err != nil {
				log.Error("Unable to process archive", zap.String("file", path), zap.Error(err))
				failures = append(failures, fmt.Errorf("unable to process archive %q: %w", path, err))
			}
			return nil
		}

		book, enc, err := isBookFile(path)
		if err != nil {
			log.Warn("Skipping file", zap.String("file", path), zap.Error(err))
			return nil
		}
		if !book {
			log.Debug("Skipping file, not recognized as book or archive", zap.String("file", path))
			return nil
		}

		count++

		src := strings.TrimPrefix(strings.TrimPrefix(path, dir), string(filepath.Separator))
		if err := processBookFile(ctx, path, src, dst, enc, format, log); err != nil {
			log.Error("Unable to process file", zap.String("file", path), zap.Error(err))
			failures = append(failures, fmt.Errorf("unable to process file %q: %w", path, err))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(failures) != 0 {
		return errors.Join(failures...)
	}
	return nil
}

// processArchive walks all files inside archive, finds fb2 files under
// "pathIn" and processes them.
func processArchive(ctx context.Context, path, pathIn, pathOut, dst string, format common.OutputFmt, log *zap.Logger) (err error) {
	count := 0
	var failures []error
	defer func() {
		if err == nil && count == 0 {
			log.Debug("Nothing to process", zap.String("archive", path))
		}
	}()

	err = archive.Walk(path, pathIn, func(archive string, f *zip.File) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		book, enc, err := isBookInArchive(f)
		if err != nil {
			log.Warn("Skipping file in archive",
				zap.String("archive", archive), zap.String("path", f.FileHeader.Name), zap.Error(err))
			return nil
		}
		if !book {
			log.Debug("Skipping file, not recognized as book", zap.String("archive", archive), zap.String("file", f.FileHeader.Name))
			return nil
		}

		count++

		cp := state.EnvFromContext(ctx).CodePage

		pathInArchive := f.FileHeader.Name
		if cp != nil && f.FileHeader.NonUTF8 {
			// forcing zip file name encoding
			if n, err := cp.NewDecoder().String(pathInArchive); err == nil {
				pathInArchive = n
			} else {
				n, _ = ianaindex.IANA.Name(cp)
				log.Warn("Unable to convert name in archive from specified encoding",
					zap.String("charset", n), zap.String("path", pathInArchive), zap.Error(err))
			}
		}
		if err := processBookArchiveEntry(ctx, f, enc, filepath.Join(pathOut, pathInArchive), dst, format, log); err != nil {
			log.Error("Unable to process file in archive",
				zap.String("archive", archive), zap.String("file", f.FileHeader.Name), zap.Error(err))
			failures = append(failures, fmt.Errorf("unable to process file %q in archive %q: %w", f.FileHeader.Name, archive, err))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(failures) != 0 {
		return errors.Join(failures...)
	}
	return nil
}

func processBookFile(ctx context.Context, path, src, dst string, enc srcEncoding, format common.OutputFmt, log *zap.Logger) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}

	err = processBook(ctx, selectReader(file, enc), src, dst, format, processBookOptions{}, log)
	if closeErr := file.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("close file: %w", closeErr))
	}
	return err
}

func processBookArchiveEntry(ctx context.Context, f *zip.File, enc srcEncoding, src, dst string, format common.OutputFmt, log *zap.Logger) error {
	r, err := f.Open()
	if err != nil {
		return fmt.Errorf("open archive entry: %w", err)
	}

	err = processBook(ctx, selectReader(r, enc), src, dst, format, processBookOptions{}, log)
	if closeErr := r.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("close archive entry: %w", closeErr))
	}
	return err
}

func makeTempOutputPath(outputName string) (string, error) {
	// Keep the sibling temporary name short even for a maximum-length output basename.
	tmpFile, err := os.CreateTemp(filepath.Dir(outputName), ".fbc-output-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	if err := os.Remove(tmpName); err != nil {
		return "", err
	}
	return tmpName, nil
}

type processBookOptions struct {
	OutputFile string
}

// processBook processes single FB2 file. "src" is part of the source path
// (always including file name) relative to the original path. When actual file
// was specified it will be just base file name without a path. When looking
// inside archive or directory it will be relative path inside archive or
// directory (including base file name). "dst" is the destination directory
// where the converted file should be written. When outputFile is provided, it
// is used as exact final output path instead of deriving a name from dst.
func processBook(
	ctx context.Context,
	r io.Reader,
	src string,
	dst string,
	format common.OutputFmt,
	opts processBookOptions,
	log *zap.Logger,
) (rerr error) {
	env := state.EnvFromContext(ctx)

	var refID, outputName string

	log.Info("Conversion starting", zap.String("from", src))
	defer func(start time.Time) {
		// NOTE: some of golang graphic processing libraries are not mature
		// enough if multiple books are being processed we do not want to stop.
		if r := recover(); r != nil {
			log.Error("Conversion ended with panic",
				zap.Any("panic", r),
				zap.Duration("elapsed", time.Since(start)),
				zap.String("to", outputName),
				zap.ByteString("stack", debug.Stack()))
			rerr = fmt.Errorf("conversion panic: %v", r)
		} else if rerr != nil {
			log.Error("Conversion failed",
				zap.Duration("elapsed", time.Since(start)),
				zap.String("to", outputName),
				zap.String("ref_id", refID),
				zap.Error(rerr))
		} else {
			log.Info("Conversion completed",
				zap.Duration("elapsed", time.Since(start)),
				zap.String("to", outputName),
				zap.String("ref_id", refID))
		}
	}(time.Now())

	c, err := content.Prepare(ctx, r, src, format, log)
	if err != nil {
		return fmt.Errorf("unable to parse fb2 source (%s): %w", src, err)
	}
	// When no reporter is active, clean up the working directory on exit.
	// With a reporter, Report.Close() handles cleanup after archiving.
	if env.Rpt == nil {
		defer os.RemoveAll(c.WorkDir)
	}

	refID = c.Book.Description.DocumentInfo.ID

	// Determine output file name and path based on input and configuration.
	outputName = buildOutputPath(c, src, dst, env)
	if opts.OutputFile != "" {
		outputName = opts.OutputFile
	}
	if c.OutputFormat == common.OutputFmtAzw3 {
		// Native AZW3 owns publication of the book/APNX bundle. Do not wrap it
		// in the single-file staging/publish path used by the other adapters.
		result, err := azw3.Generate(ctx, c, outputName, env.Overwrite, &env.Cfg.Document, log)
		if err != nil {
			return fmt.Errorf("unable to generate AZW3 output: %w", err)
		}
		if env.Rpt != nil {
			env.Rpt.Store(fmt.Sprintf("result-%s.azw3", refID), result.BookPath)
			if result.APNXPath != "" {
				env.Rpt.Store(fmt.Sprintf("result-%s.apnx", refID), result.APNXPath)
			}
		}
		return nil
	}

	// Check if output file already exists, but do not remove it until a new
	// output has been generated successfully.
	if _, err := os.Stat(outputName); err == nil {
		if !env.Overwrite {
			return fmt.Errorf("output file already exists: %s", outputName)
		}
		log.Warn("Overwriting existing file", zap.String("file", outputName))
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outputName), 0755); err != nil {
		return fmt.Errorf("unable to create output directory: %w", err)
	}

	tmpOutputName, err := makeTempOutputPath(outputName)
	if err != nil {
		return fmt.Errorf("unable to create temporary output file: %w", err)
	}
	defer os.Remove(tmpOutputName)

	// Generate output in the requested format
	switch c.OutputFormat {
	case common.OutputFmtEpub2, common.OutputFmtEpub3, common.OutputFmtKepub, common.OutputFmtKepub3:
		if err := epub.Generate(ctx, c, tmpOutputName, outputName, &env.Cfg.Document, log); err != nil {
			return fmt.Errorf("unable to generate output: %w", err)
		}
	case common.OutputFmtKfx, common.OutputFmtAzw8:
		if err := kfx.Generate(ctx, c, tmpOutputName, outputName, &env.Cfg.Document, log); err != nil {
			return fmt.Errorf("unable to generate output: %w", err)
		}
	case common.OutputFmtPdf:
		if err := pdf.Generate(ctx, c, tmpOutputName, outputName, &env.Cfg.Document, log); err != nil {
			return fmt.Errorf("unable to generate output: %w", err)
		}
	case common.OutputFmtTxt, common.OutputFmtMd:
		if err := textout.Generate(ctx, c, tmpOutputName, outputName, &env.Cfg.Document, log); err != nil {
			return fmt.Errorf("unable to generate output: %w", err)
		}
	default:
		return fmt.Errorf("unsupported output format: %s", c.OutputFormat)
	}

	if err := filepub.Publish(tmpOutputName, outputName, env.Overwrite); err != nil {
		return fmt.Errorf("unable to publish output file: %w", err)
	}

	// Store conversion result for debugging
	if env.Rpt != nil {
		env.Rpt.Store(fmt.Sprintf("result-%s%s", refID, filepath.Ext(outputName)), outputName)
	}

	return nil
}
