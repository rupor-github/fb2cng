package textout

import (
	"bytes"
	"encoding/base64"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap/zaptest"
	"golang.org/x/text/language"

	"fbc/common"
	"fbc/config"
	"fbc/content"
	"fbc/fb2"
)

func TestRenderMarkdownSVGPolicy(t *testing.T) {
	for _, rasterFormat := range []common.RasterFormat{common.RasterFormatAuto, common.RasterFormatJpeg} {
		t.Run(rasterFormat.String(), func(t *testing.T) {
			for _, mode := range []common.MarkdownImageMode{
				common.MarkdownImageModePlaceholder, common.MarkdownImageModeExternal, common.MarkdownImageModeEmbedded,
			} {
				t.Run(mode.String(), func(t *testing.T) {
					c := testContent(common.OutputFmtMd)
					c.Book.Description.DocumentInfo.ID = "svg-book"
					c.Book.Binaries = []fb2.BinaryObject{{ID: "svg", ContentType: "image/svg+xml", Data: []byte(
						`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20"><rect width="20" height="20"/></svg>`)}}
					c.Book.Bodies = []fb2.Body{{Kind: fb2.BodyMain, Sections: []fb2.Section{{
						Content: []fb2.FlowItem{{Kind: fb2.FlowImage, Image: &fb2.Image{Href: "#svg", Alt: "Picture"}}},
					}}}}
					cfg := testConfig()
					cfg.Markdown.Images, cfg.Images.RasterizeSVG = mode, true
					cfg.Images.RasterFormat = rasterFormat
					cfg.Images.Screen = config.ScreenConfig{Width: 80, Height: 120}
					cfg.Images.Cover.Resize = common.ImageResizeModeNone
					policy := fb2.ImagePolicyFor(common.OutputFmtMd, cfg.Markdown.Images)
					c.ImagesIndex = c.Book.PrepareImages(policy, &cfg.Images, zaptest.NewLogger(t))
					output := filepath.Join(t.TempDir(), "book.md")
					data, err := Render(c, cfg, output)
					if err != nil {
						t.Fatal(err)
					}
					img := c.ImagesIndex["svg"]
					switch mode {
					case common.MarkdownImageModePlaceholder:
						assertContains(t, string(data), "[Image: Picture]")
						if _, err := os.Stat(filepath.Join(filepath.Dir(output), "images-svg-book")); !os.IsNotExist(err) {
							t.Fatalf("placeholder mode unexpectedly wrote assets: %v", err)
						}
					case common.MarkdownImageModeExternal:
						name := filepath.Base(img.Filename)
						assertContains(t, string(data), "![Picture](images-svg-book/"+name+")")
						asset, err := os.ReadFile(filepath.Join(filepath.Dir(output), "images-svg-book", name))
						if err != nil {
							t.Fatal(err)
						}
						decoded, format, err := image.Decode(bytes.NewReader(asset))
						want := "png"
						if rasterFormat == common.RasterFormatJpeg {
							want = "jpeg"
						}
						if err != nil || format != want {
							t.Fatalf("external image format = %q, error = %v", format, err)
						}
						r, g, b, a := decoded.At(decoded.Bounds().Dx()-1, 0).RGBA()
						if want == "png" && a != 0 {
							t.Fatalf("external PNG background alpha = %d", a)
						}
						if want == "jpeg" && min(r, g, b) < 0xf000 {
							t.Fatal("external JPEG background must be white")
						}
					case common.MarkdownImageModeEmbedded:
						if img.MimeType != "image/jpeg" {
							t.Fatalf("embedded MIME = %q, want JPEG", img.MimeType)
						}
						assertContains(t, string(data), "![Picture](data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(img.Data)+")")
					}
				})
			}
		})
	}
}

