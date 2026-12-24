package kfx

import (
	"go.uber.org/zap"
	"golang.org/x/text/language"

	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
	"github.com/rupor-github/fb2cng/v2/content"
	"github.com/rupor-github/fb2cng/v2/convert/metainfo"
	"github.com/rupor-github/fb2cng/v2/fb2"
	"github.com/rupor-github/fb2cng/v2/misc"
)

// BuildMetadata creates the $258 metadata fragment from content.
// This contains reading_orders for navigation.
func BuildMetadata(sectionNames sectionNameList) *Fragment {
	metadata := NewStruct()

	// Reading orders ($169) - must match document_data
	if len(sectionNames) > 0 {
		sections := make([]any, 0, len(sectionNames))
		for _, name := range sectionNames {
			sections = append(sections, SymbolByName(name))
		}
		readingOrder := NewReadingOrder(SymDefault, sections)
		metadata.SetList(SymReadingOrders, []any{readingOrder})
	}

	return NewRootFragment(SymMetadata, metadata)
}

// BuildBookMetadata creates the $490 book_metadata fragment.
// This contains categorised metadata: title, author, language, etc.
// If fontInfo has a body font, override_kindle_font is set to true.
func BuildBookMetadata(
	c *content.Content,
	cfg *config.DocumentConfig,
	containerID, coverResourceName string,
	fontInfo *FontInfo,
	log *zap.Logger,
) *Fragment {
	// Kindle title metadata
	titleMetadata := make([]any, 0)

	// Stable IDs (these don't need to match Amazon exactly, but having them helps parity/compat)
	asin := c.ASIN
	if asin == "" {
		asin = hashToAlphanumeric(c.Book.Description.DocumentInfo.ID, 32)
	}
	if asin != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("ASIN", asin))
		titleMetadata = append(titleMetadata, NewMetadataEntry("content_id", asin))
	}
	if containerID != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("asset_id", containerID))
	}
	bookID := c.Book.Description.DocumentInfo.ID
	if bookID != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("book_id", bookID))
	}
	contentType := "PDOC"
	if c.KindleEbook {
		contentType = "EBOK"
	}
	titleMetadata = append(titleMetadata, NewMetadataEntry("cde_content_type", contentType))
	if coverResourceName != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("cover_image", coverResourceName))
	}
	// Common boolean flags present in reference output.
	// override_kindle_font is true when embedded fonts are used for body text.
	titleMetadata = append(titleMetadata, NewMetadataEntry("is_sample", false))
	titleMetadata = append(titleMetadata, NewMetadataEntry("override_kindle_font", fontInfo.HasBodyFont()))

	// Title
	title := c.Book.Description.TitleInfo.BookTitle.Value
	if cfg.Metainformation.TitleTemplate != "" {
		expanded, err := c.Book.ExpandTemplateMetainfo(
			config.MetaTitleTemplateFieldName,
			cfg.Metainformation.TitleTemplate,
			c.SrcName,
			c.OutputFormat,
		)
		if err != nil {
			log.Warn("Unable to expand title template for KFX metadata", zap.Error(err))
		} else {
			title = expanded
		}
	}
	if cfg.Metainformation.Transliterate {
		title = fb2.Transliterate(title)
	}
	if title != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("title", title))
	}

	// Author(s)
	for idx, author := range c.Book.Description.TitleInfo.Authors {
		authorName, err := metainfo.PersonName(c.Book, &cfg.Metainformation, c.OutputFormat, idx, &author)
		if err != nil {
			log.Warn("Unable to expand author name template for KFX metadata", zap.Error(err))
		}
		if authorName != "" {
			titleMetadata = append(titleMetadata, NewMetadataEntry("author", authorName))
		}
	}

	// Language
	if lang := c.Book.Description.TitleInfo.Lang; lang != language.Und {
		titleMetadata = append(titleMetadata, NewMetadataEntry("language", lang.String()))
	}

	// Publisher
	if publisher := metainfo.Publisher(c.Book.Description.PublishInfo); publisher != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("publisher", publisher))
	}
	if date, err := metainfo.KindleIssueDate(&c.Book.Description); err != nil {
		log.Debug("Invalid date metadata, skipping", zap.Error(err))
	} else if date != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("issue_date", date))
	}
	if isbn, kind, err := metainfo.ISBN(c.Book.Description.PublishInfo); err != nil {
		log.Debug("Invalid ISBN metadata, skipping", zap.Error(err))
	} else if isbn != "" {
		titleMetadata = append(titleMetadata, NewMetadataEntry("ISBN", isbn))
		switch kind {
		case common.ISBNKind10:
			titleMetadata = append(titleMetadata, NewMetadataEntry("ISBN-10", isbn))
		case common.ISBNKind13:
			titleMetadata = append(titleMetadata, NewMetadataEntry("ISBN-13", isbn))
		}
	}

	// Description/annotation
	if annot := c.Book.Description.TitleInfo.Annotation; annot != nil {
		desc := annot.AsPlainText()
		if desc != "" {
			titleMetadata = append(titleMetadata, NewMetadataEntry("description", desc))
		}
	}

	// Build categorised metadata structure
	categories := make([]any, 0)
	if len(titleMetadata) > 0 {
		categories = append(categories, NewCategorisedMetadata("kindle_title_metadata", titleMetadata))
	}

	// Kindle audit metadata (creator info)
	auditMetadata := []any{
		NewMetadataEntry("creator_version", misc.GetVersion()),
		NewMetadataEntry("file_creator", misc.GetAppName()),
	}
	categories = append(categories, NewCategorisedMetadata("kindle_audit_metadata", auditMetadata))

	// Kindle ebook metadata (capabilities)
	ebookMetadata := []any{
		NewMetadataEntry("selection", "enabled"),
		NewMetadataEntry("nested_span", "enabled"),
	}
	categories = append(categories, NewCategorisedMetadata("kindle_ebook_metadata", ebookMetadata))

	// Kindle capability metadata (empty but required)
	categories = append(categories, NewCategorisedMetadata("kindle_capability_metadata", []any{}))

	bookMetadata := NewStruct().SetList(SymCatMetadata, categories) // $491

	return NewRootFragment(SymBookMetadata, bookMetadata)
}

