package fb2

import (
	"strings"
	"testing"

	"golang.org/x/text/language"

	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
)

func setupTestBook(t *testing.T, book *FictionBook) *FictionBook {
	t.Helper()
	if book == nil {
		book = &FictionBook{
			Description: Description{
				TitleInfo: TitleInfo{
					BookTitle: TextField{Value: "Test Book"},
					Lang:      language.MustParse("en"),
				},
				DocumentInfo: DocumentInfo{
					ID: "test-id",
				},
			},
		}
	}
	return book
}

func TestExpandTemplate_SimpleText(t *testing.T) {
	book := setupTestBook(t, nil)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "simple-text", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplateSimple() error = %v", err)
	}
	if result != "simple-text" {
		t.Errorf("ExpandTemplateSimple() = %q, want %q", result, "simple-text")
	}
}

func TestExpandTemplate_Title(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "My Great Book"},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .Title }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "My Great Book" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "My Great Book")
	}
}

func TestExpandTemplate_Authors(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Authors: []Author{
					{FirstName: "John", LastName: "Doe"},
					{FirstName: "Jane", LastName: "Smith"},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		"{{ (index .Authors 0).LastName }}",
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "Doe" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "Doe")
	}
}

func TestExpandTemplate_Series(t *testing.T) {
	num := 5
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Sequences: []Sequence{
					{Name: "Fantasy Series", Number: &num},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		"{{ (index .Series 0).Name }}",
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "Fantasy Series" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "Fantasy Series")
	}
}

func TestExpandTemplate_SeriesNumber(t *testing.T) {
	num := 5
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Sequences: []Sequence{
					{Name: "Fantasy Series", Number: &num},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		"{{ (index .Series 0).Number }}",
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "5" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "5")
	}
}

func TestExpandTemplate_SeriesParent(t *testing.T) {
	num := 5
	childNum := 2
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Sequences: []Sequence{
					{
						Name:   "Fantasy Series",
						Number: &num,
						Children: []Sequence{
							{Name: "Subseries", Number: &childNum},
						},
					},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		`{{ range .Series }}{{ .Name }}={{ .Parent }};{{ end }}`,
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "Fantasy Series=-1;Subseries=0;" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "Fantasy Series=-1;Subseries=0;")
	}
}

func TestExpandTemplate_DefaultTitleTemplateNestedSeries(t *testing.T) {
	cfg, err := config.LoadConfiguration("")
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}

	num := 5
	childNum := 2
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Sequences: []Sequence{
					{
						Name:   "Fantasy Series",
						Number: &num,
						Children: []Sequence{
							{Name: "Subseries", Number: &childNum},
						},
					},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.MetaTitleTemplateFieldName,
		cfg.Document.Metainformation.TitleTemplate,
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "(FS/S - 02) Book" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "(FS/S - 02) Book")
	}
}

func TestExpandTemplate_DefaultTitleTemplateFlatSeries(t *testing.T) {
	cfg, err := config.LoadConfiguration("")
	if err != nil {
		t.Fatalf("LoadConfiguration() error = %v", err)
	}

	num1 := 5
	num2 := 2
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Sequences: []Sequence{
					{Name: "Fantasy Series", Number: &num1},
					{Name: "Subseries", Number: &num2},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.MetaTitleTemplateFieldName,
		cfg.Document.Metainformation.TitleTemplate,
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "(FS/S - 02) Book" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "(FS/S - 02) Book")
	}
}

func TestExpandTemplate_Language(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Lang:      language.MustParse("ru"),
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .Language }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "ru" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "ru")
	}
}

func TestExpandTemplate_Format(t *testing.T) {
	book := setupTestBook(t, nil)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .Format }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "epub3" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "epub3")
	}
}

func TestExpandTemplate_SourceFile(t *testing.T) {
	book := setupTestBook(t, nil)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .SourceFile }}", "path/to/mybook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "mybook" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "mybook")
	}
}

func TestExpandTemplate_BookID(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
			},
			DocumentInfo: DocumentInfo{
				ID: "unique-book-id-123",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .BookID }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "unique-book-id-123" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "unique-book-id-123")
	}
}

