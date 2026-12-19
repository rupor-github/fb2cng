package fb2

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest"
	"go.uber.org/zap/zaptest/observer"
)

func TestBuildFictionBookFromSample(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	path := filepath.Clean(sampleFB2)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("sample file missing: %v", err)
	}

	doc := loadSampleDocument(t)
	book, err := ParseBookXML(doc, []string{"notes", "footnotes"}, log)
	if err != nil {
		t.Fatalf("BuildFictionBook failed: %v", err)
	}

	if len(book.Description.TitleInfo.Authors) != 3 {
		t.Fatalf("expected 3 authors, got %d", len(book.Description.TitleInfo.Authors))
	}
	if book.Description.TitleInfo.Lang.String() != "ru" {
		t.Fatalf("expected title-info lang ru, got %q", book.Description.TitleInfo.Lang)
	}
	if book.Description.TitleInfo.BookTitle.Value == "" {
		t.Fatalf("expected non-empty book title")
	}
	if len(book.Bodies) == 0 {
		t.Fatalf("expected at least one body")
	}
	if len(book.Binaries) == 0 {
		t.Fatalf("expected binary attachments")
	}
	if len(book.Binaries[0].Data) == 0 {
		t.Fatalf("expected decoded binary data")
	}
}

func mustElement(t *testing.T, xml string) *etree.Element {
	t.Helper()

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("read xml: %v", err)
	}
	if doc.Root() == nil {
		t.Fatalf("xml has no root element")
	}
	return doc.Root()
}

func TestParseBodySectionFallback(t *testing.T) {
	for _, tt := range []struct {
		name       string
		content    string
		paragraphs []string
		warning    string
	}{
		{
			name:       "direct paragraphs",
			content:    `<p>First <emphasis>paragraph</emphasis></p><p>Second paragraph</p>`,
			paragraphs: []string{"First paragraph", "Second paragraph"},
			warning:    "FB2 body has no sections; wrapped direct paragraphs in an untitled section",
		},
		{
			name:       "explicit section",
			content:    `<p>Unexpected</p><section><p>Section paragraph</p></section>`,
			paragraphs: []string{"Section paragraph"},
			warning:    "Unexpected tag in body, ignoring",
		},
		{name: "title only"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			core, logs := observer.New(zap.WarnLevel)
			el := mustElement(t, `<body><title><p>Book title</p></title>`+tt.content+`</body>`)
			body, err := parseBody(el, zap.New(core))
			if err != nil {
				t.Fatalf("parseBody: %v", err)
			}
			if got := body.AsTitleText(""); got != "Book title" {
				t.Errorf("body title = %q, want %q", got, "Book title")
			}
			if tt.warning == "" {
				if logs.Len() != 0 {
					t.Errorf("unexpected warnings: %v", logs.All())
				}
			} else if logs.Len() != 1 || logs.FilterMessage(tt.warning).Len() != 1 {
				t.Errorf("warnings = %v, want one %q", logs.All(), tt.warning)
			}
			if len(tt.paragraphs) == 0 {
				if len(body.Sections) != 0 {
					t.Errorf("got %d sections, want none", len(body.Sections))
				}
				return
			}
			if len(body.Sections) != 1 || body.Sections[0].Title != nil {
				t.Fatalf("expected one untitled section, got %+v", body.Sections)
			}
			items := body.Sections[0].Content
			if len(items) != len(tt.paragraphs) {
				t.Fatalf("got %d flow items, want %d", len(items), len(tt.paragraphs))
			}
			for i, want := range tt.paragraphs {
				if items[i].Kind != FlowParagraph || items[i].Paragraph == nil {
					t.Fatalf("flow item %d is not a paragraph", i)
				}
				if got := items[i].Paragraph.AsPlainText(); got != want {
					t.Errorf("paragraph %d = %q, want %q", i, got, want)
				}
			}
		})
	}
}

