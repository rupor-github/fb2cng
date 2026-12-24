package pdf

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
	"github.com/rupor-github/fb2cng/v2/content"
	contentText "github.com/rupor-github/fb2cng/v2/content/text"
	"github.com/rupor-github/fb2cng/v2/fb2"
)

func pdfPrintedFootnotesEnabled(c *content.Content) bool {
	return c != nil && c.OutputFormat == common.OutputFmtPdf && c.FootnotesMode.IsFloat()
}

func pdfPrintedFootnoteReferencesRenumbered(c *content.Content) bool {
	return pdfPrintedFootnotesEnabled(c) && c.FootnotesMode == common.FootnotesModeFloatRenumbered
}

func buildPDFPrintedFootnoteBlocks(c *content.Content) map[string]pdfPrintedFootnote {
	// Pre-render footnote sections into normal PDF blocks so the footnote paginator
	// can reuse the same style resolution, inline shaping, tables, and image logic
	// as the main body. Hyperlink-style footnotes skip this path entirely.
	if !pdfPrintedFootnotesEnabled(c) || c.Book == nil || len(c.FootnotesIndex) == 0 {
		return nil
	}

	out := make(map[string]pdfPrintedFootnote, len(c.FootnotesIndex))
	for id, ref := range c.FootnotesIndex {
		section := pdfFootnoteSectionByRef(c.Book, ref)
		if section == nil {
			continue
		}

		titleBlocks := pdfPrintedFootnoteActualTitleBlocks(c, section)
		continuationTitleBlocks := clonePDFTextBlocks(titleBlocks)
		bodyBlocks := pdfPrintedFootnoteBodyBlocks(c, section)
		out[id] = pdfPrintedFootnote{
			ID:                      id,
			LabelText:               pdfPrintedFootnoteTemplateLabel(c, ref, section),
			TitleBlocks:             titleBlocks,
			BodyBlocks:              bodyBlocks,
			ContinuationTitleBlocks: continuationTitleBlocks,
			Blocks:                  append(clonePDFTextBlocks(titleBlocks), bodyBlocks...),
			ContinuationBlocks:      append(clonePDFTextBlocks(continuationTitleBlocks), bodyBlocks...),
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func pdfFootnoteSectionByRef(book *fb2.FictionBook, ref fb2.FootnoteRef) *fb2.Section {
	if book == nil || ref.BodyIdx < 0 || ref.BodyIdx >= len(book.Bodies) {
		return nil
	}
	body := &book.Bodies[ref.BodyIdx]
	if ref.SectionIdx < 0 || ref.SectionIdx >= len(body.Sections) {
		return nil
	}
	return &body.Sections[ref.SectionIdx]
}

func pdfPrintedFootnoteActualTitleBlocks(c *content.Content, section *fb2.Section) []pdfTextBlock {
	if section == nil || pdfTitleEmpty(section.Title) {
		return nil
	}
	title := clonePDFTitle(section.Title)
	var blocks []pdfTextBlock
	appendTitleParagraphBlocks(&blocks, c, title, section.ID, pdfStyleFootnoteTitle, pdfStyleFootnoteTitle, false)
	return blocks
}

func pdfPrintedFootnoteBodyBlocks(c *content.Content, section *fb2.Section) []pdfTextBlock {
	if section == nil {
		return nil
	}
	copySection := *section
	copySection.Title = nil
	var blocks []pdfTextBlock
	appendFootnoteSectionContentBlocks(&blocks, c, &copySection, nil)
	return applyPDFFootnoteContextToBlocks(blocks)
}

func applyPDFFootnoteContextToBlocks(blocks []pdfTextBlock) []pdfTextBlock {
	for i := range blocks {
		blocks[i].ContextClasses = joinStyleClasses(blocks[i].ContextClasses, pdfStyleFootnote)
	}
	return blocks
}

func pdfPrintedFootnotePageBlocks(note pdfPrintedFootnote, pageLabel string, continuation bool) []pdfTextBlock {
	// Each rendered chunk starts with a visible page-local label. Continuation pages
	// can use a different title block so repeated labels remain clear without
	// rewriting the original footnote body.
	label := strings.TrimSpace(pageLabel)
	if label == "" {
		label = "?"
	}

	titleBlocks := note.TitleBlocks
	if continuation {
		titleBlocks = note.ContinuationTitleBlocks
	}

	titleText := pdfPrintedFootnoteTitleText(label, note.LabelText)
	var blocks []pdfTextBlock
	if len(titleBlocks) > 0 {
		blocks = append(blocks, pdfRenderedFootnoteTitleBlock(titleText, titleBlocks))
	} else {
		blocks = append(blocks, pdfPageLabelFootnoteTitleBlock(note.ID, titleText, titleBlocks))
	}
	blocks = append(blocks, clonePDFTextBlocks(note.BodyBlocks)...)
	return blocks
}

func pdfPageLabelFootnoteTitleBlock(id string, label string, titleBlocks []pdfTextBlock) pdfTextBlock {
	block := pdfTextBlock{
		Kind:           pdfBlockParagraph,
		ID:             strings.TrimSpace(id),
		Text:           label,
		Runs:           []pdfInlineRun{{Text: label}},
		StyleClasses:   joinStyleClasses(pdfStyleFootnoteTitle, pdfStyleFootnoteTitle+"-first"),
		ContextClasses: pdfStyleFootnoteTitle,
	}
	if len(titleBlocks) > 0 {
		block = clonePDFTextBlock(titleBlocks[0])
		block.Text = label
		block.Runs = []pdfInlineRun{{Text: label}}
	}
	return block
}

func pdfPrintedFootnoteTemplateLabel(c *content.Content, ref fb2.FootnoteRef, section *fb2.Section) string {
	if c == nil || c.Book == nil || strings.TrimSpace(c.FootnoteLabelTemplate) == "" {
		return ""
	}
	body := pdfFootnoteBodyByRef(c.Book, ref)
	templateBodyNum, noteNum := pdfPrintedFootnoteTemplateNumbers(c.Book, ref)
	label, err := c.Book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		c.FootnoteLabelTemplate,
		c.OutputFormat,
		templateBodyNum,
		noteNum,
		body,
		section,
	)
	if err != nil {
		label = fmt.Sprintf("%d.%d", templateBodyNum, noteNum)
	}
	return strings.TrimSpace(label)
}

func pdfFootnoteBodyByRef(book *fb2.FictionBook, ref fb2.FootnoteRef) *fb2.Body {
	if book == nil || ref.BodyIdx < 0 || ref.BodyIdx >= len(book.Bodies) {
		return nil
	}
	return &book.Bodies[ref.BodyIdx]
}

func pdfPrintedFootnoteTemplateNumbers(book *fb2.FictionBook, ref fb2.FootnoteRef) (int, int) {
	bodyNum := ref.BodyNum
	if bodyNum <= 0 {
		bodyNum = pdfFootnoteBodyNumber(book, ref.BodyIdx)
	}
	if pdfFootnoteBodyCount(book) == 1 {
		bodyNum = 0
	}
	noteNum := ref.NoteNum
	if noteNum <= 0 {
		noteNum = ref.SectionIdx + 1
	}
	return bodyNum, noteNum
}

func pdfFootnoteBodyNumber(book *fb2.FictionBook, bodyIndex int) int {
	if book == nil || bodyIndex < 0 || bodyIndex >= len(book.Bodies) {
		return 0
	}
	number := 0
	for i := range book.Bodies {
		if !book.Bodies[i].Footnotes() {
			continue
		}
		number++
		if i == bodyIndex {
			return number
		}
	}
	return 0
}

func pdfFootnoteBodyCount(book *fb2.FictionBook) int {
	if book == nil {
		return 0
	}
	count := 0
	for i := range book.Bodies {
		if book.Bodies[i].Footnotes() {
			count++
		}
	}
	return count
}

func pdfPrintedFootnoteTitleText(label string, suffix string) string {
	suffix = strings.TrimSpace(suffix)
	if suffix == "" {
		return label
	}
	return label + contentText.NBSP + suffix
}

func pdfRenderedFootnoteTitleBlock(text string, titleBlocks []pdfTextBlock) pdfTextBlock {
	if len(titleBlocks) == 0 {
		return pdfPageLabelFootnoteTitleBlock("", text, nil)
	}
	block := clonePDFTextBlock(titleBlocks[0])
	block.Text = text
	block.Runs = []pdfInlineRun{{Text: text}}
	return block
}

func pdfTitleEmpty(title *fb2.Title) bool {
	if title == nil {
		return true
	}
	for i := range title.Items {
		paragraph := title.Items[i].Paragraph
		if paragraph == nil {
			continue
		}
		if paragraph.AsPlainText() != "" || paragraph.AsImageAlt() != "" {
			return false
		}
	}
	return true
}

func clonePDFTextBlocks(blocks []pdfTextBlock) []pdfTextBlock {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]pdfTextBlock, len(blocks))
	for i := range blocks {
		out[i] = clonePDFTextBlock(blocks[i])
	}
	return out
}