func TestRenderMarkdownSemanticOutput(t *testing.T) {
	noteNum := 1
	c := testContent(common.OutputFmtMd)
	c.Book.Description.TitleInfo.Authors = []fb2.Author{{FirstName: "Ada", LastName: "Lovelace"}}
	c.Book.Description.TitleInfo.Sequences = []fb2.Sequence{{Name: "Series", Number: &noteNum}}
	c.Book.Description.TitleInfo.Genres = []fb2.GenreRef{{Value: "sf"}}
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter *One*"),
			Image: &fb2.Image{Alt: "Map"},
			Content: []fb2.FlowItem{
				paragraphItem(
					fb2.InlineSegment{Kind: fb2.InlineText, Text: "Hello "},
					fb2.InlineSegment{Kind: fb2.InlineStrong, Text: "world"},
					fb2.InlineSegment{Kind: fb2.InlineText, Text: " "},
					fb2.InlineSegment{Kind: fb2.InlineLink, Href: "https://example.com", Text: "site"},
				),
				paragraphItem(
					fb2.InlineSegment{Kind: fb2.InlineText, Text: "See\n    "},
					fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#chapter-1", Text: "Chapter"},
					fb2.InlineSegment{Kind: fb2.InlineText, Text: "\n    end"},
				),
				paragraphItem(
					fb2.InlineSegment{Kind: fb2.InlineText, Text: "Author"},
					fb2.InlineSegment{Kind: fb2.InlineSup, Text: "1"},
				),
				{Kind: fb2.FlowTable, Table: &fb2.Table{Rows: []fb2.TableRow{
					{Cells: []fb2.TableCell{
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "A"}}},
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "B"}}},
					}},
					{Cells: []fb2.TableCell{
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "1"}}},
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "2"}}},
					}},
				}}},
			},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "---\ntitle: \"Test Book\"\nauthors:\n  - \"Ada Lovelace\"\nseries:\n  - name: \"Series\"\n    number: 1")
	assertContains(t, got, "language: \"en\"")
	assertContains(t, got, "genres:\n  - \"sf\"\n---\n\n# Test Book")
	assertContains(t, got, "## Chapter \\*One\\*")
	assertContains(t, got, "Hello **world** [site](https://example.com)")
	assertContains(t, got, "See [Chapter](#chapter-1) end")
	assertContains(t, got, "Author<sup>1</sup>")
	assertContains(t, got, "[Image: Map]")
	assertContains(t, got, "| A | B |")
	assertContains(t, got, "| --- | --- |")
}

func TestRenderMarkdownFrontMatterUsesMetainformationTemplates(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	noteNum := 2
	c.Book.Description.TitleInfo.BookTitle.Value = "Книга"
	c.Book.Description.TitleInfo.Authors = []fb2.Author{{FirstName: "Ada", LastName: "Lovelace"}}
	c.Book.Description.TitleInfo.Sequences = []fb2.Sequence{{Name: "Analytical Engine", Number: &noteNum}}
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:      "chapter-1",
			Title:   title("Chapter"),
			Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Text"})},
		}},
	}}
	cfg := testConfig()
	cfg.Metainformation.TitleTemplate = `{{ with first .Series }}{{ .Name }} #{{ .Number }}: {{ end }}{{ .Title }} - копия`
	cfg.Metainformation.CreatorNameTemplate = `{{ .LastName }}, {{ .FirstName }}`
	cfg.Metainformation.Transliterate = true

	got, err := renderForTest(c, cfg)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "title: \"Analytical Engine 2 Kniga - kopiia\"")
	assertContains(t, got, "authors:\n  - \"Lovelace Ada\"")
	assertContains(t, got, "---\n\n# Книга")
	if strings.Contains(got, "# Analytical Engine 2 Kniga - kopiia") || strings.Contains(got, "Authors: Ada Lovelace") {
		t.Fatalf("Markdown rendered legacy metadata block instead of YAML front matter:\n%s", got)
	}
}