func TestParsePublishInfo(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	el := mustElement(t, `<publish-info>
		<book-name xml:lang="en">Test Title</book-name>
		<publisher>Pub</publisher>
		<city>City</city>
		<year>2023</year>
		<isbn>978-1234567890</isbn>
		<sequence name="Saga" number="2" xml:lang="ru" />
	</publish-info>`)

	info, err := parsePublishInfo(el, log)
	if err != nil {
		t.Fatalf("parsePublishInfo: %v", err)
	}
	if got := info.BookName.Value; got != "Test Title" {
		t.Fatalf("book name value mismatch: %q", got)
	}
	if got := info.Publisher.Value; got != "Pub" {
		t.Fatalf("publisher mismatch: %q", got)
	}
	if got := info.City.Value; got != "City" {
		t.Fatalf("city mismatch: %q", got)
	}
	if info.Year != "2023" {
		t.Fatalf("year mismatch: %q", info.Year)
	}
	if got := info.ISBN.Value; got != "978-1234567890" {
		t.Fatalf("isbn mismatch: %q", got)
	}
	if len(info.Sequences) != 1 {
		t.Fatalf("expected one sequence, got %d", len(info.Sequences))
	}
	seq := info.Sequences[0]
	if seq.Name != "Saga" || seq.Number == nil || *seq.Number != 2 {
		t.Fatalf("unexpected sequence: %+v", seq)
	}
}

func TestParseCustomInfo(t *testing.T) {
	el := mustElement(t, `<custom-info info-type="foo" xml:lang="es"> Valor </custom-info>`)

	custom := parseCustomInfo(el)
	if custom.Type != "foo" {
		t.Fatalf("expected type foo, got %q", custom.Type)
	}
	if custom.Value.Value != "Valor" {
		t.Fatalf("expected value 'Valor', got %q", custom.Value.Value)
	}
	if custom.Value.Lang != "es" {
		t.Fatalf("expected lang es, got %q", custom.Value.Lang)
	}
}

func TestParseOutputInstruction(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	el := mustElement(t, `<output mode="paid" include-all="allow" currency="USD" price="1.99" xmlns:xlink="http://www.w3.org/1999/xlink">
		<part xlink:href="#body" include="require" />
		<output-document-class name="web" create="allow" price="2.50">
			<part xlink:href="#ann" include="allow" />
		</output-document-class>
	</output>`)

	instruction, err := parseOutputInstruction(el, log)
	if err != nil {
		t.Fatalf("parseOutputInstruction: %v", err)
	}
	if instruction.Mode != ShareModePaid {
		t.Fatalf("mode mismatch: %v", instruction.Mode)
	}
	if instruction.IncludeAll != ShareAllow {
		t.Fatalf("include-all mismatch: %v", instruction.IncludeAll)
	}
	if instruction.Currency != "USD" {
		t.Fatalf("currency mismatch: %q", instruction.Currency)
	}
	if instruction.Price == nil || *instruction.Price != 1.99 {
		t.Fatalf("price mismatch: %v", instruction.Price)
	}
	if len(instruction.Parts) != 1 {
		t.Fatalf("expected one part, got %d", len(instruction.Parts))
	}
	part := instruction.Parts[0]
	if part.Href != "#body" || part.Include != ShareRequire {
		t.Fatalf("part mismatch: %+v", part)
	}
	if len(instruction.Documents) != 1 {
		t.Fatalf("expected one document, got %d", len(instruction.Documents))
	}
	doc := instruction.Documents[0]
	if doc.Name != "web" {
		t.Fatalf("document name mismatch: %q", doc.Name)
	}
	if doc.Create == nil || *doc.Create != ShareAllow {
		t.Fatalf("document create mismatch: %v", doc.Create)
	}
	if doc.Price == nil || *doc.Price != 2.50 {
		t.Fatalf("document price mismatch: %v", doc.Price)
	}
	if len(doc.Parts) != 1 || doc.Parts[0].Href != "#ann" {
		t.Fatalf("document parts mismatch: %+v", doc.Parts)
	}
}

func TestParseOutputInstructionInvalidMode(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	el := mustElement(t, `<output mode="other" include-all="allow" />`)
	if _, err := parseOutputInstruction(el, log); err == nil {
		t.Fatalf("expected error for invalid mode")
	}
}

func TestParsePartInstructionErrors(t *testing.T) {
	el := mustElement(t, `<part include="allow" />`)
	if _, err := parsePartInstruction(el); err == nil {
		t.Fatalf("expected missing href error")
	}
}

func TestParseOutputDocumentErrors(t *testing.T) {
	el := mustElement(t, `<output-document-class></output-document-class>`)
	if _, err := parseOutputDocument(el); err == nil {
		t.Fatalf("expected missing name error")
	}
}