func TestExpandTemplate_Genres(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Genres: []GenreRef{
					{Value: "sci_fi"},
					{Value: "adventure"},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ index .Genres 0 }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "sci_fi" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "sci_fi")
	}
}

func TestExpandTemplate_ComplexTemplate(t *testing.T) {
	num := 3
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "The Great Book"},
				Authors: []Author{
					{FirstName: "John", LastName: "Doe"},
				},
				Sequences: []Sequence{
					{Name: "Epic Series", Number: &num},
				},
				Lang: language.MustParse("en"),
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	template := "{{ (index .Authors 0).LastName }}/{{ (index .Series 0).Name }}/{{ printf \"%02d\" (index .Series 0).Number }} - {{ .Title }}"
	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, template, "source.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}

	expected := "Doe/Epic Series/03 - The Great Book"
	if result != expected {
		t.Errorf("ExpandTemplate() = %q, want %q", result, expected)
	}
}

func TestExpandTemplate_SprigFunctions(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "test book"},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .Title | title }}", "testbook.fb2", common.OutputFmtEpub3)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "Test Book" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "Test Book")
	}
}

func TestExpandTemplate_InvalidTemplate(t *testing.T) {
	book := setupTestBook(t, nil)

	_, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .Title", "testbook.fb2", common.OutputFmtEpub3)
	if err == nil {
		t.Error("ExpandTemplate() expected error for invalid template, got nil")
	}
}

func TestExpandTemplate_InvalidField(t *testing.T) {
	book := setupTestBook(t, nil)

	_, err := book.ExpandTemplateMetainfo(config.OutputNameTemplateFieldName, "{{ .NonExistentField }}", "testbook.fb2", common.OutputFmtEpub3)
	if err == nil {
		t.Error("ExpandTemplate() expected error for invalid field, got nil")
	}
}

func TestBuildSequences(t *testing.T) {
	num1 := 5
	num2 := 10
	numChild := 2
	numGrandchild := 1
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				Sequences: []Sequence{
					{Name: "Series One", Number: &num1},
					{
						Name:   "Series Two",
						Number: &num2,
						Children: []Sequence{
							{
								Name:   "Subseries Two",
								Number: &numChild,
								Children: []Sequence{
									{Name: "Cycle Two", Number: &numGrandchild},
								},
							},
						},
					},
					{Name: ""}, // Should be skipped
					{Name: "Series Three", Number: nil},
				},
			},
		},
	}

	result := book.buildSequences()

	if len(result) != 5 {
		t.Fatalf("buildSequences() length = %d, want 5", len(result))
	}

	if result[0].Name != "Series One" || result[0].Number != 5 || result[0].Parent != -1 {
		t.Errorf("buildSequences()[0] = %+v, want {Name:Series One, Number:5, Parent:-1}", result[0])
	}

	if result[1].Name != "Series Two" || result[1].Number != 10 || result[1].Parent != -1 {
		t.Errorf("buildSequences()[1] = %+v, want {Name:Series Two, Number:10, Parent:-1}", result[1])
	}

	if result[2].Name != "Subseries Two" || result[2].Number != 2 || result[2].Parent != 1 {
		t.Errorf("buildSequences()[2] = %+v, want {Name:Subseries Two, Number:2, Parent:1}", result[2])
	}

	if result[3].Name != "Cycle Two" || result[3].Number != 1 || result[3].Parent != 2 {
		t.Errorf("buildSequences()[3] = %+v, want {Name:Cycle Two, Number:1, Parent:2}", result[3])
	}

	if result[4].Name != "Series Three" || result[4].Number != 0 || result[4].Parent != -1 {
		t.Errorf("buildSequences()[4] = %+v, want {Name:Series Three, Number:0, Parent:-1}", result[4])
	}
}