func TestRenderMarkdownFrontMatterExpandedMetadata(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Description.TitleInfo.Annotation = &fb2.Flow{Items: []fb2.FlowItem{
		paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Short description."}),
	}}
	c.Book.Description.TitleInfo.Translators = []fb2.Author{{FirstName: "Tina", LastName: "Translator"}}
	c.Book.Description.TitleInfo.Keywords = &fb2.TextField{Value: "space; adventure, space"}
	c.Book.Description.DocumentInfo.ID = "book-id"
	c.Book.Description.PublishInfo = &fb2.PublishInfo{
		Publisher: &fb2.TextField{Value: "Test Publisher"},
		Year:      "1999",
		ISBN:      &fb2.TextField{Value: "978-0-306-40615-7"},
	}
	c.Book.Description.SrcTitleInfo = &fb2.TitleInfo{
		BookTitle: fb2.TextField{Value: "Original Title"},
		Lang:      language.French,
	}
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:      "chapter-1",
			Title:   title("Chapter"),
			Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Text"})},
		}},
	}}
	cfg := testConfig()
	cfg.Metainformation.CreatorNameTemplate = `{{ .LastName }}, {{ .FirstName }}`

	got, err := renderForTest(c, cfg)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, `description: "Short description."`)
	assertContains(t, got, `publisher: "Test Publisher"`)
	assertContains(t, got, "translators:\n  - \"Translator, Tina\"")
	assertContains(t, got, `date: "1999"`)
	assertContains(t, got, "keywords:\n  - \"space\"\n  - \"adventure\"")
	assertContains(t, got, `isbn: "9780306406157"`)
	assertContains(t, got, `identifier: "book-id"`)
	assertContains(t, got, `source_title: "Original Title"`)
	assertContains(t, got, `source_language: "fr"`)
}

func TestRenderMarkdownTOCLinksToStableAnchors(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.SetSectionPageBreaks(map[int]bool{2: true})
	chapterTitle := title("Chapter One")
	chapterTitle.Items[0].Paragraph.ID = "first-title"
	chapterTitle.Items = append(chapterTitle.Items, fb2.TitleItem{
		Paragraph: &fb2.Paragraph{ID: "second-title", Text: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "Subtitle"}}},
	})
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "s_1",
			Title: chapterTitle,
			Content: []fb2.FlowItem{{Kind: fb2.FlowSection, Section: &fb2.Section{
				ID: "s_2",
				Title: &fb2.Title{Items: []fb2.TitleItem{{Paragraph: &fb2.Paragraph{
					ID: "nested-title", Text: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "Nested Chapter"}},
				}}}},
				Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{
					Kind: fb2.InlineLink, Href: "#second-title", Children: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "back to subtitle"}},
				})},
			}}},
		}},
	}}
	cfg := testConfig()
	cfg.TOCPage.Placement = common.TOCPagePlacementBefore

	got, err := renderForTest(c, cfg)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "- [Chapter One. Subtitle](#s_1)")
	assertContains(t, got, "  - [Nested Chapter](#s_2)")
	assertContains(t, got, "<a id=\"s_1\"></a>\n<a id=\"first-title\"></a>\n## Chapter One")
	assertContains(t, got, "<a id=\"second-title\"></a>\n## Subtitle")
	assertContains(t, got, "<a id=\"s_2\"></a>\n<a id=\"nested-title\"></a>\n### Nested Chapter")
	assertContains(t, got, "[back to subtitle](#second-title)")
	if count := strings.Count(got, `<a id="nested-title"></a>`); count != 1 {
		t.Errorf("nested title rendered %d times, want 1", count)
	}
}

func TestRenderTXTReadableOutput(t *testing.T) {
	c := testContent(common.OutputFmtTxt)
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter One"),
			Content: []fb2.FlowItem{
				paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "A paragraph."}),
				{Kind: fb2.FlowTable, Table: &fb2.Table{Rows: []fb2.TableRow{
					{Cells: []fb2.TableCell{
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "Long"}}},
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "B"}}},
					}},
					{Cells: []fb2.TableCell{
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "1"}}},
						{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "2"}}},
					}},
				}}},
			},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "TEST BOOK")
	assertContains(t, got, "Chapter One\n-----------")
	assertContains(t, got, "A paragraph.")
	assertContains(t, got, "Long  B\n1     2")
}