// BuildDocumentData creates the $538 document_data fragment.
// This contains reading orders and global reading defaults.
// If fontInfo has a body font, the font_family ($11) field is included.
func BuildDocumentData(sectionNames sectionNameList, maxID int, fontInfo *FontInfo) *Fragment {
	// Build reading order with section list as symbol references
	sections := make([]any, 0, len(sectionNames))
	for _, name := range sectionNames {
		sections = append(sections, SymbolByName(name))
	}

	readingOrder := NewReadingOrder(SymDefault, sections) // $351 = default

	// Use a string-keyed map because KP3 includes a non-$ field name: "max_id".
	// This will be added to the local symbol table automatically.
	docData := map[string]any{
		"$16":    DimensionValue(DefaultFontSizeEm, SymUnitEm),   // font_size: default 1em
		"$42":    DimensionValue(DefaultLineHeightEm, SymUnitEm), // line_height: default 1.2em
		"$112":   SymbolValue(SymAuto),
		"$192":   SymbolValue(SymLtr),
		"$436":   SymbolValue(SymEnabled),
		"$477":   SymbolValue(SymWidth),
		"$560":   SymbolValue(SymHorizontalTb),
		"$169":   []any{readingOrder},
		"max_id": int64(maxID),
	}

	// Add font_family when body font is specified
	if fontInfo.HasBodyFont() {
		docData["$11"] = fontInfo.GetKFXFontFamily()
	}

	return NewRootFragment(SymDocumentData, docData)
}
