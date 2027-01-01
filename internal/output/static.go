package output

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/page"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
	"github.com/Frank-Loong/foldship-engine/internal/web"
)

// static writes Markdown files for a site generator.
type static struct {
	config *config.Config
	kind   string
	pages  string
	media  string
}

func newStatic(c *config.Config) *static {
	return &static{config: c, kind: c.Output.Type, pages: filepath.Join(c.Folder, c.Output.Folder), media: filepath.Join(c.Folder, c.Output.Media)}
}

func (s *static) TakesDrafts() bool { return false }

func (s *static) Prepare(context.Context) error {
	for name, content := range map[string]string{
		"foldship.css":     render.Stylesheet(),
		"foldship.js":      render.Script(s.config.Language, render.CDN(s.config.CDN)),
		"foldship-code.js": render.CodeScript(),
	} {
		if _, err := replace(filepath.Join(s.media, name), []byte(content)); err != nil {
			return err
		}
	}
	return nil
}

// replace writes a file if its content is another one. Nobody ever sees half of it.
func replace(name string, content []byte) (isChanged bool, err error) {
	old, err := os.ReadFile(name)
	if err == nil && bytes.Equal(old, content) {
		return false, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, create(name, func(file *os.File) error {
		_, err := file.Write(content)
		return err
	})
}

func create(name string, write func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(name), ".foldship-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	err = errors.Join(write(file), file.Chmod(0o644), file.Close())
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), name)
}

func (s *static) Address(slug string) string {
	return s.config.Output.Base + strings.ReplaceAll(s.config.Output.Permalink, "{slug}", slug)
}

var extensionName = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)