func TestRenderMarkdownExternalImageWritesAsset(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Description.DocumentInfo.ID = "book-id"
	c.ImagesIndex = fb2.BookImages{"img-1": {MimeType: "image/png", Data: []byte("png-data"), Filename: "images/pic.png"}}
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:      "chapter-1",
			Title:   title("Chapter"),
			Content: []fb2.FlowItem{{Kind: fb2.FlowImage, Image: &fb2.Image{Href: "#img-1", Alt: "Picture"}}},
		}},
	}}
	cfg := testConfig()
	cfg.Markdown.Images = common.MarkdownImageModeExternal
	outPath := filepath.Join(t.TempDir(), "book.md")

	data, err := Render(c, cfg, outPath)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	got := strings.TrimSpace(string(data))

	assertContains(t, got, "![Picture](images-book-id/pic.png)")
	assetPath := filepath.Join(filepath.Dir(outPath), "images-book-id", "pic.png")
	asset, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatalf("read external image asset: %v", err)
	}
	if string(asset) != "png-data" {
		t.Fatalf("external image asset = %q, want png-data", string(asset))
	}
}

func TestGenerateMarkdownFootnoteAssetsUseOutputPath(t *testing.T) {
	for _, mode := range []common.FootnotesMode{
		common.FootnotesModeDefault, common.FootnotesModeFloat, common.FootnotesModeFloatRenumbered,
	} {
		for _, target := range []string{"staging path", "final path"} {
			t.Run(mode.String()+"/"+target, func(t *testing.T) {
				c := footnoteContent(common.OutputFmtMd, mode)
				c.Book.Description.DocumentInfo.ID = "book-id"
				c.ImagesIndex = fb2.BookImages{"note-image": {
					MimeType: "image/png", Data: []byte("note image bytes"), Filename: "images/note.png",
				}}
				note := &c.Book.Bodies[1].Sections[0]
				note.Content = append(note.Content, fb2.FlowItem{
					Kind: fb2.FlowImage, Image: &fb2.Image{Href: "#note-image", Alt: "Note illustration"},
				})
				cfg := testConfig()
				cfg.Markdown.Images = common.MarkdownImageModeExternal
				root := t.TempDir()
				staging := filepath.Join(root, "staging", "book.md.tmp")
				final, assetParent := "", filepath.Dir(staging)
				if target == "final path" {
					final = filepath.Join(root, "published", "book.md")
					assetParent = filepath.Dir(final)
				}
				if err := Generate(t.Context(), c, staging, final, cfg, zaptest.NewLogger(t)); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(staging)
				if err != nil {
					t.Fatal(err)
				}
				assertContains(t, string(data), "![Note illustration](images-book-id/note.png)")
				asset, err := os.ReadFile(filepath.Join(assetParent, "images-book-id", "note.png"))
				if err != nil || string(asset) != "note image bytes" {
					t.Fatalf("footnote asset was not preserved at the selected output path: %q, %v", asset, err)
				}
				if final != "" {
					if _, err := os.Stat(filepath.Join(filepath.Dir(staging), "images-book-id")); !os.IsNotExist(err) {
						t.Fatalf("external assets must not be placed beside the temporary output: %v", err)
					}
				}
			})
		}
	}
}

func TestRenderMarkdownEmbeddedImageUsesDataURI(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.ImagesIndex = fb2.BookImages{"img-1": {MimeType: "image/png", Data: []byte("png-data"), Filename: "images/pic.png"}}
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:      "chapter-1",
			Title:   title("Chapter"),
			Content: []fb2.FlowItem{{Kind: fb2.FlowImage, Image: &fb2.Image{Href: "#img-1", Alt: "Picture"}}},
		}},
	}}
	cfg := testConfig()
	cfg.Markdown.Images = common.MarkdownImageModeEmbedded

	got, err := renderForTest(c, cfg)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "![Picture](data:image/png;base64,cG5nLWRhdGE=)")
}

func TestRenderFootnotesDefaultRendersFootnoteBody(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeDefault)

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Text <a id=\"ref-note-1-1\"></a>[\\[note\\]](#note-1)")
	assertContains(t, got, "## Notes")
	assertContains(t, got, "### Note 1")
	assertContains(t, got, "<a id=\"note-1\"></a>\n### Note 1")
	assertContains(t, got, "Footnote text.")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-1-1)")
}