func TestParseShareMode(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    ShareMode
		wantErr bool
	}{
		{"free", "free", ShareModeFree, false},
		{"paid", "paid", ShareModePaid, false},
		{"invalid", "gift", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseShareMode(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("expected %v, got %v", tt.want, got)
			}
		})
	}
}

func TestParseShareDirective(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    ShareDirective
		wantErr bool
	}{
		{"require", "require", ShareRequire, false},
		{"allow", "allow", ShareAllow, false},
		{"deny", "deny", ShareDeny, false},
		{"invalid", "maybe", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseShareDirective(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("expected %v, got %v", tt.want, got)
			}
		})
	}
}

func TestParseStylesheet(t *testing.T) {
	el := mustElement(t, `<stylesheet type="text/css">
		body { margin: 0; }
		p { color: black; }
	</stylesheet>`)

	sheet := parseStylesheet(el)
	if sheet.Type != "text/css" {
		t.Fatalf("expected type text/css, got %q", sheet.Type)
	}
	if sheet.Data == "" {
		t.Fatalf("expected non-empty stylesheet data")
	}
	if !containsSubstring(sheet.Data, "body") {
		t.Fatalf("expected stylesheet to contain 'body'")
	}
}

func TestParseDescriptionFull(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	el := mustElement(t, `<description xmlns:xlink="http://www.w3.org/1999/xlink">
		<title-info>
			<genre>sf</genre>
			<author>
				<first-name>John</first-name>
				<last-name>Doe</last-name>
			</author>
			<book-title>Test Book</book-title>
			<lang>en</lang>
		</title-info>
		<src-title-info>
			<genre>fantasy</genre>
			<author>
				<first-name>Jane</first-name>
				<last-name>Smith</last-name>
			</author>
			<book-title>Original Title</book-title>
			<lang>ru</lang>
		</src-title-info>
		<document-info>
			<author>
				<first-name>Editor</first-name>
				<last-name>Name</last-name>
			</author>
			<date>2023-01-01</date>
			<id>doc123</id>
		</document-info>
		<publish-info>
			<book-name>Published Name</book-name>
			<year>2023</year>
		</publish-info>
		<custom-info info-type="test">Custom Value</custom-info>
		<output mode="free" include-all="allow">
			<part xlink:href="#body" include="require" />
		</output>
	</description>`)

	desc, err := parseDescription(el, log)
	if err != nil {
		t.Fatalf("parseDescription: %v", err)
	}

	if desc.TitleInfo.BookTitle.Value != "Test Book" {
		t.Fatalf("title-info book title mismatch")
	}
	if desc.SrcTitleInfo == nil {
		t.Fatalf("expected src-title-info")
	}
	if desc.SrcTitleInfo.BookTitle.Value != "Original Title" {
		t.Fatalf("src-title-info book title mismatch")
	}
	if desc.DocumentInfo.ID != "doc123" {
		t.Fatalf("document-info id mismatch")
	}
	if desc.PublishInfo == nil || desc.PublishInfo.Year != "2023" {
		t.Fatalf("publish-info mismatch")
	}
	if len(desc.CustomInfo) != 1 || desc.CustomInfo[0].Type != "test" {
		t.Fatalf("custom-info mismatch")
	}
	if len(desc.Output) != 1 || desc.Output[0].Mode != ShareModeFree {
		t.Fatalf("output mismatch")
	}
}

func TestParseDescriptionWithOutputError(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	el := mustElement(t, `<description>
		<title-info>
			<genre>sf</genre>
			<author><first-name>T</first-name></author>
			<book-title>T</book-title>
			<lang>en</lang>
		</title-info>
		<document-info>
			<author><first-name>E</first-name></author>
			<date>2023</date>
			<id>1</id>
		</document-info>
		<output mode="invalid" include-all="allow" />
	</description>`)

	if _, err := parseDescription(el, log); err == nil {
		t.Fatalf("expected error for invalid output mode")
	}
}

func containsSubstring(s, substr string) bool {
	return len(s) > 0 && len(substr) > 0 && (s == substr || len(s) > len(substr) && findInString(s, substr))
}

