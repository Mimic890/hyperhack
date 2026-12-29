package content

import (
	"bytes"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Source is the frontmatter of a post written by the editor.
type Source struct {
	Title       string
	Description string
	Date        string
	Time        string
	Timezone    string
	Tags        []string
	Cover       string
	Lang        string
	Draft       bool
}

// Compose renders a post file: frontmatter in a fixed field order followed by the body.
func Compose(s Source, body string) ([]byte, error) {
	fm := struct {
		Title       string   `yaml:"title"`
		Description string   `yaml:"description,omitempty"`
		Date        string   `yaml:"date,omitempty"`
		Time        string   `yaml:"time,omitempty"`
		Timezone    string   `yaml:"timezone,omitempty"`
		Tags        []string `yaml:"tags,omitempty"`
		Cover       string   `yaml:"cover,omitempty"`
		Lang        string   `yaml:"lang,omitempty"`
		Draft       bool     `yaml:"draft,omitempty"`
	}{
		Title: s.Title, Description: s.Description, Date: s.Date, Time: s.Time, Timezone: s.Timezone,
		Tags: s.Tags, Cover: s.Cover, Lang: s.Lang, Draft: s.Draft,
	}
	y, err := yaml.Marshal(fm)
	if err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	b.Write(y)
	b.WriteString("---\n\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}