func TestRenderFootnotesFloatCollectsEndnotes(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Text <a id=\"ref-note-1-1\"></a>[\\[note\\]](#note-note-1)")
	assertContains(t, got, "## Notes")
	assertContains(t, got, "<a id=\"note-note-1\"></a>\n### 1. Note 1")
	assertContains(t, got, "Footnote text.")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-1-1)")
	if strings.Contains(got, "### Note 1") {
		t.Fatalf("float mode rendered footnote body and endnote:\n%s", got)
	}
}

func TestRenderFootnotesFloatBacklinksMultipleReferences(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.Book.Bodies[0].Sections[0].Content = []fb2.FlowItem{paragraphItem(
		fb2.InlineSegment{Kind: fb2.InlineText, Text: "First "},
		fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "1"},
		fb2.InlineSegment{Kind: fb2.InlineText, Text: " second "},
		fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "2"},
	)}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "<a id=\"ref-note-1-1\"></a>[\\[1\\]](#note-note-1)")
	assertContains(t, got, "<a id=\"ref-note-1-2\"></a>[\\[2\\]](#note-note-1)")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-1-1)\u00A0[\\[\\<\\]](#ref-note-1-2)")
}

func TestRenderMarkdownDefaultBacklinksIncludeBackwardFootnoteReferences(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeDefault)
	c.Book.Bodies[1].Sections = []fb2.Section{{
		ID:      "note-1",
		Title:   title("Note 1"),
		Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "First footnote."})},
	}, {
		ID:    "note-2",
		Title: title("Note 2"),
		Content: []fb2.FlowItem{paragraphItem(
			fb2.InlineSegment{Kind: fb2.InlineText, Text: "Second footnote refers to "},
			fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "1"},
		)},
	}}
	c.FootnotesIndex = fb2.FootnoteRefs{
		"note-1": {BodyIdx: 1, SectionIdx: 0, DisplayText: "1"},
		"note-2": {BodyIdx: 1, SectionIdx: 1, DisplayText: "2"},
	}
	c.Book.Bodies[0].Sections[0].Content = []fb2.FlowItem{paragraphItem(
		fb2.InlineSegment{Kind: fb2.InlineText, Text: "Text "},
		fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-2", Text: "2"},
	)}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Second footnote refers to <a id=\"ref-note-1-1\"></a>[\\[1\\]](#note-1)")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-1-1)")
}

func TestRenderMarkdownFootnoteBacklinksUseTemplateContext(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.BacklinkTemplate = `[{{ .SectionTitle }}/{{ .Format }}/{{ .RefNumber }}/{{ .Href }}/loc {{ .LocationNumber }}]`
	c.Book.Bodies[0].Sections[0].Title = title("Chapter One")
	outPath := filepath.Join(t.TempDir(), "book.md")

	data, err := Render(c, testConfig(), outPath)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	got := strings.TrimSpace(string(data))

	assertContains(t, got, "[\\[Chapter One/md/1/book.md#ref-note-1-1/loc 4\\]](book.md#ref-note-1-1)")
	if strings.Contains(got, "[\\[Chapter One/md/1/book.md#ref-note-1-1/loc 4\\]](#ref-note-1-1)") {
		t.Fatalf("backlink text and href do not correspond:\n%s", got)
	}
}

func TestRenderMarkdownFootnoteBacklinksPairTextWithTarget(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.BacklinkTemplate = `[{{ .SectionTitle }} -> {{ .Href }}]`
	c.Book.Bodies[0].Sections = []fb2.Section{
		{
			ID:    "chapter-one",
			Title: title("Chapter One"),
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "One "},
				fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "1"},
			)},
		},
		{
			ID:    "chapter-two",
			Title: title("Chapter Two"),
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "Two "},
				fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "2"},
			)},
		},
	}
	outPath := filepath.Join(t.TempDir(), "book.md")

	data, err := Render(c, testConfig(), outPath)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	got := strings.TrimSpace(string(data))

	assertContains(t, got, "[\\[Chapter One -\\> book.md#ref-note-1-1\\]](book.md#ref-note-1-1)")
	assertContains(t, got, "[\\[Chapter Two -\\> book.md#ref-note-1-2\\]](book.md#ref-note-1-2)")
	if strings.Contains(got, "[\\[Chapter One -\\> book.md#ref-note-1-1\\]](book.md#ref-note-1-2)") ||
		strings.Contains(got, "[\\[Chapter Two -\\> book.md#ref-note-1-2\\]](book.md#ref-note-1-1)") {
		t.Fatalf("backlink occurrence text and target are mismatched:\n%s", got)
	}
}