func findInString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestImageParsing(t *testing.T) {
	log := zaptest.NewLogger(t, zaptest.WrapOptions(zap.AddCaller(), zap.AddCallerSkip(1)))
	doc := loadSampleDocument(t)

	book, err := ParseBookXML(doc, []string{"notes"}, log)
	if err != nil {
		t.Fatalf("failed to parse book: %v", err)
	}

	// Test that images with IDs in section content are parsed correctly
	t.Run("images in section content have IDs", func(t *testing.T) {
		ids := book.buildIDIndex()

		// Check that i_3 (and other images) are indexed
		expectedImages := []string{"i_1", "i_2", "i_3", "i_4", "i_5"}
		for _, imgID := range expectedImages {
			ref, exists := ids[imgID]
			if !exists {
				t.Errorf("image %s not found in ID index", imgID)
				continue
			}
			if ref.Type != "image" {
				t.Errorf("image %s has wrong type: %s", imgID, ref.Type)
			}
		}
	})

	// Test that images are in section.Content, not section.Image
	t.Run("images are flow items not section metadata", func(t *testing.T) {
		foundI3 := false
		for _, body := range book.Bodies {
			for _, section := range body.Sections {
				for _, item := range section.Content {
					if item.Kind == FlowImage && item.Image != nil && item.Image.ID == "i_3" {
						foundI3 = true
						if item.Image.Href != "#skb01.png" {
							t.Errorf("i_3 has wrong href: %s", item.Image.Href)
						}
						if item.Image.Alt != "Прозрачность 1" {
							t.Errorf("i_3 has wrong alt: %s", item.Image.Alt)
						}
					}
				}
			}
		}
		if !foundI3 {
			t.Error("image i_3 not found in section content")
		}
	})
}

func TestParagraphSpecialFlag(t *testing.T) {
	log := zaptest.NewLogger(t)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <title><p>Chapter Title</p></title>
    <section>
      <title><p>Section Title</p></title>
      <p>Regular paragraph.</p>
      <epigraph>
        <p>Epigraph text.</p>
        <text-author>Epigraph Author</text-author>
      </epigraph>
      <poem>
        <title><p>Poem Title</p></title>
        <stanza><v>Verse</v></stanza>
        <text-author>Poem Author</text-author>
      </poem>
      <cite>
        <p>Citation text.</p>
        <text-author>Citation Author</text-author>
      </cite>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("Failed to parse book: %v", err)
	}

	body := book.Bodies[0]

	// Test body title paragraph
	if body.Title == nil || len(body.Title.Items) == 0 {
		t.Fatal("Body title missing")
	}
	titlePara := body.Title.Items[0].Paragraph
	if titlePara == nil {
		t.Fatal("Body title paragraph missing")
	}
	if !titlePara.Special {
		t.Error("Body title paragraph should have Special=true")
	}

	section := body.Sections[0]

	// Test section title paragraph
	if section.Title == nil || len(section.Title.Items) == 0 {
		t.Fatal("Section title missing")
	}
	sectionTitlePara := section.Title.Items[0].Paragraph
	if sectionTitlePara == nil {
		t.Fatal("Section title paragraph missing")
	}
	if !sectionTitlePara.Special {
		t.Error("Section title paragraph should have Special=true")
	}

	// Test regular paragraph
	regularPara := section.Content[0].Paragraph
	if regularPara == nil {
		t.Fatal("Regular paragraph missing")
	}
	if regularPara.Special {
		t.Error("Regular paragraph should have Special=false")
	}

	// Test epigraph text-author
	epigraph := section.Epigraphs[0]
	if len(epigraph.TextAuthors) == 0 {
		t.Fatal("Epigraph text-author missing")
	}
	epigraphAuthor := epigraph.TextAuthors[0]
	if !epigraphAuthor.Special {
		t.Error("Epigraph text-author should have Special=true")
	}

	// Test epigraph regular paragraph
	epigraphPara := epigraph.Flow.Items[0].Paragraph
	if epigraphPara == nil {
		t.Fatal("Epigraph paragraph missing")
	}
	if epigraphPara.Special {
		t.Error("Epigraph paragraph should have Special=false")
	}

	// Find poem and test its components
	var poem *Poem
	for _, item := range section.Content {
		if item.Poem != nil {
			poem = item.Poem
			break
		}
	}
	if poem == nil {
		t.Fatal("Poem not found")
	}

	// Test poem title
	if poem.Title == nil || len(poem.Title.Items) == 0 {
		t.Fatal("Poem title missing")
	}
	poemTitlePara := poem.Title.Items[0].Paragraph
	if poemTitlePara == nil {
		t.Fatal("Poem title paragraph missing")
	}
	if !poemTitlePara.Special {
		t.Error("Poem title paragraph should have Special=true")
	}

	// Test poem text-author
	if len(poem.TextAuthors) == 0 {
		t.Fatal("Poem text-author missing")
	}
	poemAuthor := poem.TextAuthors[0]
	if !poemAuthor.Special {
		t.Error("Poem text-author should have Special=true")
	}

	// Find cite and test its text-author
	var cite *Cite
	for _, item := range section.Content {
		if item.Cite != nil {
			cite = item.Cite
			break
		}
	}
	if cite == nil {
		t.Fatal("Cite not found")
	}

	if len(cite.TextAuthors) == 0 {
		t.Fatal("Cite text-author missing")
	}
	citeAuthor := cite.TextAuthors[0]
	if !citeAuthor.Special {
		t.Error("Cite text-author should have Special=true")
	}

	// Test cite regular paragraph
	citePara := cite.Items[0].Paragraph
	if citePara == nil {
		t.Fatal("Cite paragraph missing")
	}
	if citePara.Special {
		t.Error("Cite paragraph should have Special=false")
	}
}

