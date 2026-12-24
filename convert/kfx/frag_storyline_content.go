package kfx

import (
	"fmt"
	"strings"

	"fbc/common"
	"fbc/content"
	"fbc/fb2"
)

// processStorylineSectionContent processes FB2 section content for a single storyline.
//
// depth is the structural section nesting depth (1..n) used for:
// - deciding whether a titled nested section becomes a separate storyline (SectionNeedsBreak)
// - computing CSS wrapper margin normalization relative to storylineRootDepth
//
// titleDepth is the visual depth (only increments when entering a titled section) used for:
// - choosing chapter vs section vignettes, wrapper classes, and heading level
//
// When an untitled wrapper <section> exists, depth increments but titleDepth does not,
// so titled children get chapter-level treatment despite being structurally nested.
//
// TOC hierarchy is different: untitled wrapper sections do not create their own TOC
// entries; any titled descendants are attached under the most recently seen titled
// sibling (see inline processing below).
//
// storylineRootDepth is the depth where the current storyline started.
// KP3 normalizes nested wrapper margins relative to this depth.
//
// Titled nested sections whose heading depth has page-break-before: always in CSS
// are collected for the caller to process as separate storylines, while other
// titled sections are processed inline.
//
// Parameters:
//   - nestedTitledSections: receives titled nested sections that should become separate storylines
//   - directChildTOC: receives TOC entries for sections processed inline
func processStorylineSectionContent(
	c *content.Content,
	section *fb2.Section,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	depth int,
	titleDepth int,
	storylineRootDepth int,
	directChildTOC *[]*TOCEntry,
	nestedTitledSections *[]sectionWorkItem,
	idToEID eidByFB2ID,
) error {
	// Enter section container for margin collapsing tracking.
	// Section content is a standard container (no title-block mode).
	//
	// Important: we do NOT push "section" into sectionCtx below to avoid .section overriding
	// descendant paragraph styles via the cascade.
	sb.EnterContainer(ContainerSection, 0)
	defer sb.ExitContainer()

	if section == nil {
		return nil
	}
	oldSectionTitle := c.CurrentSectionTitle
	if title := section.AsTitleText(""); title != "" {
		c.CurrentSectionTitle = title
	}
	defer func() { c.CurrentSectionTitle = oldSectionTitle }()

	// KP3 does not always materialize .section { margin: 1em 0 } onto the first/last element.
	// In particular, for image-only sections (images + empty-lines), KP3 does not apply the
	// section container margins to the first image.
	//
	// We model this by only applying section container margins when the section has
	// non-trivial (non-image) content.
	if sectionHasNonTrivialContent(section) {
		styles.EnsureBaseStyle("section")
		sb.SetContainerMargins(NewStyleContext(styles).ExtractContainerMargins("div", "section"))
	}

	if section.ID != "" {
		if _, exists := idToEID[section.ID]; !exists {
			idToEID[section.ID] = anchorTarget{EID: sb.NextEID()}
		}
	}

	// Per FictionBook.xsd sectionType sequence: title -> epigraph -> image -> annotation -> content

	// Process title with wrapper (mirrors EPUB's <div class="chapter-title"> or <div class="section-title">)
	if section.Title != nil {
		// Determine wrapper class, header class base, and heading level based on titleDepth.
		// titleDepth drives the chapter-vs-section distinction: titleDepth==1 means chapter treatment,
		// titleDepth>1 means section treatment. This correctly handles untitled wrapper <section>
		// elements that don't increment titleDepth.
		var wrapperClass, headerClassBase string
		var headingLevel int
		var vigTopPos, vigBottomPos common.VignettePos
		if titleDepth == 1 {
			wrapperClass = "chapter-title"
			headerClassBase = "chapter-title-header"
			headingLevel = 1
			vigTopPos = common.VignettePosChapterTitleTop
			vigBottomPos = common.VignettePosChapterTitleBottom
		} else {
			// KP3 normalizes nested section title wrapper margins relative to the depth where the
			// storyline started. For storylines that start at depth=2, wrapper levels are shifted
			// down by 1 (depth 3 -> wrapper -h2, etc.). For storylines that start at depth=1,
			// wrapper levels match depth (depth 3 -> wrapper -h3).
			normalized := depth
			if storylineRootDepth > 1 {
				normalized = depth - (storylineRootDepth - 1)
			}
			normalized = max(normalized, 2)
			// Two depth encodings are needed to match KP3:
			// - section-title-wrap-hN uses KP3's normalized wrapper depth (relative to storyline root)
			// - section-title-vig-hN keys vignette spacing to the ACTUAL heading level (relative to book)
			wrapperClass = fmt.Sprintf(
				"section-title section-title-h%d section-title-wrap-h%d section-title-vig-h%d",
				min(normalized, 6),
				min(normalized, 6),
				min(depth, 6),
			)
			headerClassBase = "section-title-header"
			// Map depth to heading level: 2->h2, 3->h3, 4->h4, 5->h5, 6+->h6
			headingLevel = min(depth, 6)
			vigTopPos = common.VignettePosSectionTitleTop
			vigBottomPos = common.VignettePosSectionTitleBottom
		}

		// Start wrapper block - this is the KFX equivalent of <div class="chapter-title"> or <div class="section-title">
		// Children get position-based style filtering: first keeps top margin, last keeps bottom, middle loses both.
		sb.StartBlock(wrapperClass, styles, nil)

		// Add top vignette - style resolved with position filtering at build time
		addVignetteImage(c.Book, sb, imageResources, vigTopPos)

		// Add title as single combined heading entry (matches KP3 behavior)
		// Context includes wrapper class for margin inheritance
		titleCtx := NewStyleContext(styles).Push("div", wrapperClass)
		markTitleStylesUsed(wrapperClass, headerClassBase, styles)
		addTitleAsHeading(c, section.Title, titleCtx, headerClassBase, headingLevel, sb, styles, imageResources, ca, idToEID)
		// A title paragraph with no rendered entry can still point to its section.
		if target, ok := idToEID[section.ID]; ok {
			for _, item := range section.Title.Items {
				if item.Paragraph != nil && item.Paragraph.ID != "" {
					if _, exists := idToEID[item.Paragraph.ID]; !exists {
						idToEID[item.Paragraph.ID] = target
					}
				}
			}
		}

		// Add bottom vignette - style resolved with position filtering at build time
		addVignetteImage(c.Book, sb, imageResources, vigBottomPos)

		// End wrapper block
		sb.EndBlock()
	}

	// Compute child depths once per section.
	// Structural depth always increases when entering a nested <section>, even if the wrapper is untitled.
	childDepth := depth + 1
	// Title depth only increases when entering a titled section.
	// For untitled wrappers, children inherit the same titleDepth.
	childTitleDepth := titleDepth
	if section.HasTitle() {
		childTitleDepth = titleDepth + 1
	}

	// Process epigraphs - KFX doesn't use wrapper blocks for epigraphs.
	// Instead, apply epigraph styling directly to each paragraph as flat siblings.
	// This matches KP3 reference output where margin-left is on each paragraph.
	// Position filtering is applied within each epigraph's items.
	for _, epigraph := range section.Epigraphs {
		// Enter epigraph container for margin collapsing tracking.
		// Use FlagTransferMBToLastChild so that epigraph's margin-bottom goes to its last child
		// (text-author if present) rather than bubbling up to sibling collapsing.
		sb.EnterContainer(ContainerEpigraph, FlagTransferMBToLastChild)

		// If epigraph has an ID, assign it to the first content item
		if epigraph.Flow.ID != "" {
			if _, exists := idToEID[epigraph.Flow.ID]; !exists {
				// NextEID returns the EID that will be assigned to the next content item
				idToEID[epigraph.Flow.ID] = anchorTarget{EID: sb.NextEID()}
			}
		}

		epigraphCtx := NewStyleContext(styles).PushBlock("div", "epigraph")
		// Store container margins for post-processing
		sb.SetContainerMargins(epigraphCtx.ExtractContainerMargins("div", "epigraph"))

		for i := range epigraph.Flow.Items {
			var next *fb2.FlowItem
			if i+1 < len(epigraph.Flow.Items) {
				next = &epigraph.Flow.Items[i+1]
			}
			processFlowItem(c, &epigraph.Flow.Items[i], next, epigraphCtx, "epigraph", sb, styles, imageResources, ca, idToEID)
		}
		for i := range epigraph.TextAuthors {
			addParagraphWithImages(c, &epigraph.TextAuthors[i], epigraphCtx, "text-author", 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

		sb.ExitContainer() // Exit epigraph container
	}

	// Process section image (per FictionBook.xsd sectionType sequence: title -> epigraph -> image -> annotation)
	if section.Image != nil {
		imgID := strings.TrimPrefix(section.Image.Href, "#")
		if imgInfo, ok := imageResources[imgID]; ok {
			ctx := NewStyleContext(styles)
			resolved, isFloatImage := ctx.ResolveImageWithDimensions(ImageBlock, imgInfo.Width, imgInfo.Height, "image")
			eid := sb.AddImage(imgInfo.ResourceName, resolved, section.Image.Alt, isFloatImage)
			if section.Image.ID != "" {
				if _, exists := idToEID[section.Image.ID]; !exists {
					idToEID[section.Image.ID] = anchorTarget{EID: eid}
				}
			}
		}
	}

	// Process annotation.
	if section.Annotation != nil {
		// KP3 sometimes emits an actual wrapper entry (content_list) for annotations.
		// Heuristic: use a wrapper when there are multiple block items.
		if len(section.Annotation.Items) > 1 {
			// Wrapper-backed annotation can render its own container margins, so do NOT force
			// transferring mb to the last child. Keeping mb on children prevents KP3-like
			// sibling collapsing (last child mb should bubble up to the wrapper and collapse
			// into the following element's mt).
			wrapperEID := sb.StartBlock("annotation", styles, &BlockOptions{Kind: ContainerAnnotation})

			// If annotation has an ID, assign it to the wrapper entry.
			if section.Annotation.ID != "" {
				if _, exists := idToEID[section.Annotation.ID]; !exists {
					idToEID[section.Annotation.ID] = anchorTarget{EID: wrapperEID}
				}
			}

			// Store container margins for post-processing (applies to the wrapper-backed container).
			// Use Push (not PushBlock) so container ml/mr remain on the wrapper rather than being
			// inherited by each child paragraph.
			annotationCtx := NewStyleContext(styles).Push("div", "annotation")
			sb.SetContainerMargins(NewStyleContext(styles).ExtractContainerMargins("div", "annotation"))
			for i := range section.Annotation.Items {
				var next *fb2.FlowItem
				if i+1 < len(section.Annotation.Items) {
					next = &section.Annotation.Items[i+1]
				}
				processFlowItem(c, &section.Annotation.Items[i], next, annotationCtx, "annotation", sb, styles, imageResources, ca, idToEID)
			}
			sb.EndBlock()
		} else {
			// Flat annotation (no wrapper entry): apply styling directly to each paragraph.
			// Enter annotation container for margin collapsing tracking.
			// Use FlagForceTransferMBToLastChild to always transfer container's margin-bottom to the last paragraph.
			sb.EnterContainer(ContainerAnnotation, FlagForceTransferMBToLastChild)

			// If annotation has an ID, assign it to the first content item.
			if section.Annotation.ID != "" {
				if _, exists := idToEID[section.Annotation.ID]; !exists {
					idToEID[section.Annotation.ID] = anchorTarget{EID: sb.NextEID()}
				}
			}

			annotationCtx := NewStyleContext(styles).PushBlock("div", "annotation")
			sb.SetContainerMargins(annotationCtx.ExtractContainerMargins("div", "annotation"))
			for i := range section.Annotation.Items {
				var next *fb2.FlowItem
				if i+1 < len(section.Annotation.Items) {
					next = &section.Annotation.Items[i+1]
				}
				processFlowItem(c, &section.Annotation.Items[i], next, annotationCtx, "annotation", sb, styles, imageResources, ca, idToEID)
			}

			sb.ExitContainer() // Exit annotation container
		}
	}

	// Process content items
	// Note: We don't push "section" into the style context because the .section CSS class
	// has margins meant for the section CONTAINER, not for elements INSIDE the section.
	// If we pushed "section", its margin-bottom (1em) would incorrectly override paragraph
	// margins via the class cascade. Section is purely structural in FB2.
	sectionCtx := NewStyleContext(styles)
	var lastTitledEntry *TOCEntry

	for i := 0; i < len(section.Content); i++ {
		item := &section.Content[i]
		if item.Kind == fb2.FlowSection && item.Section != nil {
			nestedSection := item.Section

			nextDepth := childDepth
			// Compute titleDepth for the nested section:
			// only increment when entering a titled section.
			nextTitleDepth := childTitleDepth

			// Match EPUB behavior: nested titled sections become separate storylines only
			// when their heading depth is configured to page-break-before: always.
			shouldSplit := nestedSection.HasTitle() && c.Book.SectionNeedsBreak(nextDepth)

			if shouldSplit {
				// Titled section within split depth -> becomes a separate storyline
				// Add to the work queue for the caller to process
				*nestedTitledSections = append(*nestedTitledSections, sectionWorkItem{
					section:     nestedSection,
					depth:       nextDepth,
					titleDepth:  nextTitleDepth,
					parentEntry: nil, // Will be set by caller
					isTopLevel:  false,
				})
			} else {
				// Process inline in this storyline:
				// - Untitled sections at any depth
				// - Titled sections at depth 3+
				firstEID := sb.NextEID()
				if nestedSection.ID != "" {
					if _, exists := idToEID[nestedSection.ID]; !exists {
						idToEID[nestedSection.ID] = anchorTarget{EID: firstEID}
					}
				}

				// Process nested section content recursively (same storyline)
				var childTOC []*TOCEntry
				var childTitledSections []sectionWorkItem
				if err := processStorylineSectionContent(
					c,
					nestedSection,
					sb,
					styles,
					imageResources,
					ca,
					nextDepth,
					nextTitleDepth,
					storylineRootDepth,
					&childTOC,
					&childTitledSections,
					idToEID,
				); err != nil {
					return err
				}

				// Add section-end vignette for inline titled sections (titleDepth > 1)
				// This mirrors EPUB behavior at convert/epub/xhtml.go:797-798
				// Section-end vignette appears at the end of an inline titled section.
				if nestedSection.HasTitle() && nextTitleDepth > 1 {
					addVignetteImage(c.Book, sb, imageResources, common.VignettePosSectionEnd)
				}

				// Any titled sections within split depth found in children still need separate storylines
				*nestedTitledSections = append(*nestedTitledSections, childTitledSections...)

				// Create TOC entry for nested section if it has a title
				if nestedSection.HasTitle() {
					titleText := nestedSection.AsTitleText("")
					tocEntry := &TOCEntry{
						ID:           nestedSection.ID,
						Title:        titleText,
						FirstEID:     firstEID,
						IncludeInTOC: true,
						Children:     childTOC,
					}
					*directChildTOC = append(*directChildTOC, tocEntry)
					lastTitledEntry = tocEntry
				} else if len(childTOC) > 0 {
					// Untitled section - nest children under last titled sibling
					if lastTitledEntry != nil {
						lastTitledEntry.Children = append(lastTitledEntry.Children, childTOC...)
					} else {
						*directChildTOC = append(*directChildTOC, childTOC...)
					}
				}
			}
		} else {
			var next *fb2.FlowItem
			if i+1 < len(section.Content) {
				next = &section.Content[i+1]
			}
			if processDropcapParagraphPair(c, item, next, sectionCtx, sb, styles, imageResources, ca, idToEID) {
				i++
				continue
			}
			processFlowItem(c, item, next, sectionCtx, "section", sb, styles, imageResources, ca, idToEID)
		}
	}

	return nil
}

func processDropcapParagraphPair(
	c *content.Content,
	item, next *fb2.FlowItem,
	ctx StyleContext,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	idToEID eidByFB2ID,
) bool {
	if item == nil || next == nil || item.Kind != fb2.FlowParagraph || next.Kind != fb2.FlowParagraph || item.Paragraph == nil ||
		next.Paragraph == nil {
		return false
	}
	if sb == nil || styles == nil || !paragraphHasTextContent(item.Paragraph) || !paragraphHasTextContent(next.Paragraph) {
		return false
	}

	firstProps := ctx.resolveProperties("p", item.Paragraph.Style)
	if !hasDropcapProperties(firstProps) {
		return false
	}
	secondProps := ctx.resolveProperties("p", next.Paragraph.Style)
	if !hasNegativeHorizontalMargin(firstProps) && !hasNegativeHorizontalMargin(secondProps) {
		return false
	}

	// Match the single-paragraph wrapper path, but keep the immediate following
	// paragraph in the same wrapper. This isolates both paragraphs from negative
	// horizontal margins while preserving those margins on the wrapper. The trigger
	// checks the following paragraph too: a common stylesheet shape is
	// p.has-dropcap { margin-left/right: 0 } followed by ordinary p margins.
	ctx.ConsumePendingMargin()
	styles.EnsureBaseStyle(dropcapMarginWrapperStyle)
	wrapperStyle := resolveDropcapMarginWrapperStyle(ctx, firstProps, secondProps)
	sb.StartBlock(dropcapMarginWrapperStyle, styles, &BlockOptions{Kind: ContainerSection})
	wrappedCtx := ctx.WithoutRootHorizontalMargins()
	addParagraphWithImages(c, item.Paragraph, wrappedCtx, item.Paragraph.Style, 0, sb, styles, imageResources, ca, idToEID, false, true)
	// Once the following paragraph is pulled into the same workaround wrapper, the
	// dropcap paragraph's bottom margin becomes an internal boundary margin. Strip
	// it from the dropcap paragraph, but transfer only the intended normal paragraph
	// gap. This avoids leaking the UA/default 1em dropcap margin into the following
	// paragraph when the source CSS requested margin: 0 or a smaller paragraph gap.
	transfer := dropcapPairBoundaryMargin(firstProps, secondProps)
	sb.MarkPreviousEntryStripMB(&transfer)
	addParagraphWithImages(c, next.Paragraph, wrappedCtx, next.Paragraph.Style, 0, sb, styles, imageResources, ca, idToEID, false, true)
	sb.EndBlock()
	applyResolvedStyleToLastDropcapWrapper(sb, wrapperStyle)
	return true
}

func dropcapPairBoundaryMargin(firstProps, secondProps map[KFXSymbol]any) float64 {
	if mb, ok := marginLH(secondProps, SymMarginBottom); ok {
		return mb
	}

	// If the dropcap paragraph has a custom/smaller bottom margin, preserve it.
	// Do not transfer the built-in HTML paragraph default (1em == 0.833333lh): that
	// is exactly the value that creates the oversized gap when p.has-dropcap or p
	// requested zero/smaller spacing.
	if mb, ok := marginLH(firstProps, SymMarginBottom); ok && mb < defaultParagraphMarginLH()-1e-6 {
		return mb
	}
	return 0
}

func marginLH(props map[KFXSymbol]any, sym KFXSymbol) (float64, bool) {
	v, unit, ok := measureParts(props[sym])
	if !ok || unit != SymUnitLh || v <= 0 {
		return 0, false
	}
	return v, true
}

func defaultParagraphMarginLH() float64 {
	return 1.0 / LineHeightRatio
}

// sectionHasNonTrivialContent reports whether a section has content that should cause
// .section container margins to be applied.
//
// For KP3 parity, sections consisting only of images and empty-lines should not force
// section container margins to materialize on the first/last image.
func sectionHasNonTrivialContent(section *fb2.Section) bool {
	if section == nil {
		return false
	}
	if section.HasTitle() {
		return true
	}
	if len(section.Epigraphs) > 0 {
		return true
	}
	if section.Annotation != nil && len(section.Annotation.Items) > 0 {
		return true
	}
	for i := range section.Content {
		item := &section.Content[i]
		switch item.Kind {
		case fb2.FlowParagraph, fb2.FlowSubtitle, fb2.FlowPoem, fb2.FlowCite, fb2.FlowTable:
			return true
		case fb2.FlowImage, fb2.FlowEmptyLine:
			// Not considered non-trivial content for section margins.
		case fb2.FlowSection:
			if item.Section != nil && sectionHasNonTrivialContent(item.Section) {
				return true
			}
		}
	}
	return false
}

// processFlowItem processes a flow item using ContentAccumulator.
// ctx tracks the full ancestor context chain for CSS cascade emulation.
// contextName is the immediate context name (e.g., "section", "cite") used for subtitle naming.
func processFlowItem(
	c *content.Content,
	item *fb2.FlowItem,
	next *fb2.FlowItem,
	ctx StyleContext,
	contextName string,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	idToEID eidByFB2ID,
) {
	switch item.Kind {
	case fb2.FlowParagraph:
		if item.Paragraph != nil {
			// Consume any pending empty-line margin from StyleContext.
			// This margin was stored for detecting empty-line-before-image cases.
			// When text content comes between empty-line and image, clear it so
			// the image doesn't mistakenly think it was preceded by an empty-line.
			ctx.ConsumePendingMargin()
			// Use full context chain for CSS cascade emulation.
			// Pass context directly - it may have position for margin filtering.
			// Extra classes come from optional custom class in FB2.
			addParagraphWithImages(c, item.Paragraph, ctx, item.Paragraph.Style, 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

	case fb2.FlowSubtitle:
		if item.Subtitle != nil {
			// Consume any pending empty-line margin from StyleContext (see FlowParagraph comment).
			ctx.ConsumePendingMargin()
			// Subtitles use <p> in EPUB, so use p as base here too.
			// Context-specific subtitle style adds alignment, margins.
			// Pass the subtitle class via extraClasses so it's applied directly to the paragraph.
			extraClasses := contextName + "-subtitle"
			if item.Subtitle.Style != "" {
				extraClasses = extraClasses + " " + item.Subtitle.Style
			}
			addParagraphWithImages(c, item.Subtitle, ctx, extraClasses, 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

	case fb2.FlowEmptyLine:
		// KP3 mostly doesn't create content entries for empty-lines. Instead, it adds
		// the empty-line's margin to the following element's margin-top.
		// Additionally, the preceding element's margin-bottom is stripped.
		// This prevents double-spacing (previous mb + empty-line mt).
		//
		// Exception (KP3 behavior): between two block images, KP3 emits a real
		// container spacer entry with margin-top (see AddEmptyLineSpacer).
		// In that case we must NOT strip the previous image's margin-bottom.
		if !sb.PreviousEntryIsImage() {
			sb.MarkPreviousEntryStripMB(nil)
		}
		// Extract the margin value from the emptyline style and store it for the next entry.
		// The margin is stored in StorylineBuilder (for text) and StyleContext (for images).
		// For text elements: stored in ContentRef.EmptyLineMarginTop, applied during post-processing.
		// For images: stored via SetPreviousEntryEmptyLineMarginBottom (special handling).
		styleSpec := "emptyline"
		margin := ctx.GetEmptyLineMargin(styleSpec, styles)
		if margin > 0 {
			// Store in both places:
			// - StorylineBuilder for the next text entry (applied in addEntry)
			// - StyleContext for FlowImage detection (consumed in FlowImage case)
			sb.SetPendingEmptyLineMarginTop(margin)
			ctx.AddEmptyLineMargin(margin)
		}

	case fb2.FlowPoem:
		if item.Poem != nil {
			// KFX doesn't use wrapper blocks for poems - content is flat with styling applied directly.
			// If poem has an ID, assign it to the first content item.
			if item.Poem.ID != "" {
				if _, exists := idToEID[item.Poem.ID]; !exists {
					idToEID[item.Poem.ID] = anchorTarget{EID: sb.NextEID()}
				}
			}
			// processPoem handles PushBlock internally with proper item counting
			processPoem(c, item.Poem, ctx, sb, styles, imageResources, ca, idToEID)
		}

	case fb2.FlowCite:
		if item.Cite != nil {
			// KFX doesn't use wrapper blocks for cites - content is flat with styling applied directly.
			// If cite has an ID, assign it to the first content item.
			if item.Cite.ID != "" {
				if _, exists := idToEID[item.Cite.ID]; !exists {
					idToEID[item.Cite.ID] = anchorTarget{EID: sb.NextEID()}
				}
			}
			// processCite handles PushBlock internally with proper item counting
			processCite(c, item.Cite, ctx, sb, styles, imageResources, ca, idToEID)
		}

	case fb2.FlowTable:
		if item.Table != nil {
			if sb.HasPendingFootnoteMore() {
				sb.consumePendingFootnoteMore()
				addStandaloneFootnoteMoreIndicator(c, sb, styles, ca)
			}
			eid := sb.AddTable(c, item.Table, styles, ca, imageResources, idToEID)
			if item.Table.ID != "" {
				if _, exists := idToEID[item.Table.ID]; !exists {
					idToEID[item.Table.ID] = anchorTarget{EID: eid}
				}
			}
		}

	case fb2.FlowImage:
		if item.Image == nil {
			return
		}
		if sb.HasPendingFootnoteMore() {
			sb.consumePendingFootnoteMore()
			addStandaloneFootnoteMoreIndicator(c, sb, styles, ca)
		}
		imgID := strings.TrimPrefix(item.Image.Href, "#")
		imgInfo, ok := imageResources[imgID]
		if !ok {
			return
		}
		prevWasImage := sb.PreviousEntryIsImage()
		// When empty-line precedes an image, KP3 puts the empty-line margin on the
		// PREVIOUS element (as margin-bottom) rather than on the image (as margin-top).
		// This is different from empty-line followed by text, where the margin goes
		// to the next element's margin-top.
		pendingMargin := ctx.ConsumePendingMargin()
		hadEmptyLineBefore := pendingMargin > 0
		if pendingMargin > 0 {
			// KP3 special case: image + empty-line + image -> emits a spacer container
			// between the images rather than turning the empty-line into image margin.
			if prevWasImage {
				// Clear pending empty-line mt on the builder (the spacer will consume it)
				sb.consumePendingEmptyLineMarginTop()
				sb.AddEmptyLineSpacer(pendingMargin, styles)
			} else {
				// Default: empty-line before image becomes previous element's mb.
				sb.SetPreviousEntryEmptyLineMarginBottom(pendingMargin)
				// Also clear the pending margin from StorylineBuilder since we consumed it
				// (it was set for both places in FlowEmptyLine case)
				sb.consumePendingEmptyLineMarginTop()
			}
		}
		nextIsCaptionLike := next != nil && (next.Kind == fb2.FlowParagraph || next.Kind == fb2.FlowSubtitle)
		resolved, isFloatImage := ctx.ResolveImageWithDimensions(ImageBlock, imgInfo.Width, imgInfo.Height, "image")
		// KP3 quirk (observed in _Test.fb2): for certain full-width block images that are
		// preceded by an <empty-line/>, KP3 injects fixed vertical margins of 2.6lh.
		//
		// In other books (e.g. 3.fb2), similar full-width images without surrounding
		// empty-lines do NOT get this margin. Use the empty-line-before-image signal
		// as the discriminator.
		//
		// Additional discriminator: KP3 does not inject 2.6lh when the image is
		// immediately followed by text (common "figure + caption" pattern). Only apply
		// when the next item is an empty-line/image or we're at the end of the container.
		if !prevWasImage && hadEmptyLineBefore && !nextIsCaptionLike && ImageWidthPercent(imgInfo.Width) >= 100 {
			resolved = ensureFixedBlockImageMargins(styles, resolved, 2.6, 2.6)
			// Prevent post-processing margin collapsing from moving these fixed margins
			// onto adjacent siblings (KP3 keeps 2.6lh on the image itself).
			isFloatImage = true
		}
		eid := sb.AddImage(imgInfo.ResourceName, resolved, item.Image.Alt, isFloatImage)
		if item.Image.ID != "" {
			if _, exists := idToEID[item.Image.ID]; !exists {
				idToEID[item.Image.ID] = anchorTarget{EID: eid}
			}
		}

	case fb2.FlowSection:
		// Nested sections handled in processStorylineSectionContent
	}
}

// processPoem processes poem content using ContentAccumulator.
// Matches EPUB's appendPoemElement handling: title, epigraphs, subtitles, stanzas, text-authors, date.
// ctx contains the ancestor context chain (e.g., may already include "cite" if poem is inside cite).
func processPoem(
	c *content.Content,
	poem *fb2.Poem,
	ctx StyleContext,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	idToEID eidByFB2ID,
) {
	// Enter poem container for margin collapsing tracking.
	// Poem is a standard container (no title-block mode).
	sb.EnterContainer(ContainerPoem, 0)
	defer sb.ExitContainer()

	// Enter poem container for block-level margin accumulation
	poemCtx := ctx.PushBlock("div", "poem")
	// Store container margins for post-processing
	sb.SetContainerMargins(poemCtx.ExtractContainerMargins("div", "poem"))

	// Process poem title - uses addTitleAsParagraphs for proper -first/-next styling
	// (matches EPUB's appendTitleAsDiv pattern)
	if poem.Title != nil {
		addTitleAsParagraphs(c, poem.Title, poemCtx, "poem-title", 0, sb, styles, imageResources, ca, idToEID)
	}

	// Process poem epigraphs - nested container inside poem
	for _, epigraph := range poem.Epigraphs {
		// Enter epigraph container for margin collapsing tracking.
		// Use FlagTransferMBToLastChild so that epigraph's margin-bottom goes to its last child
		// (text-author if present) rather than bubbling up to sibling collapsing.
		sb.EnterContainer(ContainerEpigraph, FlagTransferMBToLastChild)

		// If epigraph has an ID, assign it to the first content item
		if epigraph.Flow.ID != "" {
			if _, exists := idToEID[epigraph.Flow.ID]; !exists {
				idToEID[epigraph.Flow.ID] = anchorTarget{EID: sb.NextEID()}
			}
		}

		epigraphCtx := poemCtx.PushBlock("div", "epigraph")
		// Store container margins for post-processing
		sb.SetContainerMargins(epigraphCtx.ExtractContainerMargins("div", "epigraph"))

		for i := range epigraph.Flow.Items {
			var next *fb2.FlowItem
			if i+1 < len(epigraph.Flow.Items) {
				next = &epigraph.Flow.Items[i+1]
			}
			processFlowItem(c, &epigraph.Flow.Items[i], next, epigraphCtx, "epigraph", sb, styles, imageResources, ca, idToEID)
		}
		for i := range epigraph.TextAuthors {
			addParagraphWithImages(c, &epigraph.TextAuthors[i], epigraphCtx, "text-author", 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

		sb.ExitContainer() // Exit epigraph container
	}

	// Process poem subtitles (matches EPUB's poem.Subtitles handling)
	for i := range poem.Subtitles {
		addParagraphWithImages(c, &poem.Subtitles[i], poemCtx, "poem-subtitle", 0, sb, styles, imageResources, ca, idToEID, true, false)
	}

	// Process stanzas - nested container inside poem
	for _, stanza := range poem.Stanzas {
		// Enter stanza container for margin collapsing tracking.
		// Stanzas use:
		// - FlagStripMiddleMarginBottom: removes mb from all verses except the last
		// - FlagTransferMBToLastChild: stanza's mb goes TO last verse (not FROM it)
		// This matches KP3 behavior where spacing between verses comes from margin-top,
		// and the last verse carries the accumulated stanza margin-bottom.
		sb.EnterContainer(ContainerStanza, FlagStripMiddleMarginBottom|FlagTransferMBToLastChild)

		// Use stanza context for block-level margin accumulation
		stanzaCtx := poemCtx.PushBlock("div", "stanza")
		// Store container margins for post-processing
		sb.SetContainerMargins(stanzaCtx.ExtractContainerMargins("div", "stanza"))

		// Stanza title - uses addTitleAsParagraphs for proper -first/-next styling
		// (matches EPUB's appendTitleAsDiv pattern)
		if stanza.Title != nil {
			addTitleAsParagraphs(c, stanza.Title, stanzaCtx, "stanza-title", 0, sb, styles, imageResources, ca, idToEID)
		}
		// Stanza subtitle (matches EPUB's "stanza-subtitle" class)
		if stanza.Subtitle != nil {
			addParagraphWithImages(c, stanza.Subtitle, stanzaCtx, "stanza-subtitle", 0, sb, styles, imageResources, ca, idToEID, true, false)
		}
		// Verses
		for i := range stanza.Verses {
			addParagraphWithImages(c, &stanza.Verses[i], stanzaCtx, "verse", 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

		sb.ExitContainer() // Exit stanza container
	}

	// Process text authors
	for i := range poem.TextAuthors {
		addParagraphWithImages(c, &poem.TextAuthors[i], poemCtx, "text-author", 0, sb, styles, imageResources, ca, idToEID, true, false)
	}

	// Process poem date (matches EPUB's ".date" class)
	if poem.Date != nil {
		var dateText string
		if poem.Date.Display != "" {
			dateText = poem.Date.Display
		} else if !poem.Date.Value.IsZero() {
			dateText = poem.Date.Value.Format("2006-01-02")
		}
		if dateText != "" {
			// Use immediate resolution with container context for proper margin handling.
			resolvedStyle := poemCtx.Resolve("p", "date")
			contentName, offset := ca.Add(dateText)
			sb.AddContent(SymText, contentName, offset, "", resolvedStyle)
		}
	}
}

// processCite processes cite content using ContentAccumulator.
// Matches EPUB's appendCiteElement handling: processes all flow items with "cite" context,
// followed by text-authors.
// ctx contains the ancestor context chain (already includes "cite" pushed by caller).
func processCite(
	c *content.Content,
	cite *fb2.Cite,
	ctx StyleContext,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	idToEID eidByFB2ID,
) {
	// Enter cite container for margin collapsing tracking.
	// Use FlagTransferMBToLastChild so that the cite's margin-bottom goes to its last child
	// (text-author if present) rather than bubbling up to sibling collapsing. This matches
	// KP3 behavior where the last element of a cite keeps the container's margin-bottom.
	sb.EnterContainer(ContainerCite, FlagTransferMBToLastChild)
	defer sb.ExitContainer()

	// Enter cite container for block-level margin accumulation
	citeCtx := ctx.PushBlock("blockquote", "cite")
	// Store container margins for post-processing
	sb.SetContainerMargins(citeCtx.ExtractContainerMargins("blockquote", "cite"))

	// Process all cite flow items with full context chain
	for i := range cite.Items {
		var next *fb2.FlowItem
		if i+1 < len(cite.Items) {
			next = &cite.Items[i+1]
		}
		processFlowItem(c, &cite.Items[i], next, citeCtx, "cite", sb, styles, imageResources, ca, idToEID)
	}

	// Process text authors
	for i := range cite.TextAuthors {
		addParagraphWithImages(c, &cite.TextAuthors[i], citeCtx, "text-author", 0, sb, styles, imageResources, ca, idToEID, true, false)
	}
}

// processFootnoteSectionContent processes a footnote section content.
// This mirrors EPUB's appendFootnoteSectionContent function, handling all section elements:
// title, epigraphs, image, annotation, and content with special footnote handling
// (more paragraphs indicator and backlinks).
//
// Parameters:
//   - section: the FB2 section to process
//   - addBacklinks: function to add backlink paragraph at the end
func processFootnoteSectionContent(
	c *content.Content,
	section *fb2.Section,
	sb *StorylineBuilder,
	styles *StyleRegistry,
	imageResources imageResourceInfoByID,
	ca *ContentAccumulator,
	idToEID eidByFB2ID,
	addBacklinks func(
		c *content.Content, sectionID string, sb *StorylineBuilder, styles *StyleRegistry, ca *ContentAccumulator, idToEID eidByFB2ID,
	) error,
) error {
	// Enter footnote section container for margin collapsing tracking.
	sb.EnterContainer(ContainerFootnote, 0)
	defer sb.ExitContainer()

	// Process section title FIRST (without registering ID yet)
	// This matches EPUB behavior where the ID is on the body content, not the title
	// Unlike body titles, section titles are styled paragraphs, not semantic headings
	// (matching EPUB's appendTitleAsDiv pattern with "footnote-title" class)
	if section.Title != nil && len(section.Title.Items) > 0 {
		titleCtx := NewStyleContext(styles).PushBlock("div", "footnote-title")
		if styles != nil {
			styles.EnsureBaseStyle("footnote-title")
		}
		addTitleAsParagraphs(c, section.Title, titleCtx, "footnote-title", 0, sb, styles, imageResources, ca, idToEID)
	}

	// NOW register the section ID - it will point to first body content EID
	// This ensures footnote popups show the body content, not the title
	if section.ID != "" {
		if _, exists := idToEID[section.ID]; !exists {
			idToEID[section.ID] = anchorTarget{EID: sb.NextEID()}
		}
	}

	if c.FootnotesMode.IsFloat() {
		// Mark the FIRST content entry after section ID registration as footnote content.
		// This adds position:footer ($183=$455) and yj.classification:footnote ($615=$281).
		// These Kindle popup markers must not be emitted in default mode, where footnotes
		// are ordinary linked sections.
		sb.SetPendingFootnoteContent()
	}

	// Count all visible content units in the footnote section (paragraphs, images, tables)
	// to determine if the first rendered item needs a marker.
	moreIndicatorHidden := styles != nil && styles.IsHidden("footnote-more")
	visibleCount := fb2.CountFootnoteVisibleElements(section)
	needMoreIndicator := c.FootnotesMode.IsFloat() && visibleCount > 1 && c.MoreParaStr != "" && !moreIndicatorHidden
	if needMoreIndicator {
		sb.SetPendingFootnoteMore()
	}

	// Process epigraphs - same pattern as regular sections
	// KFX doesn't use wrapper blocks for epigraphs; apply styling directly to each paragraph.
	for _, epigraph := range section.Epigraphs {
		// Enter epigraph container for margin collapsing tracking.
		// Use FlagTransferMBToLastChild so that epigraph's margin-bottom goes to its last child
		// (text-author if present) rather than bubbling up to sibling collapsing.
		sb.EnterContainer(ContainerEpigraph, FlagTransferMBToLastChild)

		// If epigraph has an ID, assign it to the first content item
		if epigraph.Flow.ID != "" {
			if _, exists := idToEID[epigraph.Flow.ID]; !exists {
				idToEID[epigraph.Flow.ID] = anchorTarget{EID: sb.NextEID()}
			}
		}

		epigraphCtx := NewStyleContext(styles).PushBlock("div", "epigraph")
		// Store container margins for post-processing
		sb.SetContainerMargins(epigraphCtx.ExtractContainerMargins("div", "epigraph"))

		for i := range epigraph.Flow.Items {
			item := &epigraph.Flow.Items[i]

			var next *fb2.FlowItem
			if i+1 < len(epigraph.Flow.Items) {
				next = &epigraph.Flow.Items[i+1]
			}
			processFlowItem(c, item, next, epigraphCtx, "epigraph", sb, styles, imageResources, ca, idToEID)
		}
		for i := range epigraph.TextAuthors {
			addParagraphWithImages(c, &epigraph.TextAuthors[i], epigraphCtx, "text-author", 0, sb, styles, imageResources, ca, idToEID, true, false)
		}

		sb.ExitContainer() // Exit epigraph container
	}

	// Process section image if present
	if section.Image != nil {
		imgID := strings.TrimPrefix(section.Image.Href, "#")
		if imgInfo, ok := imageResources[imgID]; ok {
			if sb.HasPendingFootnoteMore() {
				sb.consumePendingFootnoteMore()
				addStandaloneFootnoteMoreIndicator(c, sb, styles, ca)
			}
			ctx := NewStyleContext(styles)
			resolved, isFloatImage := ctx.ResolveImageWithDimensions(ImageBlock, imgInfo.Width, imgInfo.Height, "image")
			eid := sb.AddImage(imgInfo.ResourceName, resolved, section.Image.Alt, isFloatImage)
			if section.Image.ID != "" {
				if _, exists := idToEID[section.Image.ID]; !exists {
					idToEID[section.Image.ID] = anchorTarget{EID: eid}
				}
			}
		}
	}

	// Process annotation if present
	if section.Annotation != nil {
		// Enter annotation container for margin collapsing tracking.
		// Use FlagForceTransferMBToLastChild to always transfer container's margin-bottom to the last paragraph.
		sb.EnterContainer(ContainerAnnotation, FlagForceTransferMBToLastChild)

		if section.Annotation.ID != "" {
			if _, exists := idToEID[section.Annotation.ID]; !exists {
				idToEID[section.Annotation.ID] = anchorTarget{EID: sb.NextEID()}
			}
		}
		annotationCtx := NewStyleContext(styles).PushBlock("div", "annotation")
		// Store container margins for post-processing
		sb.SetContainerMargins(annotationCtx.ExtractContainerMargins("div", "annotation"))
		for i := range section.Annotation.Items {
			item := &section.Annotation.Items[i]

			var next *fb2.FlowItem
			if i+1 < len(section.Annotation.Items) {
				next = &section.Annotation.Items[i+1]
			}
			processFlowItem(c, item, next, annotationCtx, "annotation", sb, styles, imageResources, ca, idToEID)
		}

		sb.ExitContainer() // Exit annotation container
	}

	// Process section content (paragraphs, poems, etc.)
	footnoteCtx := NewStyleContext(styles).PushBlock("div", "footnote")
	for i := range section.Content {
		item := &section.Content[i]

		var next *fb2.FlowItem
		if i+1 < len(section.Content) {
			next = &section.Content[i+1]
		}
		processFlowItem(c, item, next, footnoteCtx, "footnote", sb, styles, imageResources, ca, idToEID)
	}

	// Add backlink paragraph if this footnote was referenced.
	// Clear any unconsumed pending footnote content flag first — backlinks should NOT
	// receive the footer/footnote markers. For empty footnotes (no body paragraphs),
	// the pending flag would otherwise be consumed by the backlink entry.
	sb.consumePendingFootnoteContent()
	sb.consumePendingFootnoteMore()
	if addBacklinks != nil && section.ID != "" {
		return addBacklinks(c, section.ID, sb, styles, ca, idToEID)
	}
	return nil
}