func TestRenderMarkdownFootnoteReferencePreservesInlineImage(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.ImagesIndex = fb2.BookImages{"note-label": {MimeType: "image/png", Data: []byte("png-data"), Filename: "label.png"}}
	c.Book.Bodies[0].Sections[0].Content = []fb2.FlowItem{paragraphItem(
		fb2.InlineSegment{Kind: fb2.InlineText, Text: "А вот эта inline-"},
		fb2.InlineSegment{
			Kind: fb2.InlineLink,
			Href: "#note-1",
			Children: []fb2.InlineSegment{{
				Kind:  fb2.InlineImageSegment,
				Image: &fb2.InlineImage{Href: "#note-label", Alt: "[1.10]"},
			}},
		},
		fb2.InlineSegment{Kind: fb2.InlineText, Text: " вдобавок"},
	)}
	c.Book.Description.DocumentInfo.ID = "book-id"
	c.BacklinkTemplate = `[<]`
	c.FootnotesIndex["note-1"] = fb2.FootnoteRef{BodyIdx: 1, SectionIdx: 0, DisplayText: "1.10"}
	c.FootnotesMode = common.FootnotesModeFloatRenumbered
	c.Book.Bodies[1].Sections[0].Title = title("1.10")
	c.Book.Bodies[1].Sections[0].Content = []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Footnote text."})}
	cfg := testConfig()
	cfg.Markdown.Images = common.MarkdownImageModeEmbedded

	got, err := renderForTest(c, cfg)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "А вот эта inline-<a id=\"ref-note-1-1\"></a>[![\\[1.10\\]](data:image/png;base64,cG5nLWRhdGE=)](#note-note-1) вдобавок")
	if strings.Contains(got, "inline-<a id=\"ref-note-1-1\"></a>[\\[1.10\\]](#note-note-1)") {
		t.Fatalf("inline image footnote label was flattened to text:\n%s", got)
	}
}

func TestRenderFootnotesFloatDoesNotDoubleWrapBracketedLabels(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.Book.Bodies[0].Sections[0].Content = []fb2.FlowItem{paragraphItem(
		fb2.InlineSegment{Kind: fb2.InlineText, Text: "Text "},
		fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "[1]"},
	)}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Text <a id=\"ref-note-1-1\"></a>[\\[1\\]](#note-note-1)")
	if strings.Contains(got, "[\\[1\\]]]") || strings.Contains(got, "[\\[1\\]] ") {
		t.Fatalf("bracketed footnote label was wrapped twice:\n%s", got)
	}
}

func TestRenderFootnotesFloatPreservesMarkdownTable(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloat)
	c.Book.Bodies[1].Sections[0].Content = append(c.Book.Bodies[1].Sections[0].Content, fb2.FlowItem{
		Kind: fb2.FlowTable,
		Table: &fb2.Table{Rows: []fb2.TableRow{
			{Cells: []fb2.TableCell{
				{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "A"}}},
				{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "B"}}},
			}},
			{Cells: []fb2.TableCell{
				{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "1"}}},
				{Content: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: "2"}}},
			}},
		}},
	})

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "<a id=\"note-note-1\"></a>\n### 1. Note 1")
	assertContains(t, got, "Footnote text.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |")
}