func clonePDFTextBlock(block pdfTextBlock) pdfTextBlock {
	clone := block
	clone.Runs = slices.Clone(block.Runs)
	if len(block.Links) > 0 {
		clone.Links = slices.Clone(block.Links)
	}
	if len(block.BacklinkRefIDs) > 0 {
		clone.BacklinkRefIDs = slices.Clone(block.BacklinkRefIDs)
	}
	if len(block.TableCellRuns) > 0 {
		clone.TableCellRuns = make(map[pdfTableCellKey][]pdfInlineRun, len(block.TableCellRuns))
		for key, runs := range block.TableCellRuns {
			clone.TableCellRuns[key] = slices.Clone(runs)
		}
	}
	return clone
}

func clonePDFTitle(title *fb2.Title) *fb2.Title {
	if title == nil {
		return nil
	}
	clone := &fb2.Title{Lang: title.Lang, Items: make([]fb2.TitleItem, len(title.Items))}
	for i := range title.Items {
		clone.Items[i] = fb2.TitleItem{EmptyLine: title.Items[i].EmptyLine}
		if title.Items[i].Paragraph != nil {
			clone.Items[i].Paragraph = clonePDFParagraph(title.Items[i].Paragraph)
		}
	}
	return clone
}

func clonePDFParagraph(paragraph *fb2.Paragraph) *fb2.Paragraph {
	if paragraph == nil {
		return nil
	}
	clone := *paragraph
	clone.Text = clonePDFInlineSegments(paragraph.Text)
	return &clone
}

