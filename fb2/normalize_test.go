package fb2

import (
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"

	"fbc/common"
	"fbc/config"
)

func TestNormalizeFootnotes(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	t.Run("non_footnotes_body_unchanged", func(t *testing.T) {
		body := &Body{
			Kind: BodyMain,
			Sections: []Section{
				{ID: "s1", Title: &Title{Lang: "en"}},
				{ID: "s2", Title: &Title{Lang: "en"}},
			},
		}

		result := body.normalizeFootnotes(log)
		if len(result.Sections) != 2 {
			t.Fatalf("expected 2 sections, got %d", len(result.Sections))
		}
		if result.Sections[0].ID != "s1" || result.Sections[1].ID != "s2" {
			t.Fatalf("sections changed unexpectedly")
		}
	})

	t.Run("skips_sections_without_id", func(t *testing.T) {
		body := &Body{
			Kind: BodyFootnotes,
			Sections: []Section{
				{
					ID:      "note1",
					Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "First"}}}}},
				},
				{
					ID:      "",
					Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Invalid"}}}}},
				},
				{
					ID:      "note2",
					Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Second"}}}}},
				},
			},
		}

		result := body.normalizeFootnotes(log)
		if len(result.Sections) != 2 {
			t.Fatalf("expected 2 sections (skipping one without ID), got %d", len(result.Sections))
		}
		if result.Sections[0].ID != "note1" || result.Sections[1].ID != "note2" {
			t.Fatalf("wrong sections kept: %v, %v", result.Sections[0].ID, result.Sections[1].ID)
		}
	})

	t.Run("flattens_nested_sections", func(t *testing.T) {
		nestedSection := Section{
			ID:    "nested",
			Lang:  "en",
			Title: &Title{Items: []TitleItem{{Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Nested Title"}}}}}},
			Content: []FlowItem{
				{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Nested content"}}}},
			},
		}

		body := &Body{
			Kind: BodyFootnotes,
			Sections: []Section{
				{
					ID:   "note1",
					Lang: "en",
					Content: []FlowItem{
						{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Before"}}}},
						{Kind: FlowSection, Section: &nestedSection},
						{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "After"}}}},
					},
				},
			},
		}

		result := body.normalizeFootnotes(log)
		if len(result.Sections) != 1 {
			t.Fatalf("expected 1 section, got %d", len(result.Sections))
		}

		note := result.Sections[0]
		if note.ID != "note1" {
			t.Fatalf("wrong section ID: %q", note.ID)
		}

		// Should have: "Before" paragraph, nested title as subtitle, nested content paragraph, "After" paragraph
		expectedItems := 4
		if len(note.Content) != expectedItems {
			t.Fatalf("expected %d content items after flattening, got %d", expectedItems, len(note.Content))
		}

		// Check first item
		if note.Content[0].Kind != FlowParagraph {
			t.Fatalf("expected first item to be paragraph")
		}

		// Check second item (flattened title becomes subtitle)
		if note.Content[1].Kind != FlowSubtitle {
			t.Fatalf("expected second item to be subtitle from nested title, got %v", note.Content[1].Kind)
		}

		// Check third item (nested content)
		if note.Content[2].Kind != FlowParagraph {
			t.Fatalf("expected third item to be paragraph from nested content")
		}

		// Check fourth item
		if note.Content[3].Kind != FlowParagraph {
			t.Fatalf("expected fourth item to be paragraph")
		}
	})

	t.Run("converts_section_metadata_to_flow", func(t *testing.T) {
		nestedImg := Image{Href: "#pic", ID: "img1"}
		nestedAnnotation := Flow{
			Items: []FlowItem{
				{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Annotation"}}}},
			},
		}
		nestedEpigraph := Epigraph{
			Flow: Flow{
				ID: "epi1",
				Items: []FlowItem{
					{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Quote"}}}},
				},
			},
			TextAuthors: []Paragraph{
				{Text: []InlineSegment{{Kind: InlineText, Text: "Author"}}},
			},
		}

		nestedSection := Section{
			ID:         "nested",
			Image:      &nestedImg,
			Epigraphs:  []Epigraph{nestedEpigraph},
			Annotation: &nestedAnnotation,
			Content: []FlowItem{
				{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Content"}}}},
			},
		}

		body := &Body{
			Kind: BodyFootnotes,
			Sections: []Section{
				{
					ID:      "note1",
					Content: []FlowItem{{Kind: FlowSection, Section: &nestedSection}},
				},
			},
		}

		result := body.normalizeFootnotes(log)
		note := result.Sections[0]

		// Should have: image, cite (from epigraph), annotation paragraph, content paragraph
		expectedItems := 4
		if len(note.Content) != expectedItems {
			t.Fatalf("expected %d content items, got %d", expectedItems, len(note.Content))
		}

		// Check image
		if note.Content[0].Kind != FlowImage || note.Content[0].Image.Href != "#pic" {
			t.Fatalf("expected first item to be image")
		}

		// Check cite (from epigraph)
		if note.Content[1].Kind != FlowCite {
			t.Fatalf("expected second item to be cite from epigraph")
		}

		// Check annotation content
		if note.Content[2].Kind != FlowParagraph {
			t.Fatalf("expected third item to be paragraph from annotation")
		}

		// Check main content
		if note.Content[3].Kind != FlowParagraph {
			t.Fatalf("expected fourth item to be main content paragraph")
		}
	})

	t.Run("deeply_nested_sections_flattened", func(t *testing.T) {
		deeplyNested := Section{
			ID: "deep",
			Content: []FlowItem{
				{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Deep"}}}},
			},
		}

		middleNested := Section{
			ID: "middle",
			Content: []FlowItem{
				{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Middle"}}}},
				{Kind: FlowSection, Section: &deeplyNested},
			},
		}

		body := &Body{
			Kind: BodyFootnotes,
			Sections: []Section{
				{
					ID: "note1",
					Content: []FlowItem{
						{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Top"}}}},
						{Kind: FlowSection, Section: &middleNested},
					},
				},
			},
		}

		result := body.normalizeFootnotes(log)
		note := result.Sections[0]

		// Should have all content flattened: Top, Middle, Deep
		if len(note.Content) != 3 {
			t.Fatalf("expected 3 content items after deep flattening, got %d", len(note.Content))
		}

		// Verify all are paragraphs with expected text
		texts := []string{"Top", "Middle", "Deep"}
		for i, expected := range texts {
			if note.Content[i].Kind != FlowParagraph {
				t.Fatalf("item %d: expected paragraph", i)
			}
			if len(note.Content[i].Paragraph.Text) == 0 {
				t.Fatalf("item %d: empty text", i)
			}
			if note.Content[i].Paragraph.Text[0].Text != expected {
				t.Fatalf("item %d: expected %q, got %q", i, expected, note.Content[i].Paragraph.Text[0].Text)
			}
		}
	})

	t.Run("adds_title_from_id_when_missing", func(t *testing.T) {
		body := &Body{
			Kind:     BodyFootnotes,
			Sections: []Section{{ID: "noteX", Content: []FlowItem{}}},
		}
		result := body.normalizeFootnotes(log)
		if len(result.Sections) != 1 {
			t.Fatalf("expected 1 section")
		}
		if result.Sections[0].Title == nil {
			t.Fatalf("expected fabricated title")
		}
		para := result.Sections[0].Title.Items[0].Paragraph
		if para == nil || len(para.Text) == 0 || para.Text[0].Text != "~ noteX ~" {
			f := ""
			if para != nil && len(para.Text) > 0 {
				f = para.Text[0].Text
			}
			t.Fatalf("expected title paragraph text noteX, got %q", f)
		}
	})

	t.Run("replaces_empty_title_with_id", func(t *testing.T) {
		// Title exists but only empty line or paragraph without text
		emptyPara := &Paragraph{Text: []InlineSegment{}} // no text segments
		emptyTitle := &Title{Items: []TitleItem{{Paragraph: emptyPara}}}
		body := &Body{Kind: BodyFootnotes, Sections: []Section{{ID: "fn42", Title: emptyTitle}}}
		result := body.normalizeFootnotes(log)
		if result.Sections[0].Title == nil {
			t.Fatalf("expected fabricated title when original empty")
		}
		para := result.Sections[0].Title.Items[0].Paragraph
		if para == nil || len(para.Text) == 0 || para.Text[0].Text != "~ fn42 ~" {
			f := ""
			if para != nil && len(para.Text) > 0 {
				f = para.Text[0].Text
			}
			t.Fatalf("expected fallback title text fn42, got %q", f)
		}
	})
}

func TestFictionBookNormalizeFootnoteBodies(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	// Build a main body that should remain unchanged.
	mainBody := Body{
		Kind: BodyMain,
		Sections: []Section{
			{ID: "main1", Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Main"}}}}}},
		},
	}

	// Build nested footnote section structure to exercise flattening.
	deepNested := Section{
		ID:      "deep",
		Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Deep"}}}}},
	}
	midNested := Section{ID: "mid", Content: []FlowItem{
		{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Middle"}}}},
		{Kind: FlowSection, Section: &deepNested},
	}}
	topFootnote := Section{ID: "note1", Content: []FlowItem{
		{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Top"}}}},
		{Kind: FlowSection, Section: &midNested},
	}}

	footnoteBody := Body{Kind: BodyFootnotes, Sections: []Section{topFootnote}}

	book := &FictionBook{
		Bodies: []Body{mainBody, footnoteBody},
	}

	// Invoke normalization across footnote bodies.
	book, footnotesIndex := book.NormalizeFootnoteBodies(log)

	if len(book.Bodies) != 2 {
		t.Fatalf("expected 2 bodies, got %d", len(book.Bodies))
	}

	// Main body remains unchanged.
	if len(book.Bodies[0].Sections) != 1 || book.Bodies[0].Sections[0].ID != "main1" {
		t.Fatalf("main body sections altered unexpectedly")
	}

	// Footnote body should be normalized: one section (note1) whose content is flattened.
	fnBody := book.Bodies[1]
	if !fnBody.Footnotes() {
		t.Fatalf("second body expected to be footnotes kind")
	}
	if len(fnBody.Sections) != 1 || fnBody.Sections[0].ID != "note1" {
		t.Fatalf("footnote body sections unexpected after normalization")
	}
	// Expect flattened content sequence: Top, Middle, Deep (all paragraphs)
	expectedTexts := []string{"Top", "Middle", "Deep"}
	content := fnBody.Sections[0].Content
	if len(content) != len(expectedTexts) {
		t.Fatalf("expected %d flattened items, got %d", len(expectedTexts), len(content))
	}
	for i, exp := range expectedTexts {
		if content[i].Kind != FlowParagraph || len(content[i].Paragraph.Text) == 0 || content[i].Paragraph.Text[0].Text != exp {
			t.Fatalf("content item %d expected paragraph %q, got %+v", i, exp, content[i])
		}
	}

	// Verify the returned footnote index is correct
	if len(footnotesIndex) != 1 {
		t.Fatalf("expected 1 footnote in index, got %d", len(footnotesIndex))
	}
	ref, exists := footnotesIndex["note1"]
	if !exists {
		t.Fatalf("note1 not found in footnote index")
	}
	if ref.BodyIdx != 1 || ref.SectionIdx != 0 {
		t.Errorf("note1 has wrong index: BodyIdx=%d, SectionIdx=%d", ref.BodyIdx, ref.SectionIdx)
	}
}

func TestNormalizeLinks(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	// Create a book with a broken internal link
	original := &FictionBook{
		Bodies: []Body{
			{
				Kind: BodyMain,
				Sections: []Section{
					{
						ID: "section1",
						Content: []FlowItem{
							{
								Kind: FlowParagraph,
								Paragraph: &Paragraph{
									Text: []InlineSegment{
										{
											Kind:     InlineLink,
											Href:     "#nonexistent",
											LinkType: "note",
											Children: []InlineSegment{
												{Kind: InlineText, Text: "Broken link"},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Normalize links
	normalized, ids, links := original.NormalizeLinks(nil, log)

	// Verify normalized has the link replaced with text
	if normalized.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Kind != InlineText {
		t.Errorf("normalized link was not replaced: kind = %v", normalized.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Kind)
	}
	normalizedText := normalized.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
	if !strings.Contains(normalizedText, "Broken link") || !strings.Contains(normalizedText, "broken link") {
		t.Errorf("normalized text doesn't contain expected content: %q", normalizedText)
	}

	// Verify returned link index doesn't contain the broken link anymore
	if refs, exists := links["nonexistent"]; exists {
		t.Errorf("broken link 'nonexistent' still in link index after normalization: %+v", refs)
	}

	// Verify IDs index is still valid
	if ids["section1"].Type != "section" {
		t.Errorf("section1 not properly indexed")
	}
}

func TestNormalizeSectionTitleLinks(t *testing.T) {
	mainLink := InlineSegment{Kind: InlineLink, Href: "#main-title", Text: "Chapter title"}
	noteLink := InlineSegment{Kind: InlineLink, Href: "#note-title", Text: "Note title"}
	book := &FictionBook{Bodies: []Body{
		{Kind: BodyMain, Sections: []Section{{
			ID:    "chapter",
			Title: &Title{Items: []TitleItem{{Paragraph: &Paragraph{ID: "main-title"}}}},
			Content: []FlowItem{{
				Kind:      FlowParagraph,
				Paragraph: &Paragraph{Text: []InlineSegment{mainLink, noteLink}},
			}},
		}}},
		{Kind: BodyFootnotes, Sections: []Section{{
			ID:    "note",
			Title: &Title{Items: []TitleItem{{Paragraph: &Paragraph{ID: "note-title"}}}},
		}}},
	}}
	_, ids, links := book.NormalizeLinks(nil, zap.NewNop())
	for _, id := range []string{"main-title", "note-title"} {
		if ids[id].Type != "paragraph" || len(links[id]) != 1 {
			t.Errorf("title target %q: ID = %v, links = %v", id, ids[id], links[id])
		}
	}

	book.RetargetFootnoteTitleLinks()
	_, _, links = book.NormalizeLinks(nil, zap.NewNop())
	if len(links["main-title"]) != 1 || len(links["note-title"]) != 0 || len(links["note"]) != 1 {
		t.Fatalf("links after retargeting floating note title: %v", links)
	}
}

func TestNormalizeLinks_BrokenImageLinks(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	original := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				Coverpage: []InlineImage{
					{Href: "#missing-cover", Type: "image/jpeg"},
				},
			},
		},
		Bodies: []Body{
			{
				Kind: BodyMain,
				Sections: []Section{
					{
						ID: "section1",
						Content: []FlowItem{
							{
								Kind: FlowImage,
								Image: &Image{
									Href: "#missing-block-img",
									Alt:  "Missing block image",
								},
							},
							{
								Kind: FlowParagraph,
								Paragraph: &Paragraph{
									Text: []InlineSegment{
										{
											Kind: InlineText,
											Text: "Text with ",
										},
										{
											Kind:  InlineImageSegment,
											Image: &InlineImage{Href: "#missing-inline-img", Alt: "Missing inline"},
										},
										{
											Kind: InlineText,
											Text: " image",
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Normalize links
	normalized, _, _ := original.NormalizeLinks(nil, log)

	// Verify NotFoundImageID was initialized
	if normalized.NotFoundImageID == "" {
		t.Error("NotFoundImageID was not initialized")
	}

	// Verify not-found image binary was added
	foundNotFoundBinary := false
	for i := range normalized.Binaries {
		if normalized.Binaries[i].ID == normalized.NotFoundImageID {
			foundNotFoundBinary = true
			if normalized.Binaries[i].ContentType != "image/svg+xml" {
				t.Errorf("notFoundImage has wrong content type: %s", normalized.Binaries[i].ContentType)
			}
			if len(normalized.Binaries[i].Data) == 0 {
				t.Errorf("notFoundImage has no data")
			}
			break
		}
	}
	if !foundNotFoundBinary {
		t.Error("not-found image binary was not added")
	}

	// Verify coverpage image points to not-found image
	expectedHref := "#" + normalized.NotFoundImageID
	if normalized.Description.TitleInfo.Coverpage[0].Href != expectedHref {
		t.Errorf("coverpage href not redirected: got %q, want %q",
			normalized.Description.TitleInfo.Coverpage[0].Href, expectedHref)
	}

	// Verify block image points to not-found image
	if normalized.Bodies[0].Sections[0].Content[0].Image.Href != expectedHref {
		t.Errorf("block image href not redirected: got %q, want %q",
			normalized.Bodies[0].Sections[0].Content[0].Image.Href, expectedHref)
	}

	// Verify inline image points to not-found image
	inlineImg := normalized.Bodies[0].Sections[0].Content[1].Paragraph.Text[1].Image
	if inlineImg.Href != expectedHref {
		t.Errorf("inline image href not redirected: got %q, want %q",
			inlineImg.Href, expectedHref)
	}

}

func TestEnsureNotFoundImageBinary_Idempotent(t *testing.T) {
	book := &FictionBook{
		NotFoundImageID: "test-not-found-id",
		Binaries: []BinaryObject{
			{ID: "existing-image", ContentType: "image/jpeg", Data: []byte{1, 2, 3}},
		},
	}

	// First call should add the binary
	book.ensureNotFoundImageBinary()
	if len(book.Binaries) != 2 {
		t.Fatalf("expected 2 binaries after first call, got %d", len(book.Binaries))
	}

	// Second call should not add duplicate
	book.ensureNotFoundImageBinary()
	if len(book.Binaries) != 2 {
		t.Errorf("expected 2 binaries after second call (idempotent), got %d", len(book.Binaries))
	}

	// Verify the not-found binary is present
	found := false
	for i := range book.Binaries {
		if book.Binaries[i].ID == book.NotFoundImageID {
			found = true
			break
		}
	}
	if !found {
		t.Error("not-found image binary not found in binaries list")
	}
}

func TestNormalizeIDs_AvoidCollisions(t *testing.T) {
	log := zaptest.NewLogger(t)

	// Create a book with existing IDs that will collide with generated ones
	book := &FictionBook{
		Bodies: []Body{
			{
				Kind: BodyMain,
				Sections: []Section{
					{
						ID: "sect_1", // This exists
						Content: []FlowItem{
							{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Section 1"}}}},
						},
					},
					{
						// No ID - should get sect_2
						Content: []FlowItem{
							{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Section 2"}}}},
						},
					},
					{
						ID: "sect_2", // This exists - so next generated should skip to sect_3
						Content: []FlowItem{
							{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Section 3"}}}},
						},
					},
					{
						// No ID - should get sect_3
						Content: []FlowItem{
							{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Section 4"}}}},
						},
					},
				},
			},
		},
	}

	// Build ID index
	ids := book.buildIDIndex()

	// Normalize IDs
	result, updatedIDs := book.NormalizeIDs(ids, log)

	// Check results - all sections should have unique IDs
	seenIDs := make(map[string]int)
	for i, section := range result.Bodies[0].Sections {
		if prevIdx, exists := seenIDs[section.ID]; exists {
			t.Errorf("Duplicate ID %q found at sections %d and %d", section.ID, prevIdx, i)
		}
		seenIDs[section.ID] = i

		if section.ID == "" {
			t.Errorf("Section %d has empty ID", i)
		}
	}

	// Verify we have exactly 4 unique IDs
	if len(seenIDs) != 4 {
		t.Errorf("Expected 4 unique IDs, got %d", len(seenIDs))
	}

	// Verify the IDs are correct
	sections := result.Bodies[0].Sections
	if sections[0].ID != "sect_1" {
		t.Errorf("Section 0 should keep ID 'sect_1', got %q", sections[0].ID)
	}
	if sections[1].ID != "sect_3" {
		t.Errorf("Section 1 should get ID 'sect_3' (avoiding collision with sect_2), got %q", sections[1].ID)
	}
	if sections[2].ID != "sect_2" {
		t.Errorf("Section 2 should keep ID 'sect_2', got %q", sections[2].ID)
	}
	if sections[3].ID != "sect_4" {
		t.Errorf("Section 3 should get ID 'sect_4', got %q", sections[3].ID)
	}
	_ = updatedIDs // use it
}

func TestNormalizeIDs_UpdatesIndex(t *testing.T) {
	log := zaptest.NewLogger(t)

	book := &FictionBook{
		Bodies: []Body{
			{
				Kind: BodyMain,
				Sections: []Section{
					{
						// No ID
						Content: []FlowItem{
							{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Section 1"}}}},
							{Kind: FlowSubtitle, Subtitle: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Subtitle 1"}}}},
						},
					},
				},
			},
		},
	}

	ids := book.buildIDIndex()
	result, updatedIDs := book.NormalizeIDs(ids, log)

	// Check that generated section ID is in updated index
	sectionID := result.Bodies[0].Sections[0].ID
	if sectionID == "" {
		t.Fatal("Section should have been assigned an ID")
	}

	if ref, exists := updatedIDs[sectionID]; !exists {
		t.Errorf("Updated ID index should contain generated section ID %q", sectionID)
	} else if ref.Type != "section-generated" {
		t.Errorf("Generated section ID %q should have type 'section-generated', got %q", sectionID, ref.Type)
	}

	// Check that subtitles do NOT get auto-generated IDs
	for _, item := range result.Bodies[0].Sections[0].Content {
		if item.Kind == FlowSubtitle && item.Subtitle != nil {
			if item.Subtitle.ID != "" && strings.HasPrefix(item.Subtitle.ID, "subtitle_") {
				t.Errorf("Subtitle should NOT have been assigned an auto-generated ID, got %q", item.Subtitle.ID)
			}
			break
		}
	}
}

func TestNormalizeFootnoteLabels(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))

	t.Run("renumbers_footnotes_with_default_formatter", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "Text with "},
											{
												Kind: InlineLink,
												Href: "#n1",
												Children: []InlineSegment{
													{Kind: InlineText, Text: "[1]"},
												},
											},
											{Kind: InlineText, Text: " and "},
											{
												Kind: InlineLink,
												Href: "#n2",
												Children: []InlineSegment{
													{Kind: InlineText, Text: "[2]"},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note 1"}}}},
							},
						},
						{
							ID: "n2",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note 2"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{
			"n1": {BodyIdx: 1, SectionIdx: 0},
			"n2": {BodyIdx: 1, SectionIdx: 1},
		}

		result, updatedIndex := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		// Check updated index has numbering info
		// BodyNum stays 1 (actual body counter), but DisplayText uses 0 for single footnote body
		if updatedIndex["n1"].BodyNum != 1 {
			t.Errorf("n1 BodyNum = %d, want 1", updatedIndex["n1"].BodyNum)
		}
		if updatedIndex["n1"].DisplayText != "0.1" {
			t.Errorf("n1 DisplayText = %q, want %q", updatedIndex["n1"].DisplayText, "0.1")
		}
		if updatedIndex["n2"].BodyNum != 1 {
			t.Errorf("n2 BodyNum = %d, want 1", updatedIndex["n2"].BodyNum)
		}
		if updatedIndex["n2"].DisplayText != "0.2" {
			t.Errorf("n2 DisplayText = %q, want %q", updatedIndex["n2"].DisplayText, "0.2")
		}

		// Check footnote titles are updated with DisplayText
		if result.Bodies[1].Sections[0].Title == nil {
			t.Fatal("n1 title should not be nil")
		}
		titleText := result.Bodies[1].Sections[0].Title.Items[0].Paragraph.Text[0].Text
		if titleText != "0.1" {
			t.Errorf("n1 title = %q, want %q", titleText, "0.1")
		}

		// Check link text is updated with DisplayText
		linkText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("link to n1 text = %q, want %q", linkText, "0.1")
		}
		linkText2 := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[3].Children[0].Text
		if linkText2 != "0.2" {
			t.Errorf("link to n2 text = %q, want %q", linkText2, "0.2")
		}
	})

	t.Run("preserves_inline_image_footnote_labels", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{{
						ID: "s1",
						Content: []FlowItem{{
							Kind: FlowParagraph,
							Paragraph: &Paragraph{Text: []InlineSegment{
								{Kind: InlineText, Text: "Text with "},
								{
									Kind: InlineLink,
									Href: "#n1",
									Children: []InlineSegment{{
										Kind:  InlineImageSegment,
										Image: &InlineImage{Href: "#label", Alt: "[1.10]"},
									}},
								},
							}},
						}},
					}},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{{
						ID:      "n1",
						Content: []FlowItem{{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}}},
					}},
				},
			},
		}

		result, _ := book.NormalizeFootnoteLabels(
			FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}},
			"{{- .BodyNumber -}}.{{- .NoteNumber -}}",
			common.OutputFmtMd,
			log,
		)

		link := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[1]
		if len(link.Children) != 1 || link.Children[0].Kind != InlineImageSegment || link.Children[0].Image == nil {
			t.Fatalf("inline image label was not preserved: %#v", link.Children)
		}
		if link.Children[0].Image.Href != "#label" || link.Children[0].Image.Alt != "[1.10]" {
			t.Fatalf("inline image label = %#v, want href #label alt [1.10]", link.Children[0].Image)
		}
	})

	t.Run("custom_formatter", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{
												Kind: InlineLink,
												Href: "#n1",
												Children: []InlineSegment{
													{Kind: InlineText, Text: "old"},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{
			"n1": {BodyIdx: 1, SectionIdx: 0},
		}

		result, updatedIndex := book.NormalizeFootnoteLabels(footnotesIndex, "[a.{{- .NoteNumber -}}]", common.OutputFmtEpub3, log)

		if updatedIndex["n1"].DisplayText != "[a.1]" {
			t.Errorf("n1 DisplayText = %q, want %q", updatedIndex["n1"].DisplayText, "[a.1]")
		}

		linkText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Children[0].Text
		if linkText != "[a.1]" {
			t.Errorf("link text = %q, want %q", linkText, "[a.1]")
		}
	})

	t.Run("preserve_link_wrapped_superscript_label", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{{
						ID: "s1",
						Content: []FlowItem{{
							Kind: FlowParagraph,
							Paragraph: &Paragraph{Text: []InlineSegment{{
								Kind: InlineLink,
								Href: "#n1",
								Children: []InlineSegment{{
									Kind: InlineText,
									Text: "\n  ",
								}, {
									Kind:     InlineSup,
									Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}},
								}, {
									Kind: InlineText,
									Text: "\n  ",
								}},
							}}},
						}},
					}},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		link := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0]
		if link.Text != "" {
			t.Fatalf("link text = %q, want empty after label replacement", link.Text)
		}
		children := link.Children
		if len(children) != 1 || children[0].Kind != InlineSup || children[0].Text != "0.1" || len(children[0].Children) != 0 {
			t.Fatalf("link children = %#v, want superscript label", children)
		}
	})

	t.Run("multiple_footnote_bodies", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
											{Kind: InlineLink, Href: "#c1", Children: []InlineSegment{{Kind: InlineText, Text: "[c1]"}}},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Name: "notes",
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note 1"}}}},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Name: "comments",
					Sections: []Section{
						{
							ID: "c1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Comment 1"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{
			"n1": {BodyIdx: 1, SectionIdx: 0},
			"c1": {BodyIdx: 2, SectionIdx: 0},
		}

		_, updatedIndex := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		// First footnote body: n1 should be 1.1
		if updatedIndex["n1"].DisplayText != "1.1" {
			t.Errorf("n1 DisplayText = %q, want %q", updatedIndex["n1"].DisplayText, "1.1")
		}
		if updatedIndex["n1"].BodyNum != 1 || updatedIndex["n1"].NoteNum != 1 {
			t.Errorf("n1 numbering = %d.%d, want 1.1", updatedIndex["n1"].BodyNum, updatedIndex["n1"].NoteNum)
		}

		// Second footnote body: c1 should be 2.1
		if updatedIndex["c1"].DisplayText != "2.1" {
			t.Errorf("c1 DisplayText = %q, want %q", updatedIndex["c1"].DisplayText, "2.1")
		}
		if updatedIndex["c1"].BodyNum != 2 || updatedIndex["c1"].NoteNum != 1 {
			t.Errorf("c1 numbering = %d.%d, want 2.1", updatedIndex["c1"].BodyNum, updatedIndex["c1"].NoteNum)
		}
	})

	t.Run("updates_links_in_epigraph_text_authors", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Epigraphs: []Epigraph{
						{
							Flow: Flow{
								Items: []FlowItem{
									{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Quote"}}}},
								},
							},
							TextAuthors: []Paragraph{
								{
									Text: []InlineSegment{
										{Kind: InlineText, Text: "Author"},
										{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
									},
								},
							},
						},
					},
					Sections: []Section{{ID: "s1"}},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Epigraphs[0].TextAuthors[0].Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("epigraph text-author link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_links_in_section_title", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Title: &Title{
								Items: []TitleItem{
									{
										Paragraph: &Paragraph{
											Text: []InlineSegment{
												{Kind: InlineText, Text: "Chapter"},
												{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Sections[0].Title.Items[0].Paragraph.Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("section title link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_links_in_poem_stanza_verse", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowPoem,
									Poem: &Poem{
										ID: "poem1",
										Stanzas: []Stanza{
											{
												Verses: []Paragraph{
													{
														Text: []InlineSegment{
															{Kind: InlineText, Text: "Verse with "},
															{
																Kind:     InlineLink,
																Href:     "#n1",
																Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Sections[0].Content[0].Poem.Stanzas[0].Verses[0].Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("poem verse link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_cross_references_in_footnotes", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind:     BodyMain,
					Sections: []Section{{ID: "s1"}},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "See also "},
											{Kind: InlineLink, Href: "#n2", Children: []InlineSegment{{Kind: InlineText, Text: "[2]"}}},
										},
									},
								},
							},
						},
						{
							ID: "n2",
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "Back to "},
											{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{
			"n1": {BodyIdx: 1, SectionIdx: 0},
			"n2": {BodyIdx: 1, SectionIdx: 1},
		}

		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		// Cross-reference from n1 to n2
		linkText1 := result.Bodies[1].Sections[0].Content[0].Paragraph.Text[1].Children[0].Text
		if linkText1 != "0.2" {
			t.Errorf("n1->n2 cross-reference link text = %q, want %q", linkText1, "0.2")
		}

		// Cross-reference from n2 to n1
		linkText2 := result.Bodies[1].Sections[1].Content[0].Paragraph.Text[1].Children[0].Text
		if linkText2 != "0.1" {
			t.Errorf("n2->n1 cross-reference link text = %q, want %q", linkText2, "0.1")
		}
	})

	t.Run("updates_links_in_table_cells", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowTable,
									Table: &Table{
										Rows: []TableRow{
											{
												Cells: []TableCell{
													{
														Content: []InlineSegment{
															{Kind: InlineText, Text: "Cell with "},
															{
																Kind:     InlineLink,
																Href:     "#n1",
																Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Sections[0].Content[0].Table.Rows[0].Cells[0].Content[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("table cell link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_links_in_cite_text_authors", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowCite,
									Cite: &Cite{
										Items: []FlowItem{
											{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Quote"}}}},
										},
										TextAuthors: []Paragraph{
											{
												Text: []InlineSegment{
													{Kind: InlineText, Text: "Author"},
													{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Sections[0].Content[0].Cite.TextAuthors[0].Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("cite text-author link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_links_in_poem_title", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowPoem,
									Poem: &Poem{
										ID: "poem1",
										Title: &Title{
											Items: []TitleItem{
												{
													Paragraph: &Paragraph{
														Text: []InlineSegment{
															{Kind: InlineText, Text: "Poem title"},
															{
																Kind:     InlineLink,
																Href:     "#n1",
																Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Bodies[0].Sections[0].Content[0].Poem.Title.Items[0].Paragraph.Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("poem title link text = %q, want %q", linkText, "0.1")
		}
	})

	t.Run("updates_links_in_stanza_title_and_subtitle", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							ID: "s1",
							Content: []FlowItem{
								{
									Kind: FlowPoem,
									Poem: &Poem{
										ID: "poem1",
										Stanzas: []Stanza{
											{
												Title: &Title{
													Items: []TitleItem{
														{
															Paragraph: &Paragraph{
																Text: []InlineSegment{
																	{Kind: InlineText, Text: "Stanza title"},
																	{
																		Kind:     InlineLink,
																		Href:     "#n1",
																		Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}},
																	},
																},
															},
														},
													},
												},
												Subtitle: &Paragraph{
													Text: []InlineSegment{
														{Kind: InlineText, Text: "Subtitle"},
														{Kind: InlineLink, Href: "#n2", Children: []InlineSegment{{Kind: InlineText, Text: "[2]"}}},
													},
												},
												Verses: []Paragraph{},
											},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note 1"}}}},
							},
						},
						{
							ID: "n2",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note 2"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{
			"n1": {BodyIdx: 1, SectionIdx: 0},
			"n2": {BodyIdx: 1, SectionIdx: 1},
		}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		stanza := result.Bodies[0].Sections[0].Content[0].Poem.Stanzas[0]

		titleLinkText := stanza.Title.Items[0].Paragraph.Text[1].Children[0].Text
		if titleLinkText != "0.1" {
			t.Errorf("stanza title link text = %q, want %q", titleLinkText, "0.1")
		}

		subtitleLinkText := stanza.Subtitle.Text[1].Children[0].Text
		if subtitleLinkText != "0.2" {
			t.Errorf("stanza subtitle link text = %q, want %q", subtitleLinkText, "0.2")
		}
	})

	t.Run("updates_links_in_title_info_annotation", func(t *testing.T) {
		book := &FictionBook{
			Description: Description{
				TitleInfo: TitleInfo{
					Annotation: &Flow{
						Items: []FlowItem{
							{
								Kind: FlowParagraph,
								Paragraph: &Paragraph{
									Text: []InlineSegment{
										{Kind: InlineText, Text: "Annotation with "},
										{Kind: InlineLink, Href: "#n1", Children: []InlineSegment{{Kind: InlineText, Text: "[1]"}}},
									},
								},
							},
						},
					},
				},
			},
			Bodies: []Body{
				{
					Kind:     BodyMain,
					Sections: []Section{{ID: "s1"}},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							ID: "n1",
							Content: []FlowItem{
								{Kind: FlowParagraph, Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Note"}}}},
							},
						},
					},
				},
			},
		}

		footnotesIndex := FootnoteRefs{"n1": {BodyIdx: 1, SectionIdx: 0}}
		result, _ := book.NormalizeFootnoteLabels(footnotesIndex, "{{- .BodyNumber -}}.{{- .NoteNumber -}}", common.OutputFmtEpub3, log)

		linkText := result.Description.TitleInfo.Annotation.Items[0].Paragraph.Text[1].Children[0].Text
		if linkText != "0.1" {
			t.Errorf("annotation link text = %q, want %q", linkText, "0.1")
		}
	})
}

func TestTransformText(t *testing.T) {
	t.Run("transforms_regular_paragraphs", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Hello, world!»"},
										},
									},
								},
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "Text with - dashes - here"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
			Dashes: config.TextTransform{
				Enable: true,
				From:   "-",
				To:     "—",
			},
		}

		result := book.TransformText(cfg)

		// Check first paragraph - speech transformation
		text1 := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if text1 != "\"Hello, world!»" {
			t.Errorf("first paragraph text = %q, want %q", text1, "\"Hello, world!»")
		}

		// Check second paragraph - dash transformation (only dashes surrounded by spaces)
		text2 := result.Bodies[0].Sections[0].Content[1].Paragraph.Text[0].Text
		if text2 != "Text with — dashes — here" {
			t.Errorf("second paragraph text = %q, want %q", text2, "Text with — dashes — here")
		}
	})

	t.Run("ignores_subtitles", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowSubtitle,
									Subtitle: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Subtitle text»"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Subtitle should not be transformed
		text := result.Bodies[0].Sections[0].Content[0].Subtitle.Text[0].Text
		if text != "«Subtitle text»" {
			t.Errorf("subtitle text changed = %q, want %q", text, "«Subtitle text»")
		}
	})

	t.Run("ignores_poems", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowPoem,
									Poem: &Poem{
										Stanzas: []Stanza{
											{
												Verses: []Paragraph{
													{
														Text: []InlineSegment{
															{Kind: InlineText, Text: "«Poetry line»"},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Poem verse should not be transformed
		text := result.Bodies[0].Sections[0].Content[0].Poem.Stanzas[0].Verses[0].Text[0].Text
		if text != "«Poetry line»" {
			t.Errorf("poem verse text changed = %q, want %q", text, "«Poetry line»")
		}
	})

	t.Run("ignores_cites", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowCite,
									Cite: &Cite{
										Items: []FlowItem{
											{
												Kind: FlowParagraph,
												Paragraph: &Paragraph{
													Text: []InlineSegment{
														{Kind: InlineText, Text: "«Cited text»"},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Cite paragraph should not be transformed
		text := result.Bodies[0].Sections[0].Content[0].Cite.Items[0].Paragraph.Text[0].Text
		if text != "«Cited text»" {
			t.Errorf("cite text changed = %q, want %q", text, "«Cited text»")
		}
	})

	t.Run("ignores_section_titles", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Title: &Title{
								Items: []TitleItem{
									{
										Paragraph: &Paragraph{
											Text: []InlineSegment{
												{Kind: InlineText, Text: "«Title text»"},
											},
										},
									},
								},
							},
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Content text»"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Title should not be transformed
		titleText := result.Bodies[0].Sections[0].Title.Items[0].Paragraph.Text[0].Text
		if titleText != "«Title text»" {
			t.Errorf("title text changed = %q, want %q", titleText, "«Title text»")
		}

		// Content paragraph should be transformed
		contentText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if contentText != "\"Content text»" {
			t.Errorf("content text = %q, want %q", contentText, "\"Content text»")
		}
	})

	t.Run("transforms_nested_sections", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Parent section»"},
										},
									},
								},
								{
									Kind: FlowSection,
									Section: &Section{
										Content: []FlowItem{
											{
												Kind: FlowParagraph,
												Paragraph: &Paragraph{
													Text: []InlineSegment{
														{Kind: InlineText, Text: "«Nested section»"},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Parent section paragraph should be transformed
		parentText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if parentText != "\"Parent section»" {
			t.Errorf("parent text = %q, want %q", parentText, "\"Parent section»")
		}

		// Nested section paragraph should be transformed
		nestedText := result.Bodies[0].Sections[0].Content[1].Section.Content[0].Paragraph.Text[0].Text
		if nestedText != "\"Nested section»" {
			t.Errorf("nested text = %q, want %q", nestedText, "\"Nested section»")
		}
	})

	t.Run("transforms_nested_inline_segments", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Outer text»"},
											{
												Kind: InlineStrong,
												Children: []InlineSegment{
													{Kind: InlineText, Text: "«Strong text»"},
													{
														Kind: InlineEmphasis,
														Children: []InlineSegment{
															{Kind: InlineText, Text: "«Emphasized»"},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		para := result.Bodies[0].Sections[0].Content[0].Paragraph

		// Outer text should be transformed
		if para.Text[0].Text != "\"Outer text»" {
			t.Errorf("outer text = %q, want %q", para.Text[0].Text, "\"Outer text»")
		}

		// Strong child text should be transformed
		if para.Text[1].Children[0].Text != "\"Strong text»" {
			t.Errorf("strong text = %q, want %q", para.Text[1].Children[0].Text, "\"Strong text»")
		}

		// Emphasis nested child text should be transformed
		if para.Text[1].Children[1].Children[0].Text != "\"Emphasized»" {
			t.Errorf("emphasis text = %q, want %q", para.Text[1].Children[1].Children[0].Text, "\"Emphasized»")
		}
	})

	t.Run("ignores_whitespace_only_segments", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "   \t\n  "},
											{Kind: InlineText, Text: "«Real text»"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Whitespace segment should remain unchanged
		whitespaceText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if whitespaceText != "   \t\n  " {
			t.Errorf("whitespace text changed = %q", whitespaceText)
		}

		// Real text should be transformed
		realText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[1].Text
		if realText != "\"Real text»" {
			t.Errorf("real text = %q, want %q", realText, "\"Real text»")
		}
	})

	t.Run("handles_nil_config", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Text»"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		result := book.TransformText(nil)

		// Text should remain unchanged with nil config
		text := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if text != "«Text»" {
			t.Errorf("text changed with nil config = %q", text)
		}
	})

	t.Run("processes_all_bodies", func(t *testing.T) {
		book := &FictionBook{
			Bodies: []Body{
				{
					Kind: BodyMain,
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Main body»"},
										},
									},
								},
							},
						},
					},
				},
				{
					Kind: BodyFootnotes,
					Sections: []Section{
						{
							Content: []FlowItem{
								{
									Kind: FlowParagraph,
									Paragraph: &Paragraph{
										Text: []InlineSegment{
											{Kind: InlineText, Text: "«Footnote body»"},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		cfg := &config.TextTransformConfig{
			Speech: config.TextTransform{
				Enable: true,
				From:   "«»",
				To:     "\"",
			},
		}

		result := book.TransformText(cfg)

		// Main body should be transformed
		mainText := result.Bodies[0].Sections[0].Content[0].Paragraph.Text[0].Text
		if mainText != "\"Main body»" {
			t.Errorf("main body text = %q, want %q", mainText, "\"Main body»")
		}

		// Footnote body should be transformed
		footnoteText := result.Bodies[1].Sections[0].Content[0].Paragraph.Text[0].Text
		if footnoteText != "\"Footnote body»" {
			t.Errorf("footnote body text = %q, want %q", footnoteText, "\"Footnote body»")
		}
	})
}