func TestRenderMarkdownFloatKeepsEmptyFootnoteAnchors(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloatRenumbered)
	c.FootnotesIndex = fb2.FootnoteRefs{
		"note-19": {BodyIdx: 1, SectionIdx: 0, DisplayText: "1.19"},
		"note-20": {BodyIdx: 1, SectionIdx: 1, DisplayText: "1.20"},
	}
	c.Book.Bodies[0].Sections[0].Content = []fb2.FlowItem{
		paragraphItem(
			fb2.InlineSegment{Kind: fb2.InlineText, Text: "Тестовый текст 2 с пустым озаглавленным примечанием."},
			fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-19", Text: "1.19"},
		),
		paragraphItem(
			fb2.InlineSegment{Kind: fb2.InlineText, Text: "Тестовый текст 3 с полностью пустым примечанием."},
			fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-20", Text: "1.20"},
		),
	}
	c.Book.Bodies[1].Sections = []fb2.Section{
		{ID: "note-19", Title: title("1.19")},
		{ID: "note-20"},
	}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Тестовый текст 2 с пустым озаглавленным примечанием.<a id=\"ref-note-19-1\"></a>[\\[1.19\\]](#note-note-19)")
	assertContains(t, got, "Тестовый текст 3 с полностью пустым примечанием.<a id=\"ref-note-20-1\"></a>[\\[1.20\\]](#note-note-20)")
	assertContains(t, got, "<a id=\"note-note-19\"></a>\n### 1. 1.19")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-19-1)")
	assertContains(t, got, "<a id=\"note-note-20\"></a>\n### 2. 1.20")
	assertContains(t, got, "[\\[\\<\\]](#ref-note-20-1)")
}

func TestRenderFootnotesFloatRenumberedUsesDisplayText(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloatRenumbered)
	c.FootnotesIndex["note-1"] = fb2.FootnoteRef{BodyIdx: 1, SectionIdx: 0, DisplayText: "7"}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Text <a id=\"ref-note-1-1\"></a>[\\[7\\]](#note-note-1)")
	assertContains(t, got, "<a id=\"note-note-1\"></a>\n### 1. 7")
	if strings.Contains(got, "Text [note]") || strings.Contains(got, "### 1. Note 1") {
		t.Fatalf("floatRenumbered did not prefer DisplayText:\n%s", got)
	}
}

func TestRenderFootnotesFloatIncludesNestedReferencedNotes(t *testing.T) {
	c := footnoteContent(common.OutputFmtMd, common.FootnotesModeFloatRenumbered)
	c.FootnotesIndex["note-1"] = fb2.FootnoteRef{BodyIdx: 1, SectionIdx: 0, DisplayText: "1.1"}
	c.FootnotesIndex["note-2"] = fb2.FootnoteRef{BodyIdx: 1, SectionIdx: 1, DisplayText: "1.2"}
	c.Book.Bodies[1].Sections = append(c.Book.Bodies[1].Sections, fb2.Section{
		ID:      "note-2",
		Title:   title("1.2"),
		Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Nested note."})},
	})
	c.Book.Bodies[1].Sections[0].Content = []fb2.FlowItem{paragraphItem(
		fb2.InlineSegment{Kind: fb2.InlineText, Text: "First note references "},
		fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-2", Text: "old"},
	)}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Text <a id=\"ref-note-1-1\"></a>[\\[1.1\\]](#note-note-1)")
	assertContains(t, got, "First note references <a id=\"ref-note-2-1\"></a>[\\[1.2\\]](#note-note-2)")
	assertContains(t, got, "<a id=\"note-note-2\"></a>\n### 2. 1.2")
	assertContains(t, got, "Nested note.")
}

func TestRenderMarkdownDoesNotTurnTextAuthorIntoList(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter"),
			Epigraphs: []fb2.Epigraph{{
				Flow: fb2.Flow{Items: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Quote"})}},
				TextAuthors: []fb2.Paragraph{{Text: []fb2.InlineSegment{
					{Kind: fb2.InlineText, Text: "Author"},
					{Kind: fb2.InlineSup, Text: "1"},
				}}},
			}},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "> Quote")
	assertContains(t, got, "> \\- Author<sup>1</sup>")
}