func TestBuildDate(t *testing.T) {
	tests := []struct {
		name     string
		date     *Date
		expected string
	}{
		{"nil date", nil, ""},
		{"display only", &Date{Display: "circa 2020"}, "circa 2020"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			book := &FictionBook{
				Description: Description{
					TitleInfo: TitleInfo{
						Date: tt.date,
					},
				},
			}
			result := book.buildDate()
			if result != tt.expected {
				t.Errorf("buildDate() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestBuildGenres(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				Genres: []GenreRef{
					{Value: "sci_fi"},
					{Value: "adventure"},
					{Value: "fantasy"},
				},
			},
		},
	}

	result := book.buildGenres()

	if len(result) != 3 {
		t.Errorf("buildGenres() length = %d, want 3", len(result))
	}

	if result[0] != "sci_fi" || result[1] != "adventure" || result[2] != "fantasy" {
		t.Errorf("buildGenres() = %v, want [sci_fi adventure fantasy]", result)
	}
}

func TestBuildAuthors(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				Authors: []Author{
					{FirstName: "John", MiddleName: "Q", LastName: "Doe"},
					{FirstName: "Jane", LastName: "Smith"},
					{Nickname: "Only Nick"},
				},
			},
		},
	}

	result := book.buildAuthors()

	if len(result) != 3 {
		t.Errorf("buildAuthors() length = %d, want 3", len(result))
	}

	if result[0].FirstName != "John" || result[0].MiddleName != "Q" || result[0].LastName != "Doe" {
		t.Errorf("buildAuthors()[0] = %+v, want {FirstName:John MiddleName:Q LastName:Doe}", result[0])
	}

	if result[1].FirstName != "Jane" || result[1].LastName != "Smith" {
		t.Errorf("buildAuthors()[1] = %+v, want {FirstName:Jane MiddleName: LastName:Smith}", result[1])
	}

	if result[2].Nickname != "Only Nick" {
		t.Errorf("buildAuthors()[2] = %+v, want {Nickname:Only Nick}", result[2])
	}
}

func TestExpandTemplate_NicknameAuthor(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Authors:   []Author{{Nickname: "Only Nick"}},
			},
			DocumentInfo: DocumentInfo{ID: "test-id"},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		"{{ with first .Authors }}{{ .Nickname }}{{ end }}",
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}
	if result != "Only Nick" {
		t.Errorf("ExpandTemplate() = %q, want %q", result, "Only Nick")
	}
}

func TestExpandTemplate_PathSeparators(t *testing.T) {
	book := &FictionBook{
		Description: Description{
			TitleInfo: TitleInfo{
				BookTitle: TextField{Value: "Book"},
				Authors: []Author{
					{LastName: "Author"},
				},
			},
			DocumentInfo: DocumentInfo{
				ID: "test-id",
			},
		},
	}
	book = setupTestBook(t, book)

	result, err := book.ExpandTemplateMetainfo(
		config.OutputNameTemplateFieldName,
		"{{ (index .Authors 0).LastName }}/{{ .Title }}",
		"testbook.fb2",
		common.OutputFmtEpub3,
	)
	if err != nil {
		t.Fatalf("ExpandTemplate() error = %v", err)
	}

	// Should contain forward slash for path separation
	if !strings.Contains(result, "/") {
		t.Errorf("ExpandTemplate() = %q, want to contain /", result)
	}
}

func TestExpandTemplateAuthorName_ContextAndFormat(t *testing.T) {
	book := setupTestBook(t, nil)
	author := &Author{FirstName: "Jane", LastName: "Doe", Nickname: "JD"}

	result, err := book.ExpandTemplateAuthorName(
		config.MetaCreatorNameTemplateFieldName,
		"{{.Context}}/{{.Format}}/{{.Index}}/{{.LastName}}/{{.Nickname}}",
		common.OutputFmtKfx,
		2,
		author,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateAuthorName() error = %v", err)
	}
	if result != "creator_name_template/kfx/2/Doe/JD" {
		t.Errorf("ExpandTemplateAuthorName() = %q, want %q", result, "creator_name_template/kfx/2/Doe/JD")
	}
}

