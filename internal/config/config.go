// Package config reads foldship.toml.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/render"
)

// Config is the content of foldship.toml. Keys are never part of it.
type Config struct {
	Language   string   `toml:"language"`
	Timezone   string   `toml:"timezone"`
	DateFormat string   `toml:"date_format"`
	TimeFormat string   `toml:"time_format"`
	WeekStart  string   `toml:"week_start"`
	AllViews   bool     `toml:"all_views"`
	Maps       *bool    `toml:"maps"`
	Embeds     []string `toml:"embeds"`
	CDN        string   `toml:"cdn"`
	// Published lists the values of the status property that publish a page.
	Published []string `toml:"published"`

	Sources []Source `toml:"source"`
	Output  Output   `toml:"output"`
	// Properties names the Notion property of each field.
	Properties map[string]string `toml:"properties"`
	// FrontMatter renames the entries above a Markdown file. Extra adds some, each from a Notion property.
	FrontMatter map[string]string `toml:"front_matter"`
	Extra       map[string]string `toml:"extra"`

	// Folder of the configuration, where relative paths start.
	Folder string `toml:"-"`
}

// Source is a database, or a page with its subpages.
type Source struct {
	Database string `toml:"database"`
	Page     string `toml:"page"`
	// Only lists the values that a property must have.
	Only map[string]string `toml:"only"`
}

// ID of the database or page.
func (s Source) ID() string { return notion.ParseID(s.Database + s.Page) }

// Output is where the pages go.
type Output struct {
	Type string `toml:"type"`
	// For site generators.
	Folder    string `toml:"folder"`
	Permalink string `toml:"permalink"`
	Media     string `toml:"media"`
	MediaURL  string `toml:"media_url"`
	Base      string `toml:"base"`
	// For Ghost and WordPress.
	URL  string `toml:"url"`
	User string `toml:"user"`
}

// Types of output, in the order in which the documentation lists them.
var Types = []string{"hugo", "astro", "vitepress", "ghost", "wordpress"}

var defaults = map[string]Output{
	"hugo":      {Folder: "content/posts", Permalink: "/posts/{slug}/", Media: "static/notion", MediaURL: "/notion/"},
	"astro":     {Folder: "src/content/blog", Permalink: "/blog/{slug}/", Media: "public/notion", MediaURL: "/notion/"},
	"vitepress": {Folder: "posts", Permalink: "/posts/{slug}", Media: "public/notion", MediaURL: "/notion/"},
}

// Fields that can be found in Notion, with the usual names of their properties.
var Fields = map[string]string{
	"title":       "Title,标题",
	"status":      "Status,状态",
	"date":        "Date,日期",
	"slug":        "Slug,别名",
	"description": "Summary,摘要,Excerpt,Description",
	"cover":       "Featured Image,特色图片",
	"categories":  "Categories,分类,Category",
	"tags":        "Tags,标签,Tag",
	"password":    "Password,密码",
}

var published = []string{"Published", "Publish", "Public", "Live", "已发布", "公开", "上线"}

// Load reads a configuration and reports everything that is wrong with it.
func Load(path string) (*Config, error) {
	c := &Config{Language: "en", Timezone: "UTC", WeekStart: "monday", CDN: "https://cdn.jsdelivr.net", Published: published}
	info, err := toml.DecodeFile(path, c)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s does not exist; create it with: foldship init", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Folder, err = filepath.Abs(filepath.Dir(path)); err != nil {
		return nil, err
	}

	var problems []error
	add := func(format string, arguments ...any) { problems = append(problems, fmt.Errorf(format, arguments...)) }
	for _, key := range info.Undecoded() {
		add("unknown entry %q", key)
	}
	if len(c.Sources) == 0 {
		add("there is no [[source]]")
	}
	for index, source := range c.Sources {
		if (source.Database == "") == (source.Page == "") {
			add("source %d needs either a database or a page", index+1)
		} else if source.ID() == "" {
			add("source %d: %q contains no Notion ID", index+1, source.Database+source.Page)
		}
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		add("unknown timezone %q", c.Timezone)
	}
	if _, ok := weekdays[strings.ToLower(c.WeekStart)]; !ok {
		add("week_start is a day such as \"monday\", not %q", c.WeekStart)
	}
	for field := range c.Properties {
		if Fields[field] == "" {
			add("unknown field %q in [properties]", field)
		}
	}
	if !slices.Contains(Types, c.Output.Type) {
		add("the type of [output] is one of %s, not %q", strings.Join(Types, ", "), c.Output.Type)
	}
	c.complete()
	switch {
	case c.Output.URL == "" && !c.IsStatic() && slices.Contains(Types, c.Output.Type):
		add("[output] needs the url of the site")
	case c.Output.Type == "wordpress" && c.Output.User == "":
		add("[output] needs the user that the application password belongs to")
	case c.IsStatic() && !strings.Contains(c.Output.Permalink, "{slug}"):
		add("the permalink needs a {slug}")
	}
	if problem := errors.Join(problems...); problem != nil {
		return nil, fmt.Errorf("%s:\n%w", path, problem)
	}
	return c, nil
}

func (c *Config) complete() {
	usual := defaults[c.Output.Type]
	fill := func(entry *string, text string) {
		if *entry == "" {
			*entry = text
		}
	}
	fill(&c.Output.Folder, usual.Folder)
	fill(&c.Output.Permalink, usual.Permalink)
	fill(&c.Output.Media, usual.Media)
	fill(&c.Output.MediaURL, usual.MediaURL)
	c.Output.MediaURL = strings.TrimRight(c.Output.MediaURL, "/") + "/"
	c.Output.Base = strings.TrimRight(c.Output.Base, "/")
	c.Output.URL = strings.TrimRight(c.Output.URL, "/")
	c.CDN = strings.TrimRight(c.CDN, "/")
}

// IsStatic tells whether files are written, rather than sent to a server.
func (c *Config) IsStatic() bool { return defaults[c.Output.Type].Folder != "" }

var weekdays = map[string]time.Weekday{"sunday": 0, "monday": 1, "tuesday": 2, "wednesday": 3, "thursday": 4, "friday": 5, "saturday": 6}

// Zone is the timezone. Load has checked it.
func (c *Config) Zone() *time.Location {
	zone, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return time.UTC
	}
	return zone
}

// Rendering gives the options of the renderer.
func (c *Config) Rendering() render.Options {
	options := render.Options{
		Language:   c.Language,
		Zone:       c.Zone(),
		DateFormat: c.DateFormat,
		TimeFormat: c.TimeFormat,
		WeekStart:  weekdays[strings.ToLower(c.WeekStart)],
		AllViews:   c.AllViews,
		Website:    cmp.Or(c.Output.URL, c.Output.Base),
		Frames:     c.Embeds,
	}
	if c.Maps == nil || *c.Maps {
		options.Tiles = render.Tiles
	}
	return options
}

// Names of the properties that may hold a field. An empty name in the configuration turns the field off.
func (c *Config) Names(field string) []string {
	names, isSet := c.Properties[field]
	if !isSet {
		names = Fields[field]
	}
	var result []string
	for _, name := range strings.Split(names, ",") {
		if name = strings.TrimSpace(name); name != "" {
			result = append(result, name)
		}
	}
	return result
}
