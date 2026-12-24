package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strings"

	"go.uber.org/zap"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
	"github.com/rupor-github/fb2cng/v2/convert/pdf/docwriter"
	"github.com/rupor-github/fb2cng/v2/fb2"
	imgutil "github.com/rupor-github/fb2cng/v2/utils/images"
)

type pdfImageResource struct {
	ObjectID int
	Name     string
	Dict     docwriter.Dict
	Data     []byte
}

func fitPDFImageInBox(doc pdfDocumentSpec, img *fb2.BookImage, x, y, maxWidth, maxHeight float64) (pdfRect, bool) {
	width, height := naturalPDFImageSize(doc, img)
	width, height, ok := fitPDFImageDimensions(width, height, maxWidth, maxHeight, false)
	if !ok {
		return pdfRect{}, false
	}
	return pdfRect{
		X1: x + max((maxWidth-width)/2, 0),
		Y1: y + max((maxHeight-height)/2, 0),
		X2: x + max((maxWidth-width)/2, 0) + width,
		Y2: y + max((maxHeight-height)/2, 0) + height,
	}, true
}

func fitPDFBlockImageSize(
	doc pdfDocumentSpec,
	img *fb2.BookImage,
	maxWidth, maxHeight, widthReference float64,
	forceContentWidth bool,
) (float64, float64, bool) {
	widthPx, heightPx := pdfImagePixelSize(img)
	if widthPx <= 0 || heightPx <= 0 || maxWidth <= 0 || maxHeight <= 0 {
		return 0, 0, false
	}
	if widthReference <= 0 {
		widthReference = maxWidth
	}

	width := maxWidth
	if !forceContentWidth {
		width = widthReference * min(float64(widthPx)/pdfKP3ContentWidthPx, 1)
		// KP3 expresses ordinary block-image widths against a 512px ideal column and
		// clamps larger images to 100%. GIF block images in KP3 do not appear to grow
		// past their configured screen-pixel size, while PNG/JPEG block images still
		// follow the clamped percentage behavior.
		if pdfBlockImageUsesScreenWidthCap(img, widthPx) {
			if screenWidth, ok := pdfBlockImageScreenWidth(doc, widthPx); ok {
				width = min(screenWidth, maxWidth)
			}
		}
	}
	height := width * float64(heightPx) / float64(widthPx)
	return fitPDFImageDimensions(width, height, maxWidth, maxHeight, false)
}

func pdfBlockImageUsesRootlessWidthReference(img *fb2.BookImage, forceContentWidth bool) bool {
	// KFX emits standalone block-image widths as percentages against KP3's
	// 512px ideal column without inherited synthetic root horizontal margins.
	if forceContentWidth {
		return false
	}
	widthPx, heightPx := pdfImagePixelSize(img)
	return widthPx > 0 && heightPx > 0
}

func pdfBlockImageUsesFullWidthPercent(img *fb2.BookImage) bool {
	// Mirrors KFX ImageWidthPercent: images at or above the 512px ideal column
	// clamp to width: 100%.
	widthPx, heightPx := pdfImagePixelSize(img)
	return widthPx > 0 && heightPx > 0 && float64(widthPx) >= pdfKP3ContentWidthPx
}

func pdfBlockImageReferenceWidth(
	block pdfTextBlock,
	style pdfBlockResolvedStyle,
	availableWidth, rootlessContentWidth float64,
	img *fb2.BookImage,
	forceContentWidth bool,
) float64 {
	widthLimit := availableWidth
	if pdfBlockImageUsesRootlessWidthReference(img, forceContentWidth) {
		widthLimit = rootlessContentWidth
		if block.StripRootHorizontalMargins {
			widthLimit = availableWidth
		}
	}
	return blockContentWidth(widthLimit, style)
}

func pdfBlockImageUsesScreenWidthCap(img *fb2.BookImage, widthPx int) bool {
	if img == nil || widthPx <= int(pdfKP3ContentWidthPx) {
		return false
	}
	mimeType := img.LayoutMimeType
	if mimeType == "" {
		mimeType = img.MimeType
	}
	return strings.Contains(strings.ToLower(mimeType), "gif")
}

func pdfBlockImageScreenWidth(doc pdfDocumentSpec, widthPx int) (float64, bool) {
	if widthPx <= 0 || doc.ScreenWidthPx <= 0 || doc.PageWidth <= 0 {
		return 0, false
	}
	width := float64(widthPx) * doc.PageWidth / float64(doc.ScreenWidthPx)
	return width, width > 0 && !math.IsNaN(width) && !math.IsInf(width, 0)
}

func fitPDFImageDimensions(width, height, maxWidth, maxHeight float64, allowUpscale bool) (float64, float64, bool) {
	if width <= 0 || height <= 0 || maxWidth <= 0 || maxHeight <= 0 {
		return 0, 0, false
	}
	scale := min(maxWidth/width, maxHeight/height)
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0, 0, false
	}
	if !allowUpscale && scale > 1 {
		scale = 1
	}
	width *= scale
	height *= scale
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