func TestExpandTemplateFootnoteLabel_BasicNumbering(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "notes"}
	section := &Section{}

	result, err := book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		"{{.BodyNumber}}.{{.NoteNumber}}",
		common.OutputFmtEpub3,
		1,
		5,
		body,
		section,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "1.5" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "1.5")
	}
}

func TestExpandTemplateFootnoteLabel_WithBodyName(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "endnotes"}
	section := &Section{}

	result, err := book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		"{{.BodyTitle}}-{{.NoteNumber}}",
		common.OutputFmtEpub3,
		1,
		3,
		body,
		section,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "endnotes-3" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "endnotes-3")
	}
}

func TestExpandTemplateFootnoteLabel_WithBodyTitle(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{
		Name: "notes",
		Title: &Title{
			Items: []TitleItem{
				{Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Footnotes"}}}},
			},
		},
	}
	section := &Section{}

	result, err := book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		"{{.BodyTitle}}-{{.NoteNumber}}",
		common.OutputFmtEpub3,
		1,
		2,
		body,
		section,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "Footnotes-2" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "Footnotes-2")
	}
}

func TestExpandTemplateFootnoteLabel_WithNoteTitle(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "notes"}
	section := &Section{
		Title: &Title{
			Items: []TitleItem{
				{Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Important Note"}}}},
			},
		},
	}

	result, err := book.ExpandTemplateFootnoteLabel(config.LabelTemplateFieldName, "{{.NoteTitle}}", common.OutputFmtEpub3, 1, 1, body, section)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "Important Note" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "Important Note")
	}
}

func TestExpandTemplateFootnoteLabel_ComplexTemplate(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "footnotes"}
	section := &Section{
		Title: &Title{
			Items: []TitleItem{
				{Paragraph: &Paragraph{Text: []InlineSegment{{Kind: InlineText, Text: "Reference"}}}},
			},
		},
	}

	template := "{{if .NoteTitle}}{{.NoteTitle}}{{else}}{{.BodyTitle}}.{{.NoteNumber}}{{end}}"
	result, err := book.ExpandTemplateFootnoteLabel(config.LabelTemplateFieldName, template, common.OutputFmtEpub3, 2, 7, body, section)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "Reference" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "Reference")
	}
}

func TestExpandTemplateFootnoteLabel_NilBodyAndSection(t *testing.T) {
	book := setupTestBook(t, nil)

	result, err := book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		"{{.BodyNumber}}.{{.NoteNumber}}",
		common.OutputFmtEpub3,
		1,
		2,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "1.2" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "1.2")
	}
}

func TestExpandTemplateFootnoteLabel_EmptyBodyNameAndTitle(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: ""}
	section := &Section{}

	template := "{{.BodyTitle}}.{{.NoteNumber}}"
	result, err := book.ExpandTemplateFootnoteLabel(config.LabelTemplateFieldName, template, common.OutputFmtEpub3, 1, 3, body, section)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "[No Title].3" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "[No Title].3")
	}
}

func TestExpandTemplateFootnoteLabel_SprigFunctions(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "footnotes"}
	section := &Section{}

	template := "{{.BodyTitle | upper}}_{{.NoteNumber}}"
	result, err := book.ExpandTemplateFootnoteLabel(config.LabelTemplateFieldName, template, common.OutputFmtEpub3, 1, 5, body, section)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "FOOTNOTES_5" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "FOOTNOTES_5")
	}
}

func TestExpandTemplateFootnoteLabel_ContextAndFormat(t *testing.T) {
	book := setupTestBook(t, nil)
	body := &Body{Name: "footnotes"}
	section := &Section{}

	result, err := book.ExpandTemplateFootnoteLabel(
		config.LabelTemplateFieldName,
		"{{.Context}}/{{.Format}}/{{.NoteNumber}}",
		common.OutputFmtAzw8,
		1,
		5,
		body,
		section,
	)
	if err != nil {
		t.Fatalf("ExpandTemplateFootnoteLabel() error = %v", err)
	}
	if result != "label_template/azw8/5" {
		t.Errorf("ExpandTemplateFootnoteLabel() = %q, want %q", result, "label_template/azw8/5")
	}
}