func TestParseParagraphWarnsOnInvalidNestedParagraph(t *testing.T) {
	var buf bytes.Buffer
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(zap.NewDevelopmentEncoderConfig()),
		zapcore.AddSync(&buf),
		zapcore.WarnLevel,
	)
	log := zap.New(core)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <section>
      <p><p>Recovered</p></p>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("ParseBookXML() error = %v", err)
	}

	if len(book.Bodies) != 1 || len(book.Bodies[0].Sections) != 1 || len(book.Bodies[0].Sections[0].Content) != 1 {
		t.Fatalf("unexpected parsed structure: %+v", book.Bodies)
	}

	para := book.Bodies[0].Sections[0].Content[0].Paragraph
	if para == nil {
		t.Fatal("expected paragraph")
	}
	if got := para.AsPlainText(); got != "Recovered" {
		t.Fatalf("paragraph text = %q, want %q", got, "Recovered")
	}

	output := buf.String()
	if !strings.Contains(output, `"M":"Malformed paragraph structure, recovering content"`) {
		t.Fatalf("expected warning for malformed paragraph, got: %s", output)
	}
	if !strings.Contains(output, `"container":"section"`) {
		t.Fatalf("warning output missing container field: %s", output)
	}
	if !strings.Contains(output, `"tag":"p"`) {
		t.Fatalf("warning output missing tag field: %s", output)
	}
}

func TestFlattenMalformedParagraphMultipleInnerParagraphs(t *testing.T) {
	var buf bytes.Buffer
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(zap.NewDevelopmentEncoderConfig()),
		zapcore.AddSync(&buf),
		zapcore.WarnLevel,
	)
	log := zap.New(core)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <section>
      <p><p>First</p><p>Second</p><p>Third</p></p>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("ParseBookXML() error = %v", err)
	}

	section := book.Bodies[0].Sections[0]
	if len(section.Content) != 3 {
		t.Fatalf("expected 3 paragraphs, got %d", len(section.Content))
	}

	expected := []string{"First", "Second", "Third"}
	for i, want := range expected {
		para := section.Content[i].Paragraph
		if para == nil {
			t.Fatalf("content[%d]: expected paragraph", i)
		}
		if got := para.AsPlainText(); got != want {
			t.Fatalf("content[%d] text = %q, want %q", i, got, want)
		}
	}
}

func TestFlattenMalformedParagraphMixedInlineAndBlock(t *testing.T) {
	var buf bytes.Buffer
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(zap.NewDevelopmentEncoderConfig()),
		zapcore.AddSync(&buf),
		zapcore.WarnLevel,
	)
	log := zap.New(core)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <section>
      <p>Inline text <strong>bold</strong> <p>Block paragraph</p> trailing</p>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("ParseBookXML() error = %v", err)
	}

	section := book.Bodies[0].Sections[0]
	if len(section.Content) != 3 {
		t.Fatalf("expected 3 items, got %d", len(section.Content))
	}

	// First: inline text before the block element
	para0 := section.Content[0].Paragraph
	if para0 == nil {
		t.Fatal("content[0]: expected paragraph")
	}
	text0 := para0.AsPlainText()
	if !strings.Contains(text0, "Inline text") || !strings.Contains(text0, "bold") {
		t.Fatalf("content[0] text = %q, want it to contain 'Inline text' and 'bold'", text0)
	}

	// Second: the block paragraph
	para1 := section.Content[1].Paragraph
	if para1 == nil {
		t.Fatal("content[1]: expected paragraph")
	}
	if got := para1.AsPlainText(); got != "Block paragraph" {
		t.Fatalf("content[1] text = %q, want %q", got, "Block paragraph")
	}

	// Third: trailing inline text
	para2 := section.Content[2].Paragraph
	if para2 == nil {
		t.Fatal("content[2]: expected paragraph")
	}
	if got := strings.TrimSpace(para2.AsPlainText()); got != "trailing" {
		t.Fatalf("content[2] text = %q, want %q", got, "trailing")
	}
}

