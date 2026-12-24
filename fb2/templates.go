package fb2

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	sprig "github.com/go-task/slim-sprig/v3"

	"github.com/rupor-github/fb2cng/v2/common"
	"github.com/rupor-github/fb2cng/v2/config"
)

type templateContext struct {
	Context string
	Format  string
}

func newTemplateContext(name config.TemplateFieldName, format common.OutputFmt) templateContext {
	return templateContext{
		Context: string(name),
		Format:  format.String(),
	}
}

// ExpandTemplateAuthorName expands a template string for author/creator name
func (fb *FictionBook) ExpandTemplateAuthorName(
	name config.TemplateFieldName,
	field string,
	format common.OutputFmt,
	index int,
	author *Author,
) (string, error) {
	funcMap := sprig.FuncMap()

	tmpl, err := template.New(string(name)).Funcs(funcMap).Parse(field)
	if err != nil {
		return "", fmt.Errorf("unable to parse template field %s: %w", name, err)
	}

	values := &struct {
		templateContext
		Index      int
		FirstName  string
		MiddleName string
		LastName   string
		Nickname   string
	}{
		templateContext: newTemplateContext(name, format),
		Index:           index,
		FirstName:       author.FirstName,
		MiddleName:      author.MiddleName,
		LastName:        author.LastName,
		Nickname:        author.Nickname,
	}

	buf := new(bytes.Buffer)
	if err := tmpl.Execute(buf, values); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// ExpandTemplateFootnoteLabel expands a template string for footnote labels with body and note numbers
func (fb *FictionBook) ExpandTemplateFootnoteLabel(
	name config.TemplateFieldName,
	field string,
	format common.OutputFmt,
	bodyNum, noteNum int,
	body *Body,
	section *Section,
) (string, error) {
	funcMap := sprig.FuncMap()

	tmpl, err := template.New(string(name)).Funcs(funcMap).Parse(field)
	if err != nil {
		return "", fmt.Errorf("unable to parse template field %s: %w", name, err)
	}

	bodyTitle := ""
	if body != nil {
		bodyTitle = body.AsTitleText(body.Name)
	}

	noteTitle := ""
	if section != nil && section.Title != nil {
		noteTitle = section.Title.AsTOCText("")
	}

	values := &struct {
		templateContext
		BodyNumber int
		NoteNumber int
		BodyTitle  string
		NoteTitle  string
	}{
		templateContext: newTemplateContext(name, format),
		BodyNumber:      bodyNum,
		NoteNumber:      noteNum,
		BodyTitle:       bodyTitle,
		NoteTitle:       noteTitle,
	}

	buf := new(bytes.Buffer)
	if err := tmpl.Execute(buf, values); err != nil {
		return "", err
	}
	return buf.String(), nil
}

type sequenceDefinition struct {
	Name   string
	Number int
	Parent int
}

type authorDefinition struct {
	FirstName, MiddleName, LastName, Nickname string
}

// ExpandTemplateMetainfo expands a template string with book metadata
func (fb *FictionBook) ExpandTemplateMetainfo(name config.TemplateFieldName, field string, srcName string, format common.OutputFmt) (string, error) {
	funcMap := sprig.FuncMap()

	tmpl, err := template.New(string(name)).Funcs(funcMap).Parse(field)
	if err != nil {
		return "", fmt.Errorf("unable to parse template field %s: %w", name, err)
	}

	values := &struct {
		templateContext
		Title      string
		Series     []sequenceDefinition
		Language   string
		Date       string
		Authors    []authorDefinition
		SourceFile string
		BookID     string
		Genres     []string
	}{
		templateContext: newTemplateContext(name, format),
		Title:           fb.Description.TitleInfo.BookTitle.Value,
		Series:          fb.buildSequences(),
		Language:        fb.Description.TitleInfo.Lang.String(),
		Date:            fb.buildDate(),
		Authors:         fb.buildAuthors(),
		SourceFile:      strings.TrimSuffix(filepath.Base(srcName), filepath.Ext(srcName)),
		BookID:          fb.Description.DocumentInfo.ID,
		Genres:          fb.buildGenres(),
	}

	buf := new(bytes.Buffer)
	if err := tmpl.Execute(buf, values); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (fb *FictionBook) buildSequences() []sequenceDefinition {
	sequences := fb.Description.TitleInfo.Sequences
	result := make([]sequenceDefinition, 0, len(sequences))

	for i := range sequences {
		result = appendSequenceDefinitions(result, &sequences[i], -1)
	}
	return result
}

func appendSequenceDefinitions(result []sequenceDefinition, seq *Sequence, parent int) []sequenceDefinition {
	if seq.Name == "" {
		return result
	}

	def := sequenceDefinition{
		Name:   seq.Name,
		Parent: parent,
	}
	if seq.Number != nil {
		def.Number = *seq.Number
	}

	result = append(result, def)
	seqIndex := len(result) - 1
	for i := range seq.Children {
		result = appendSequenceDefinitions(result, &seq.Children[i], seqIndex)
	}
	return result
}

func (fb *FictionBook) buildDate() string {
	date := fb.Description.TitleInfo.Date
	if date == nil {
		return ""
	}
	if date.Value.IsZero() {
		return date.Display
	}
	return date.Value.Format("2006-01-02")
}

func (fb *FictionBook) buildGenres() []string {
	genres := fb.Description.TitleInfo.Genres
	result := make([]string, 0, len(genres))
	for _, g := range genres {
		result = append(result, g.Value)
	}
	return result
}

func (fb *FictionBook) buildAuthors() []authorDefinition {
	authors := fb.Description.TitleInfo.Authors
	result := make([]authorDefinition, 0, len(authors))
	for _, a := range authors {
		def := authorDefinition{
			FirstName:  a.FirstName,
			MiddleName: a.MiddleName,
			LastName:   a.LastName,
			Nickname:   a.Nickname,
		}
		result = append(result, def)
	}
	return result
}