func clonePDFInlineSegments(segments []fb2.InlineSegment) []fb2.InlineSegment {
	if segments == nil {
		return nil
	}
	clone := make([]fb2.InlineSegment, len(segments))
	for i := range segments {
		clone[i] = segments[i]
		clone[i].Children = clonePDFInlineSegments(segments[i].Children)
	}
	return clone
}

func pdfPrintedFootnoteRefsClickable(c *content.Content) bool {
	return !pdfPrintedFootnotesEnabled(c)
}

func pdfFootnoteTargetIDFromHref(c *content.Content, href string) (string, bool) {
	if c == nil {
		return "", false
	}
	targetID, ok := strings.CutPrefix(strings.TrimSpace(href), "#")
	if !ok || targetID == "" {
		return "", false
	}
	_, ok = c.FootnotesIndex[targetID]
	return targetID, ok
}

func pdfDisablePrintedFootnoteLinks(
	c *content.Content,
	runs []pdfInlineRun,
	links []pdfTextLink,
) ([]pdfInlineRun, []pdfTextLink) {
	if pdfPrintedFootnoteRefsClickable(c) {
		return runs, links
	}

	var changedRuns bool
	for i := range runs {
		targetID, ok := pdfFootnoteTargetIDFromHref(c, runs[i].LinkHref)
		if !ok {
			continue
		}
		runs[i].FootnoteID = targetID
		runs[i].LinkHref = ""
		runs[i].AnchorID = ""
		changedRuns = true
	}
	if changedRuns {
		runs = trimInlineRuns(runs)
	}

	if len(links) == 0 {
		return runs, links
	}
	filtered := links[:0]
	for _, link := range links {
		if _, ok := pdfFootnoteTargetIDFromHref(c, link.Href); ok {
			continue
		}
		filtered = append(filtered, link)
	}
	return runs, filtered
}