func (s *static) File(ctx context.Context, address, name, _, known string) (string, error) {
	prefix := s.config.Output.Base + s.config.Output.MediaURL
	if known != "" {
		if _, err := os.Stat(filepath.Join(s.media, strings.TrimPrefix(known, prefix))); err == nil {
			return known, nil
		}
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	extension := strings.ToLower(path.Ext(parsed.Path))
	if !extensionName.MatchString(extension) {
		extension = strings.ToLower(path.Ext(name))
	}
	// The address without its signature stays the same as long as the file does.
	sum := sha256.Sum256([]byte(parsed.Host + parsed.Path))
	base := hex.EncodeToString(sum[:8])
	local := ""
	err = create(filepath.Join(s.media, base), func(file *os.File) error {
		kind, err := web.Download(ctx, address, file)
		if !extensionName.MatchString(extension) {
			extension = ""
			if kind, _, problem := mime.ParseMediaType(kind); problem == nil {
				if extensions, _ := mime.ExtensionsByType(kind); len(extensions) > 0 {
					extension = extensions[len(extensions)-1]
				}
			}
		}
		local = base + extension
		return err
	})
	if err != nil {
		return "", err
	}
	if local != base {
		err = os.Rename(filepath.Join(s.media, base), filepath.Join(s.media, local))
	}
	return prefix + local, err
}

func (s *static) Discard(address string) error {
	name, isOwn := strings.CutPrefix(address, s.config.Output.Base+s.config.Output.MediaURL)
	if !isOwn || strings.ContainsAny(name, `/\`) {
		return nil
	}
	return remove(filepath.Join(s.media, name))
}

func remove(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *static) Render(r *render.Renderer, blocks []value.Value, anchors []string) (string, bool, error) {
	dialect := render.Dialect{Tasks: s.kind != "vitepress", Shortcodes: s.kind == "hugo"}
	if s.kind != "vitepress" {
		return r.Markdown(blocks, dialect, anchors)
	}
	// VitePress adds the base to addresses in Markdown, and in HTML to those of images and videos.
	dialect.Base = s.config.Output.Base
	content, hasHTML, err := r.Markdown(blocks, dialect, anchors)
	content = source.ReplaceAllStringFunc(content, func(tag string) string {
		return strings.Replace(tag, ` src="`+dialect.Base+"/", ` src="/`, 1)
	})
	return content, hasHTML, err
}

var source = regexp.MustCompile(`<(?:img|video|source)\b[^>]*>`)

const idEntry = "notion_id"

func (s *static) Write(_ context.Context, document Document, place Place) (Place, bool, error) {
	name := filepath.FromSlash(document.Path) + ".md"
	file := filepath.Join(s.pages, name)
	if old, err := os.ReadFile(file); err == nil && !bytes.Contains(old, []byte("\n"+idEntry+": ")) {
		return place, false, fmt.Errorf("%s exists already and is not from Notion; change the slug of the page or move the file", file)
	}
	isChanged, err := replace(file, []byte(s.frontMatter(document)+s.body(document)))
	if err == nil && place.Remote != "" && place.Remote != filepath.ToSlash(name) {
		err = s.Remove(context.Background(), document.ID, place)
	}
	return Place{Remote: filepath.ToSlash(name), Address: s.Address(document.Path)}, isChanged, err
}

func (s *static) Remove(_ context.Context, id string, place Place) error {
	name := filepath.FromSlash(place.Remote)
	if !filepath.IsLocal(name) {
		return fmt.Errorf("%s is not in the folder of the pages", name)
	}
	file := filepath.Join(s.pages, name)
	// Another page may have taken the name meanwhile.
	if old, err := os.ReadFile(file); err != nil || !bytes.Contains(old, []byte("\n"+idEntry+": "+quote(id)+"\n")) {
		return nil
	}
	if err := remove(file); err != nil {
		return err
	}
	for folder := filepath.Dir(file); len(folder) > len(s.pages); folder = filepath.Dir(folder) {
		if os.Remove(folder) != nil { // It has other pages.
			break
		}
	}
	return nil
}

func (s *static) asset(name string) string {
	return s.config.Output.Base + s.config.Output.MediaURL + name
}

func (s *static) body(document Document) string {
	content := document.Content
	if s.kind == "vitepress" {
		// Vue would take double braces for an expression.
		if strings.Contains(content, "{{") || strings.Contains(content, `\{\{`) {
			content = "::: v-pre\n\n" + content + "\n:::\n"
		}
		// Its theme does not show the title of the front matter.
		return "\n# " + render.Heading(document.Title) + "\n\n" + content
	}
	if document.HasHTML {
		content = `<link rel="stylesheet" href="` + s.asset("foldship.css") + `">` + "\n\n" + content + "\n" + `<script src="` + s.asset("foldship.js") + `" defer></script>` + "\n"
	}
	return "\n" + content
}

// ---------- Front matter

var usualNames = map[string]map[string]string{
	"hugo":      {"title": "title", "date": "date", "updated": "lastmod", "description": "description", "cover": "images", "categories": "categories", "tags": "tags"},
	"astro":     {"title": "title", "date": "pubDate", "updated": "updatedDate", "description": "description", "cover": "heroImage", "categories": "categories", "tags": "tags"},
	"vitepress": {"title": "title", "date": "date", "updated": "lastUpdated", "description": "description", "cover": "image", "categories": "categories", "tags": "tags"},
}

func (s *static) frontMatter(document Document) string {
	var out strings.Builder
	out.WriteString("---\n")
	add := func(name string, content any) {
		if text := yaml(content); name != "" && text != "" {
			out.WriteString(name + ": " + text + "\n")
		}
	}
	field := func(field string, content any) {
		name, isSet := s.config.FrontMatter[field]
		if !isSet {
			name = usualNames[s.kind][field]
		}
		add(name, content)
	}
	field("title", document.Title)
	field("date", page.Date(document.Date))
	field("updated", page.Date(document.Edited))
	if document.Description == "" && s.kind == "astro" {
		out.WriteString(s.emptyDescription())
	} else {
		field("description", document.Description)
	}
	if _, isSet := s.config.FrontMatter["cover"]; s.kind == "hugo" && document.Cover != "" && !isSet {
		add("images", []string{document.Cover}) // The name and the list that Hugo's own templates expect.
	} else {
		field("cover", document.Cover)
	}
	field("categories", document.Categories)
	field("tags", document.Tags)
	for _, extra := range document.Extra {
		add(extra.Name, extra.Value)
	}
	if s.kind == "vitepress" && document.HasHTML {
		out.WriteString("head:\n  - [link, { rel: stylesheet, href: " + quote(s.asset("foldship.css")) + " }]\n  - [script, { src: " + quote(s.asset("foldship.js")) + ", defer: \"\" }]\n")
	}
	add(idEntry, document.ID)
	out.WriteString("---\n")
	return out.String()
}

// emptyDescription satisfies the schema of Astro's blog template, which requires one.
func (s *static) emptyDescription() string {
	name, isSet := s.config.FrontMatter["description"]
	if !isSet {
		name = "description"
	}
	if name == "" {
		return ""
	}
	return name + ": \"\"\n"
}

// quote writes a text for YAML, which understands that of JSON.
func quote(text string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return `""`
	}
	return strings.TrimSpace(out.String())
}

func yaml(content any) string {
	switch content := content.(type) {
	case page.Date:
		return string(content)
	case string:
		if content != "" {
			return quote(content)
		}
	case bool:
		return strconv.FormatBool(content)
	case float64:
		return strconv.FormatFloat(content, 'f', -1, 64)
	case []string:
		var items []string
		for _, item := range content {
			items = append(items, quote(item))
		}
		if len(items) > 0 {
			return "[" + strings.Join(items, ", ") + "]"
		}
	}
	return ""
}
