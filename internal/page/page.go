// Package page reads what the properties of a Notion page say about it.
package page

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Page is a page with the meaning of its properties.
type Page struct {
	ID          string
	Title       string
	Slug        string // As entered in Notion.
	Description string
	Date        string // As Notion writes it, with or without a time.
	Edited      string
	Cover       string
	Categories  []string
	Tags        []string
	Extra       []Extra
	IsPublished bool
	// HasPassword tells whether only some people may read the page, which files cannot ensure.
	HasPassword bool
	// Raw is the answer of Notion.
	Raw value.Value `json:"-"`
}

// Extra is another entry of the front matter: a text, a bool, a number, a date or a list of texts.
type Extra struct {
	Name  string
	Value any
}

// Date is a day or a moment.
type Date string

// Read interprets the properties of a page.
func Read(raw value.Value, c *config.Config, r *render.Renderer) *Page {
	properties := raw.Get("properties")
	find := func(field string) value.Value { return Find(properties, c.Names(field)) }
	text := func(field string) string { return strings.TrimSpace(r.PropertyText(find(field))) }
	p := &Page{
		ID:          notion.Normalize(raw.Get("id").String()),
		Title:       text("title"),
		Slug:        Slug(text("slug")),
		Description: strings.Join(strings.Fields(text("description")), " "),
		Edited:      raw.Get("last_edited_time").String(),
		Cover:       fileURL(find("cover")),
		Categories:  names(find("categories"), r),
		Tags:        names(find("tags"), r),
		Raw:         raw,
	}
	if p.Title == "" {
		p.Title = strings.TrimSpace(render.PageTitle(raw))
	}
	if p.Title == "" {
		p.Title = strings.Replace(render.Text(c.Language, "Untitled %s"), "%s", p.ID[max(0, len(p.ID)-8):], 1)
	}
	if p.Cover == "" && len(c.Names("cover")) > 0 {
		p.Cover = fileURL(value.Object("files", []value.Value{raw.Get("cover")}))
	}
	if p.Date, _ = render.DateRange(find("date")); p.Date == "" {
		p.Date = raw.Get("created_time").String()
	}
	p.IsPublished = isPublished(find("status"), c.Published, r)
	p.HasPassword = text("password") != "" || !render.IsAvailable(find("password"))

	var extra []string
	for name := range c.Extra {
		extra = append(extra, name)
	}
	slices.Sort(extra)
	for _, name := range extra {
		if found := content(Find(properties, strings.Split(c.Extra[name], ",")), r); found != nil {
			p.Extra = append(p.Extra, Extra{name, found})
		}
	}
	return p
}

// Find looks for a property by its names, whatever their case.
func Find(properties value.Value, names []string) value.Value {
	for _, name := range names {
		name = strings.TrimSpace(name)
		if found := properties.Get(name); found.IsSet() {
			return found
		}
		for _, key := range properties.Keys() {
			if name != "" && strings.EqualFold(key, name) {
				return properties.Get(key)
			}
		}
	}
	return value.Value{}
}

func checked(property value.Value) (isChecked, isCheckbox bool) {
	box := property.Get("checkbox")
	if !box.IsSet() {
		box = property.Get("formula", "boolean")
	}
	return box.Bool(), box.IsSet()
}

// isPublished is true without a status property: then the whole database is meant to be public.
func isPublished(status value.Value, words []string, r *render.Renderer) bool {
	if !status.IsSet() {
		return true
	}
	if !render.IsAvailable(status) {
		return false
	}
	if isChecked, isCheckbox := checked(status); isCheckbox {
		return isChecked
	}
	return has(words, strings.TrimSpace(r.PropertyText(status)))
}

func has(words []string, word string) bool {
	return slices.ContainsFunc(words, func(known string) bool { return strings.EqualFold(strings.TrimSpace(known), word) })
}

// Matches tells whether a page has the values that its source asks for. missing names a property that does not exist.
func Matches(raw value.Value, only map[string]string, r *render.Renderer) (matches bool, missing string) {
	matches = true
	for name, values := range only {
		property := Find(raw.Get("properties"), []string{name})
		if !property.IsSet() {
			return false, name
		}
		if isChecked, isCheckbox := checked(property); isCheckbox {
			matches = matches && isChecked == !strings.EqualFold(values, "false")
			continue
		}
		words := strings.Split(values, ",")
		matches = matches && slices.ContainsFunc(names(property, r), func(name string) bool { return has(words, name) })
	}
	return matches, ""
}

func fileURL(property value.Value) string {
	if property.Get("type").String() == "url" {
		return property.Get("url").String()
	}
	for _, file := range property.Get("files").List() {
		if address := file.Get("file", "url").Or(file.Get("external", "url").String()); address != "" {
			return address
		}
	}
	return ""
}

func names(property value.Value, r *render.Renderer) []string {
	var found []string
	add := func(name string) {
		if name = strings.TrimSpace(name); name != "" {
			found = append(found, name)
		}
	}
	if options := property.Get("multi_select"); options.IsSet() {
		for _, option := range options.List() {
			add(option.Get("name").String())
		}
	} else {
		add(r.PropertyText(property))
	}
	return found
}

func content(property value.Value, r *render.Renderer) any {
	if isChecked, isCheckbox := checked(property); isCheckbox {
		return isChecked
	}
	if property.Get("multi_select").IsList() {
		return names(property, r)
	}
	if start, _ := render.DateRange(property); start != "" {
		return Date(start)
	}
	if number, ok := render.Number(property); ok {
		return number
	}
	if text := strings.TrimSpace(r.PropertyText(property)); text != "" {
		return text
	}
	return nil
}

// Slug turns a text into a part of an address: letters and digits of any language with hyphens between them.
func Slug(text string) string {
	var out strings.Builder
	hasGap := false
	for _, letter := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(letter) || unicode.IsDigit(letter) || unicode.IsMark(letter):
			if hasGap && out.Len() > 0 {
				out.WriteByte('-')
			}
			hasGap = false
			out.WriteRune(letter)
		case letter != '\'' && letter != '’':
			hasGap = true
		}
	}
	slug := []rune(out.String())
	return strings.TrimRight(string(slug[:min(len(slug), 80)]), "-")
}
