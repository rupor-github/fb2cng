package kfx

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"go.uber.org/zap"

	"github.com/rupor-github/fb2cng/v2/config"
	"github.com/rupor-github/fb2cng/v2/fb2"
)

// imageResourceInfo holds image resource information including dimensions.
// Used to create KP3-compatible width-based styles for images.
type imageResourceInfo struct {
	ResourceName string // KFX resource name (e.g., "e1")
	Width        int    // Image width in pixels
	Height       int    // Image height in pixels
	Vector       *kvgArtwork
}

type imageResourceInfoByID map[string]imageResourceInfo

func buildImageResourceFragments(
	images fb2.BookImages, coverID string, cfg *config.ImagesConfig, log *zap.Logger,
) ([]*Fragment, []*Fragment, imageResourceInfoByID) {
	if len(images) == 0 {
		return nil, nil, nil
	}

	ids := make([]string, 0, len(images))
	for id := range images {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	external := make([]*Fragment, 0, len(images))
	raw := make([]*Fragment, 0, len(images))
	resourceInfoByImageID := make(imageResourceInfoByID, len(images))

	idx := 0
	for _, id := range ids {
		img := images[id]
		if img == nil || len(img.Data) == 0 {
			continue
		}

		format := imageFormatSymbol(img.MimeType)
		isSVG := strings.EqualFold(strings.TrimSpace(img.MimeType), "image/svg+xml")
		if format < 0 && !isSVG {
			continue
		}

		idx++
		location := makeResourceLocation(idx)
		resourceName := makeResourceName(idx)
		if isSVG {
			if id != coverID && !cfg.RasterizeSVG && !cfg.RemoveTransparency {
				art, err := compileKVGArtwork(img.Data)
				if err == nil {
					art.Source, art.ImageID, art.Location = img, id, location
					width, height := img.Dim.Width, img.Dim.Height
					if width <= 0 || height <= 0 {
						width, height = int(math.Ceil(art.Width)), int(math.Ceil(art.Height))
					}
					resourceInfoByImageID[id] = imageResourceInfo{
						ResourceName: resourceName, Width: width, Height: height, Vector: art,
					}
					continue
				}
				log.Debug("Falling back to SVG rasterization for Kindle output",
					zap.String("id", id), zap.String("filename", img.Filename), zap.Error(err))
			} else if cfg.RasterizeSVG || cfg.RemoveTransparency {
				log.Debug("Rasterizing SVG as requested by configuration", zap.String("id", id), zap.String("filename", img.Filename),
					zap.Bool("rasterize_svg", cfg.RasterizeSVG), zap.Bool("remove_transparency", cfg.RemoveTransparency))
			}
			img = rasterizeKindleSVG(id, img, id == coverID, cfg, log)
			format = imageFormatSymbol(img.MimeType)
			if format < 0 {
				continue
			}
		}

		external = append(external, &Fragment{
			FType:   SymExtResource,
			FIDName: resourceName,
			Value: NewExternalResource(location, format, formatSymbolToMIME(format), int64(img.Dim.Width), int64(img.Dim.Height)).
				Set(SymResourceName, SymbolByName(resourceName)), // $175 = resource_name as symbol
		})

		raw = append(raw, &Fragment{
			FType:   SymRawMedia,
			FIDName: location, // fid == location
			Value:   RawValue(img.Data),
		})

		resourceInfoByImageID[id] = imageResourceInfo{
			ResourceName: resourceName,
			Width:        img.Dim.Width,
			Height:       img.Dim.Height,
		}
	}

	return external, raw, resourceInfoByImageID
}

func makeResourceLocation(idx int) string {
	// Matches reference KFX pattern: "resource/rsrcXYZ" where XYZ is base36-encoded index.
	// Base36 encoding is used to keep resource location strings compact while maintaining
	// compatibility with Amazon's KFX format conventions.
	return fmt.Sprintf("resource/rsrc%s", toBase36(idx))
}

func makeResourceName(idx int) string {
	// Matches reference KFX pattern: short local symbols like "e40G".
	// Uses base36 encoding for compact representation, consistent with resource locations.
	// These are the fragment IDs (FIDName) for external resource fragments.
	return fmt.Sprintf("e%s", toBase36(idx))
}

func nextResourceLocationIndex(rawMedia []*Fragment) int {
	maxIdx := 0
	for _, frag := range rawMedia {
		idx := resourceLocationIndex(frag.FIDName)
		if idx > maxIdx {
			maxIdx = idx
		}
	}
	return maxIdx + 1
}

func resourceLocationIndex(location string) int {
	const prefix = "resource/rsrc"
	if !strings.HasPrefix(location, prefix) {
		return 0
	}
	idx, err := strconv.ParseInt(location[len(prefix):], 36, 64)
	if err != nil || idx < 0 {
		return 0
	}
	return int(idx)
}

// toBase36 converts an integer to a base36 string (0-9a-z).
// Used for resource naming to match reference KFX format conventions.
// Returns "0" for values <= 0.
func toBase36(v int) string {
	if v <= 0 {
		return "0"
	}
	return strings.ToUpper(strconv.FormatInt(int64(v), 36))
}

func imageFormatSymbol(mimeType string) KFXSymbol {
	m := strings.ToLower(strings.TrimSpace(mimeType))
	switch m {
	case "image/jpeg", "image/jpg":
		return SymFormatJPG
	case "image/png":
		return SymFormatPNG
	case "image/gif":
		return SymFormatGIF
	default:
		return -1
	}
}

// formatSymbolToMIME returns the canonical MIME type for a format symbol.
// KFX uses "image/jpg" (not "image/jpeg") to match reference output.
func formatSymbolToMIME(format KFXSymbol) string {
	switch format {
	case SymFormatJPG:
		return "image/jpg"
	case SymFormatPNG:
		return "image/png"
	case SymFormatGIF:
		return "image/gif"
	default:
		return ""
	}
}