func TestFlattenMalformedParagraphDeepNesting(t *testing.T) {
	log := zaptest.NewLogger(t)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <section>
      <p><p><p>Deep</p></p></p>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("ParseBookXML() error = %v", err)
	}

	section := book.Bodies[0].Sections[0]
	if len(section.Content) != 1 {
		t.Fatalf("expected 1 paragraph, got %d", len(section.Content))
	}

	para := section.Content[0].Paragraph
	if para == nil {
		t.Fatal("expected paragraph")
	}
	if got := para.AsPlainText(); got != "Deep" {
		t.Fatalf("paragraph text = %q, want %q", got, "Deep")
	}
}

func TestParseInlineWrappingBlockElements(t *testing.T) {
	// When a valid inline element like <strong> wraps block elements like <p>,
	// hasBlockChildren on the outer <p> returns false (since <strong> is inline).
	// The block <p> elements inside <strong> are handled by parseInlineSegments
	// which maps them to InlineText segments with children. This tests that the
	// parsed structure preserves all text content for the renderer.
	log := zaptest.NewLogger(t)

	xml := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>Test</first-name><last-name>Author</last-name></author>
      <book-title>Test</book-title>
    </title-info>
    <document-info>
      <author><first-name>Doc</first-name><last-name>Creator</last-name></author>
      <date>2024-01-01</date>
    </document-info>
  </description>
  <body>
    <section>
      <p><strong><p>text1</p><p>text2</p></strong></p>
    </section>
  </body>
</FictionBook>`

	doc := etree.NewDocument()
	if err := doc.ReadFromString(xml); err != nil {
		t.Fatalf("Failed to parse XML: %v", err)
	}

	book, err := ParseBookXML(doc, nil, log)
	if err != nil {
		t.Fatalf("ParseBookXML() error = %v", err)
	}

	section := book.Bodies[0].Sections[0]
	if len(section.Content) != 1 {
		t.Fatalf("expected 1 paragraph, got %d", len(section.Content))
	}

	para := section.Content[0].Paragraph
	if para == nil {
		t.Fatal("expected paragraph")
	}

	// The paragraph should contain a single InlineStrong segment
	if len(para.Text) != 1 || para.Text[0].Kind != InlineStrong {
		t.Fatalf("expected single InlineStrong segment, got %+v", para.Text)
	}

	// The InlineStrong should have two InlineText children (from the two inner <p>)
	strong := para.Text[0]
	if len(strong.Children) != 2 {
		t.Fatalf("expected 2 children in strong, got %d", len(strong.Children))
	}
	for i, child := range strong.Children {
		if child.Kind != InlineText {
			t.Fatalf("child[%d] kind = %v, want InlineText", i, child.Kind)
		}
	}

	// Verify that all text is recoverable via AsPlainText
	got := para.AsPlainText()
	if !strings.Contains(got, "text1") || !strings.Contains(got, "text2") {
		t.Fatalf("paragraph plain text = %q, want it to contain both 'text1' and 'text2'", got)
	}
}

func TestParseTableCellDoesNotWarnOnValidInlineMarkup(t *testing.T) {
	var buf bytes.Buffer
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(zap.NewDevelopmentEncoderConfig()),
		zapcore.AddSync(&buf),
		zapcore.WarnLevel,
	)
	log := zap.New(core)

	el := mustElement(t, `<td><strong>Hello</strong> <emphasis>world</emphasis></td>`)
	if _, err := parseTableCell(el, log); err != nil {
		t.Fatalf("parseTableCell() error = %v", err)
	}

	if strings.Contains(buf.String(), "Invalid inline structure") {
		t.Fatalf("unexpected warning output: %s", buf.String())
	}
}