func TestRenderMarkdownCodeDoesNotLeakNestedFormatting(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter"),
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "Element "},
				fb2.InlineSegment{Kind: fb2.InlineCode, Children: []fb2.InlineSegment{{Kind: fb2.InlineStrong, Text: "<code>"}}},
				fb2.InlineSegment{Kind: fb2.InlineText, Text: " is code."},
			)},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "Element `<code>` is code.")
	if strings.Contains(got, "*\\<code\\>*") || strings.Contains(got, "**") {
		t.Fatalf("code leaked nested Markdown formatting:\n%s", got)
	}
}

func TestRenderMarkdownCodeParagraphUsesFence(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter"),
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineCode, Text: "line 1\n    line 2\nline 3"},
			)},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "```\nline 1\n    line 2\nline 3\n```")
}

func TestRenderMarkdownInlineMarkersIgnoreSurroundingWhitespace(t *testing.T) {
	c := testContent(common.OutputFmtMd)
	c.Book.Bodies = []fb2.Body{{
		Kind: fb2.BodyMain,
		Sections: []fb2.Section{{
			ID: "chapter-1",
			Title: &fb2.Title{Items: []fb2.TitleItem{{Paragraph: &fb2.Paragraph{Text: []fb2.InlineSegment{
				{Kind: fb2.InlineEmphasis, Text: " Подстрочник в заголовке. "},
			}}}}},
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "Before"},
				fb2.InlineSegment{Kind: fb2.InlineStrong, Text: " strong "},
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "after"},
			)},
		}},
	}}

	got, err := renderForTest(c, testConfig())
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertContains(t, got, "## *Подстрочник в заголовке.*")
	assertContains(t, got, "Before **strong** after")
	if strings.Contains(got, "* Подстрочник") || strings.Contains(got, "strong **") {
		t.Fatalf("Markdown markers include surrounding whitespace:\n%s", got)
	}
}

func testContent(format common.OutputFmt) *content.Content {
	return &content.Content{
		SrcName:      "test.fb2",
		OutputFormat: format,
		Book: &fb2.FictionBook{Description: fb2.Description{TitleInfo: fb2.TitleInfo{
			BookTitle: fb2.TextField{Value: "Test Book"},
			Lang:      language.English,
		}}},
		ImagesIndex: fb2.BookImages{},
	}
}

func footnoteContent(format common.OutputFmt, mode common.FootnotesMode) *content.Content {
	c := testContent(format)
	c.BacklinkTemplate = "[<]"
	c.FootnotesMode = mode
	c.FootnotesIndex = fb2.FootnoteRefs{"note-1": {BodyIdx: 1, SectionIdx: 0, DisplayText: "Note 1"}}
	c.Book.Bodies = []fb2.Body{
		{Kind: fb2.BodyMain, Sections: []fb2.Section{{
			ID:    "chapter-1",
			Title: title("Chapter"),
			Content: []fb2.FlowItem{paragraphItem(
				fb2.InlineSegment{Kind: fb2.InlineText, Text: "Text "},
				fb2.InlineSegment{Kind: fb2.InlineLink, Href: "#note-1", Text: "note"},
			)},
		}}},
		{Name: "notes", Kind: fb2.BodyFootnotes, Title: title("Notes"), Sections: []fb2.Section{{
			ID:      "note-1",
			Title:   title("Note 1"),
			Content: []fb2.FlowItem{paragraphItem(fb2.InlineSegment{Kind: fb2.InlineText, Text: "Footnote text."})},
		}}},
	}
	return c
}

func testConfig() *config.DocumentConfig {
	return &config.DocumentConfig{}
}

func renderForTest(c *content.Content, cfg *config.DocumentConfig) (string, error) {
	data, err := Render(c, cfg, "")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func title(text string) *fb2.Title {
	return &fb2.Title{Items: []fb2.TitleItem{{Paragraph: &fb2.Paragraph{Text: []fb2.InlineSegment{{Kind: fb2.InlineText, Text: text}}}}}}
}

func paragraphItem(segments ...fb2.InlineSegment) fb2.FlowItem {
	return fb2.FlowItem{Kind: fb2.FlowParagraph, Paragraph: &fb2.Paragraph{Text: segments}}
}

func assertContains(t *testing.T, got string, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("output does not contain %q:\n%s", want, got)
	}
}