func naturalPDFImageSize(doc pdfDocumentSpec, img *fb2.BookImage) (float64, float64) {
	widthPx, heightPx := pdfImagePixelSize(img)
	if widthPx <= 0 || heightPx <= 0 {
		return 0, 0
	}
	if doc.ScreenWidthPx > 0 && doc.ScreenHeightPx > 0 && doc.PageWidth > 0 && doc.PageHeight > 0 {
		return float64(widthPx) * doc.PageWidth / float64(doc.ScreenWidthPx),
			float64(heightPx) * doc.PageHeight / float64(doc.ScreenHeightPx)
	}
	if doc.ScreenDPI > 0 {
		// Use the configured screen density when page/screen geometry is not
		// available (mostly unit tests or direct package use); do not assume a
		// package-level default DPI.
		return float64(widthPx) * pdfPointsPerInch / float64(doc.ScreenDPI),
			float64(heightPx) * pdfPointsPerInch / float64(doc.ScreenDPI)
	}
	return 0, 0
}

func pdfImagePixelSize(img *fb2.BookImage) (int, int) {
	if img == nil {
		return 0, 0
	}
	if img.Dim.Width > 0 && img.Dim.Height > 0 {
		return img.Dim.Width, img.Dim.Height
	}
	if strings.HasSuffix(strings.ToLower(img.MimeType), "svg+xml") {
		width, height, err := imgutil.SVGImageSize(img.Data, 0, 0)
		if err != nil {
			return 0, 0
		}
		return width, height
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func preparePDFImageResources(doc pdfDocumentSpec, pages []pdfPage, nextObjectID *int) (map[string]pdfImageResource, error) {
	ids := usedPDFImageIDs(pages)
	resources := make(map[string]pdfImageResource, len(ids))
	for i, id := range ids {
		img := doc.Images[id]
		if img == nil {
			continue
		}
		log := doc.Log
		if log != nil {
			log = log.With(zap.String("id", id), zap.String("filename", img.Filename))
			if (doc.ImageConfig.RasterizeSVG || doc.ImageConfig.RemoveTransparency) && strings.HasSuffix(strings.ToLower(img.MimeType), "svg+xml") {
				log.Debug("Rasterizing SVG as requested by configuration",
					zap.Bool("rasterize_svg", doc.ImageConfig.RasterizeSVG), zap.Bool("remove_transparency", doc.ImageConfig.RemoveTransparency))
			}
		}
		resource, err := makePDFImageResource(img, doc.ImageConfig, log)
		if err != nil {
			return nil, fmt.Errorf("prepare pdf image %q: %w", id, err)
		}
		resource.ObjectID = *nextObjectID
		resource.Name = fmt.Sprintf("Im%d", i+1)
		(*nextObjectID)++
		resources[id] = resource
	}
	return resources, nil
}

func usedPDFImageIDs(pages []pdfPage) []string {
	seen := make(map[string]bool)
	for _, page := range pages {
		for _, img := range page.Images {
			if img.ImageID != "" {
				seen[img.ImageID] = true
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func assignPDFImageResourceNames(pages []pdfPage, resources map[string]pdfImageResource) {
	for pageIndex := range pages {
		for imageIndex := range pages[pageIndex].Images {
			resource, ok := resources[pages[pageIndex].Images[imageIndex].ImageID]
			if !ok {
				continue
			}
			pages[pageIndex].Images[imageIndex].Name = resource.Name
		}
	}
}

func pageImageXObjects(page pdfPage, resources map[string]pdfImageResource) docwriter.Dict {
	if len(page.Images) == 0 {
		return nil
	}
	xobjects := docwriter.Dict{}
	for _, img := range page.Images {
		resource, ok := resources[img.ImageID]
		if !ok || resource.Name == "" {
			continue
		}
		xobjects[resource.Name] = docwriter.Ref{ObjectNumber: resource.ObjectID}
	}
	if len(xobjects) == 0 {
		return nil
	}
	return xobjects
}

func writePDFImageObjects(writer *docwriter.Writer, resources map[string]pdfImageResource) error {
	if len(resources) == 0 {
		return nil
	}
	ids := make([]string, 0, len(resources))
	for id := range resources {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		resource := resources[id]
		if err := writer.StreamObject(resource.ObjectID, resource.Dict, resource.Data); err != nil {
			return fmt.Errorf("write pdf image %q: %w", id, err)
		}
	}
	return nil
}

func makePDFImageResource(img *fb2.BookImage, cfg config.ImagesConfig, log *zap.Logger) (pdfImageResource, error) {
	if img != nil && !cfg.RasterizeSVG && !cfg.RemoveTransparency && strings.HasSuffix(strings.ToLower(img.MimeType), "svg+xml") {
		// Unsupported features reject the entire scene. Fall back through the existing
		// raster decoder rather than emitting incomplete vectors or treating the SVG
		// as broken merely because the vector backend cannot translate it.
		if resource, err := makePDFSVGForm(img.Data); err == nil {
			return resource, nil
		} else if log != nil {
			log.Debug("Falling back to SVG rasterization for PDF output", zap.Error(err))
		}
	}
	if resource, ok := makeDirectJPEGImageResource(img); ok {
		if cfg.Grayscale != common.GrayscaleModeLuma || resource.Dict["ColorSpace"] == docwriter.Name("DeviceGray") {
			return resource, nil
		}
	}
	decoded, err := decodePDFImage(img)
	if err != nil {
		return pdfImageResource{}, err
	}
	// Backend-only SVG fallback bypasses shared raster preparation. Apply the
	// same grayscale policy here, after native vector selection.
	if cfg.Grayscale == common.GrayscaleModeLuma {
		decoded = imgutil.GrayscaleLuma(decoded)
	}
	if cfg.RasterFormat == common.RasterFormatJpeg {
		// Encoding is deliberately after vector selection, without changing the
		// prepared image's logical dimensions or source-specific layout metadata.
		opaque := image.NewRGBA(decoded.Bounds())
		draw.Draw(opaque, opaque.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(opaque, opaque.Bounds(), decoded, decoded.Bounds().Min, draw.Over)
		var raster image.Image = opaque
		if cfg.Grayscale == common.GrayscaleModeLuma || (cfg.Optimize && imgutil.IsGrayscale(opaque)) {
			gray := image.NewGray(opaque.Bounds())
			draw.Draw(gray, gray.Bounds(), opaque, opaque.Bounds().Min, draw.Src)
			raster = gray
		}
		density := imgutil.JPEGDensityFromDPI(cfg.Screen.DPI)
		data, err := imgutil.EncodeJPEGWithDPI(raster, cfg.JPEGQuality, imgutil.DpiPxPerInch, density, density)
		if err != nil {
			return pdfImageResource{}, fmt.Errorf("encode PDF raster as JPEG: %w", err)
		}
		if resource, ok := makeDirectJPEGImageResource(&fb2.BookImage{Data: data}); ok {
			return resource, nil
		}
		return pdfImageResource{}, errors.New("encoded PDF raster is not a supported JPEG")
	}
	rgb := flattenImageToRGB(decoded)
	data, err := flateImageData(rgb)
	if err != nil {
		return pdfImageResource{}, err
	}
	bounds := decoded.Bounds()
	return pdfImageResource{
		Dict: docwriter.Dict{
			"BitsPerComponent": docwriter.Integer(8),
			"ColorSpace":       docwriter.Name("DeviceRGB"),
			"Filter":           docwriter.Name("FlateDecode"),
			"Height":           docwriter.Integer(bounds.Dy()),
			"Subtype":          docwriter.Name("Image"),
			"Type":             docwriter.Name("XObject"),
			"Width":            docwriter.Integer(bounds.Dx()),
		},
		Data: data,
	}, nil
}

func makeDirectJPEGImageResource(img *fb2.BookImage) (pdfImageResource, bool) {
	if img == nil || len(img.Data) == 0 {
		return pdfImageResource{}, false
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil || format != "jpeg" || cfg.Width <= 0 || cfg.Height <= 0 {
		return pdfImageResource{}, false
	}
	colorSpace := docwriter.Name("DeviceRGB")
	switch cfg.ColorModel {
	case color.GrayModel:
		colorSpace = docwriter.Name("DeviceGray")
	case color.CMYKModel:
		return pdfImageResource{}, false
	}
	return pdfImageResource{
		Dict: docwriter.Dict{
			"BitsPerComponent": docwriter.Integer(8),
			"ColorSpace":       colorSpace,
			"Filter":           docwriter.Name("DCTDecode"),
			"Height":           docwriter.Integer(cfg.Height),
			"Subtype":          docwriter.Name("Image"),
			"Type":             docwriter.Name("XObject"),
			"Width":            docwriter.Integer(cfg.Width),
		},
		Data: img.Data,
	}, true
}

func decodePDFImage(img *fb2.BookImage) (image.Image, error) {
	if img == nil || len(img.Data) == 0 {
		return nil, errors.New("empty image data")
	}
	if strings.HasSuffix(strings.ToLower(img.MimeType), "svg+xml") {
		return imgutil.RasterizeSVGToImage(img.Data, img.Dim.Width, img.Dim.Height, 0)
	}
	decoded, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func flattenImageToRGB(img image.Image) []byte {
	bounds := img.Bounds()
	out := make([]byte, 0, bounds.Dx()*bounds.Dy()*3)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			out = append(out,
				uint8((r+0xffff-a)>>8),
				uint8((g+0xffff-a)>>8),
				uint8((b+0xffff-a)>>8),
			)
		}
	}
	return out
}

func flateImageData(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return nil, fmt.Errorf("compress image data: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finish image data compression: %w", err)
	}
	return buf.Bytes(), nil
}
