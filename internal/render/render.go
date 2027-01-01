// Package render turns the blocks of a Notion page into HTML.
//
// The HTML is the same as that of the WordPress plugin Foldship, so both share their stylesheets and scripts.
// The files in testdata hold what the plugin makes of the same pages.
package render

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Preview describes a website for its card.
type Preview struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Image       string `json:"image"`
}

// Crumb is a page above another one.
type Crumb struct{ Title, Address string }

// Site knows what has been published, and brings files and other websites.
type Site interface {
	// Page gives the title of a page and its address on the site. Both are empty if it is not published there.
	Page(id string) (title, address string)
	// Target hears of links to a block of another page, which needs an anchor.
	Target(page, block string)
	// Trail lists the pages from the top down to this one.
	Trail(id string) []Crumb
	// File stores a file hosted by Notion and gives its address on the site. kind is image, video, audio, pdf or file.
	File(ctx context.Context, address, name, alt, kind string) (string, error)
	// HTML reads an HTML file hosted by Notion.
	HTML(ctx context.Context, address string) (string, error)
	// Preview reads the title and picture of a website.
	Preview(ctx context.Context, address string) Preview
	// CanFrame tells whether a website lets others show it in a frame.
	CanFrame(ctx context.Context, address string) bool
}

// Options are the same for all pages.
type Options struct {
	Language string
	Zone     *time.Location
	// DateFormat and TimeFormat are for dates in sentences, in the letters of PHP.
	DateFormat, TimeFormat string
	// WeekStart is the first day of the week in calendars.
	WeekStart time.Weekday
	// AllViews shows every view of a database in tabs instead of the first one.
	AllViews bool
	// Website is the address of the site. Links to other ones open a new tab.
	Website string
	// Frames lists more hosts of websites that may be embedded, besides those of videos; "*" allows all.
	Frames []string
	// Tiles is the address of map tiles, with {z}, {x} and {y}. Maps stay lists of places without one.
	Tiles string
}

// Players of well-known video platforms.
var defaultFrames = []string{"www.youtube.com", "www.youtube-nocookie.com", "youtu.be", "player.vimeo.com", "player.bilibili.com", "b23.tv", "v.qq.com"}

// Tiles of OpenStreetMap.
const Tiles = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// Renderer renders one page.
type Renderer struct {
	ctx      context.Context
	client   *notion.Client
	site     Site
	options  Options
	language language
	page     string
	blocks   map[string]bool
	headings []heading
}

type heading struct {
	level    int
	id, text string
}

// New prepares a page for rendering. blocks are all of its blocks.
func New(ctx context.Context, client *notion.Client, site Site, options Options, page string, blocks []value.Value) *Renderer {
	if options.Zone == nil {
		options.Zone = time.UTC
	}
	if options.DateFormat == "" {
		options.DateFormat = dateFormat(options.Language)
	}
	if options.TimeFormat == "" {
		options.TimeFormat = "H:i"
	}
	options.Frames = append(slices.Clone(defaultFrames), options.Frames...)
	r := &Renderer{
		ctx:      ctx,
		client:   client,
		site:     site,
		options:  options,
		language: findLanguage(options.Language),
		page:     notion.Normalize(page),
		blocks:   map[string]bool{},
	}
	r.survey(blocks)
	return r
}

// survey notes what links and the table of contents lead to. A child page has an address of its own.
func (r *Renderer) survey(blocks []value.Value) {
	for _, block := range blocks {
		kind, id := block.Get("type").String(), block.Get("id").String()
		if kind != "child_page" {
			r.blocks[notion.Normalize(id)] = true
		}
		if level, err := strconv.Atoi(strings.TrimPrefix(kind, "heading_")); err == nil && level > 0 {
			if text := PlainText(block.Get(kind, "rich_text")); strings.TrimSpace(text) != "" {
				r.headings = append(r.headings, heading{level, id, text})
			}
		}
		r.survey(block.Get("children").List())
	}
}

// failure leaves the renderer through all of its functions: half a page must never be published.
type failure struct{ error }

func check(err error) {
	if err != nil {
		panic(failure{err})
	}
}

func (r *Renderer) protect(err *error) {
	switch problem := recover().(type) {
	case nil:
	case failure:
		*err = problem.error
	default:
		panic(problem)
	}
}

// HTML renders blocks.
func (r *Renderer) HTML(blocks []value.Value) (html string, err error) {
	defer r.protect(&err)
	return r.render(blocks), nil
}

func (r *Renderer) file(address, name, alt, kind string) string {
	local, err := r.site.File(r.ctx, address, name, alt, kind)
	check(err)
	return local
}

// ---------- Text

var tags = []struct{ annotation, tag string }{{"code", "code"}, {"bold", "strong"}, {"italic", "em"}, {"strikethrough", "del"}, {"underline", "u"}}

func (r *Renderer) richText(richText value.Value) string {
	var html strings.Builder
	for _, part := range richText.List() {
		html.WriteString(r.textPart(part))
	}
	return html.String()
}

func (r *Renderer) textPart(part value.Value) string {
	annotations := part.Get("annotations")
	emoji := part.Get("mention", "custom_emoji")
	linked := part.Get("mention", "link_mention")
	content := ""
	switch {
	case part.Get("type").String() == "equation":
		content = equation(part.Get("equation", "expression").String(), false)
	case emoji.Get("url").Bool():
		name := emoji.Get("name").String()
		content = `<img class="notion-emoji" src="` + escapeURL(r.file(emoji.Get("url").String(), "", name, "image")) + `" alt="` + escape(name) + `">`
	default:
		content = strings.ReplaceAll(escape(r.partText(part)), "\n", "<br>")
		if annotations.Get("code").Bool() {
			content = strings.ReplaceAll(content, "[", "&#91;")
		}
	}
	if content == "" {
		return ""
	}
	for _, entry := range tags {
		if annotations.Get(entry.annotation).Bool() {
			content = "<" + entry.tag + ">" + content + "</" + entry.tag + ">"
		}
	}
	if color := annotations.Get("color").Or("default"); color != "default" {
		content = `<span class="notion-color-` + escape(color) + `">` + content + `</span>`
	}
	if href := part.Get("href").Or(linked.Get("href").String()); href != "" {
		return r.link(href, content)
	}
	return content
}

// partText gives the words of a piece of text. The text of a mentioned website is its address; its title says more.
func (r *Renderer) partText(part value.Value) string {
	if date := part.Get("mention", "date"); date.Bool() {
		return r.dateInText(date)
	}
	return part.Get("mention", "link_mention", "title").Or(part.Get("plain_text").String())
}

// link makes a link. content is HTML.
func (r *Renderer) link(href, content string) string {
	address := r.resolve(href)
	if host := hostname(address); host != "" && host != hostname(r.options.Website) {
		return outside(address, content)
	}
	return `<a href="` + escapeURL(address) + `">` + content + `</a>`
}

// resolve finds where a link within Notion leads on the site: another page, a block in it, or a block on this page.
// Links to pages that are not published here go to Notion; other links stay as they are.
func (r *Renderer) resolve(href string) string {
	page, block := notion.ParseLink(href)
	if page == "" && block == "" {
		return href
	}
	// Whatever page a link names, for example the original of a synced block: a block shown here is here.
	for _, id := range []string{block, page} {
		if r.blocks[id] {
			return "#" + Anchor(id)
		}
	}
	if page == "" {
		return href
	}
	anchor := ""
	if block != "" {
		anchor = "#" + Anchor(block)
	}
	if anchor != "" && page == r.page {
		return anchor
	}
	if _, address := r.site.Page(page); address != "" {
		if block != "" {
			r.site.Target(page, block)
		}
		return address + anchor
	}
	if block != "" {
		return "https://www.notion.so/" + page + "#" + block
	}
	return "https://www.notion.so/" + page
}

// Anchor is the name of a block in addresses.
func Anchor(id string) string { return "notion-block-" + notion.Hyphenate(id) }

var chemistry = regexp.MustCompile(`(^|[^\\A-Za-z])ce\{`)

func equation(expression string, isBlock bool) string {
	if strings.TrimSpace(expression) == "" {
		return ""
	}
	// Notion accepts "ce{H2O}" without the backslash that KaTeX requires.
	text := escape(chemistry.ReplaceAllString(expression, `${1}\ce{`))
	if isBlock {
		return `<div class="notion-equation notion-equation-block" data-expression="` + text + `">$$` + text + `$$</div>`
	}
	return `<span class="notion-equation notion-equation-inline" data-expression="` + text + `">$` + text + `$</span>`
}

// ---------- Blocks

// List blocks and the tag that consecutive ones share.
var lists = map[string]string{"bulleted_list_item": "ul", "numbered_list_item": "ol", "to_do": "ul"}

func (r *Renderer) render(blocks []value.Value) string {
	var html strings.Builder
	open := ""
	for _, block := range blocks {
		kind := block.Get("type").String()
		list := ""
		if lists[kind] != "" {
			list = kind
		}
		if open != list {
			if open != "" {
				html.WriteString("</" + lists[open] + ">")
			}
			if list != "" {
				html.WriteString(openList(list, block.Get(list)))
			}
			open = list
		}
		html.WriteString(r.block(block))
	}
	if open != "" {
		html.WriteString("</" + lists[open] + ">")
	}
	return html.String()
}

func openList(kind string, data value.Value) string {
	attributes := ""
	switch kind {
	case "to_do":
		attributes = ` class="notion-to-do-list"`
	case "numbered_list_item":
		if start := data.Get("list_start_index"); start.IsSet() && start.Int() != 1 {
			attributes += ` start="` + strconv.Itoa(start.Int()) + `"`
		}
		switch data.Get("list_format").String() {
		case "letters":
			attributes += ` type="a"`
		case "roman":
			attributes += ` type="i"`
		}
	}
	return "<" + lists[kind] + attributes + ">"
}

func (r *Renderer) block(block value.Value) string {
	kind := block.Get("type").String()
	data := block.Get(kind)
	html, isKnown := r.content(kind, data, block)
	if !isKnown {
		return "<!-- Unsupported block: " + escape(kind) + " -->"
	}
	if html == "" {
		return ""
	}
	class := "notion-block notion-" + kind
	if color := data.Get("color").Or("default"); color != "default" {
		class += " notion-color-" + color
	}
	id := "notion-block-" + block.Get("id").String()
	if strings.HasPrefix(kind, "heading_") {
		// Site generators give headings other IDs for a table of contents. The script of the page finds them by this class.
		class += " " + id
	}
	return addAttributes(html, id, class)
}

var (
	firstTag = regexp.MustCompile(`^<([a-z][a-z0-9]*)((?:\s[^>]*)?)>`)
	classes  = regexp.MustCompile(` class="([^"]*)"`)
)

// addAttributes puts the anchor and the classes on the outermost tag.
func addAttributes(html, id, class string) string {
	match := firstTag.FindStringSubmatch(html)
	if match == nil {
		return html
	}
	id, class = escape(id), escape(class)
	attributes := match[2]
	if at := classes.FindStringSubmatchIndex(attributes); at != nil {
		attributes = attributes[:at[3]] + " " + class + attributes[at[3]:]
	} else {
		attributes = ` class="` + class + `"` + attributes
	}
	return "<" + match[1] + ` id="` + id + `"` + attributes + ">" + html[len(match[0]):]
}

func (r *Renderer) children(block value.Value) string { return r.render(block.Get("children").List()) }

func (r *Renderer) caption(data value.Value) string {
	if caption := r.richText(data.Get("caption")); caption != "" {
		return `<div class="notion-caption">` + caption + `</div>`
	}
	return ""
}

var address = regexp.MustCompile(`(?im)^(\s*https?:)//(\S+[ \t\r]*)$`)

func (r *Renderer) content(kind string, data, block value.Value) (html string, isKnown bool) {
	text := func() string { return r.richText(data.Get("rich_text")) }
	hasChildren := len(block.Get("children").List()) > 0
	switch kind {
	case "paragraph":
		content := text()
		if content == "" {
			content = "&nbsp;"
		}
		html = "<p>" + content + "</p>"
		if children := r.children(block); children != "" {
			html += `<div class="notion-indent">` + children + `</div>`
		}
	case "heading_1", "heading_2", "heading_3", "heading_4":
		level := kind[len(kind)-1:]
		html = "<h" + level + ">" + text() + "</h" + level + ">"
		if hasChildren {
			html = `<details class="notion-toggle"><summary>` + html + `</summary>` + r.children(block) + `</details>`
		}
	case "bulleted_list_item", "numbered_list_item":
		html = "<li>" + text() + r.children(block) + "</li>"
	case "to_do":
		checked := ""
		if data.Get("checked").Bool() {
			checked = " checked"
		}
		html = `<li><label><input type="checkbox"` + checked + ` disabled><span class="notion-to-do-text">` + text() + `</span></label>` + r.children(block) + `</li>`
	case "toggle":
		html = `<details class="notion-toggle"><summary>` + text() + `</summary>` + r.children(block) + `</details>`
	case "quote":
		html = "<blockquote><p>" + text() + "</p>" + r.children(block) + "</blockquote>"
	case "callout":
		html = `<div class="notion-callout">`
		if icon := r.icon(data.Get("icon")); icon != "" {
			html += `<span class="notion-callout-icon">` + icon + `</span>`
		}
		html += `<div class="notion-callout-content">`
		if content := text(); content != "" {
			html += "<p>" + content + "</p>"
		}
		html += r.children(block) + `</div></div>`
	case "code":
		html = r.code(data)
	case "equation":
		html = equation(data.Get("expression").String(), true)
	case "divider":
		html = "<hr>"
	case "table":
		html = r.simpleTable(data, block)
	case "column_list":
		html = `<div class="notion-column-list">` + r.children(block) + `</div>`
	case "column":
		width := 1.0
		if ratio := data.Get("width_ratio"); ratio.IsSet() {
			width = ratio.Float()
		}
		html = `<div class="notion-column" style="flex-grow: ` + rounded(100*width, 0) + `">` + r.children(block) + `</div>`
	case "synced_block":
		if children := r.children(block); children != "" {
			html = "<div>" + children + "</div>"
		}
	case "template":
		html = `<div class="notion-template"><div class="notion-template-label">` + text() + `</div>` + r.children(block) + `</div>`
	case "tab":
		html = r.tabBlock(block)
	case "meeting_notes", "transcription":
		title := data.Get("title")
		if !title.IsSet() {
			title = data.Get("rich_text")
		}
		html = `<section class="notion-meeting-notes">`
		if content := r.richText(title); content != "" {
			html += `<h4 class="notion-meeting-notes-title">` + content + `</h4>`
		}
		html += r.children(block) + `</section>`
	case "unsupported":
		html = unsupported(data.Get("block_type").Or("unknown"))
	case "custom_block", "custom_page":
		html = unsupported(kind)
	case "table_of_contents":
		html = r.tableOfContents()
	case "breadcrumb":
		html = `<nav class="notion-breadcrumb" aria-label="` + escape(r.language.text("Breadcrumbs")) + `">` + Breadcrumbs(r.site.Trail(r.page)) + `</nav>`
	case "child_page":
		html = `<div class="notion-child-page">` + r.link("https://www.notion.so/"+notion.Normalize(block.Get("id").String()), escape(data.Get("title").String())) + `</div>`
	case "link_to_page":
		html = r.linkToPage(data)
	case "child_database":
		html = r.database(block.Get("id").String(), data.Get("title").String())
	default:
		return r.media(kind, data)
	}
	return html, true
}

func (r *Renderer) code(data value.Value) string {
	language := strings.ToLower(data.Get("language").Or("text"))
	code := PlainText(data.Get("rich_text"))
	if language == "mermaid" {
		// Notion's typography turns "-->" into a dash plus ">".
		code = escape(strings.NewReplacer("–>", "-->", "—>", "-->").Replace(strings.TrimSpace(code)))
		return `<pre class="mermaid" data-original-code="` + code + `">` + code + `</pre>` + r.caption(data)
	}
	code = strings.ReplaceAll(escape(code), "[", "&#91;")
	code = address.ReplaceAllString(code, "$1&#47;&#47;$2")
	return `<pre><code class="language-` + escape(codeLanguage(language)) + `">` + code + `</code></pre>` + r.caption(data)
}

func codeLanguage(name string) string {
	return strings.NewReplacer(" ", "-", "#", "sharp", "+", "p").Replace(name)
}

type cell struct{ row, column int }

func (r *Renderer) simpleTable(data, block value.Value) string {
	columnHeader, rowHeader := data.Get("has_column_header").Bool(), data.Get("has_row_header").Bool()
	areas := map[cell]value.Value{}
	covered := map[cell]bool{}
	hasHead := columnHeader
	for _, area := range data.Get("merged_cells").List() {
		row, column := area.Get("row_index").Int(), area.Get("column_index").Int()
		rows, columns := area.Get("row_span").Int(), area.Get("column_span").Int()
		areas[cell{row, column}] = area
		if row == 0 && rows > 1 {
			hasHead = false // A cell cannot reach from the head into the body.
		}
		for y := row; y < row+rows; y++ {
			for x := column; x < column+columns; x++ {
				covered[cell{y, x}] = true
			}
		}
	}
	var rows []string
	for y, row := range block.Get("children").List() {
		cells := ""
		for x, content := range row.Get("table_row", "cells").List() {
			area, isMerged := areas[cell{y, x}]
			if !isMerged && covered[cell{y, x}] {
				continue
			}
			spans := ""
			if span := area.Get("row_span").Int(); span > 1 {
				spans += ` rowspan="` + strconv.Itoa(span) + `"`
			}
			if span := area.Get("column_span").Int(); span > 1 {
				spans += ` colspan="` + strconv.Itoa(span) + `"`
			}
			switch {
			case columnHeader && y == 0:
				cells += `<th scope="col"` + spans + `>` + r.richText(content) + `</th>`
			case rowHeader && x == 0:
				cells += `<th scope="row"` + spans + `>` + r.richText(content) + `</th>`
			default:
				cells += `<td` + spans + `>` + r.richText(content) + `</td>`
			}
		}
		rows = append(rows, `<tr id="notion-block-`+escape(row.Get("id").String())+`">`+cells+`</tr>`)
	}
	if len(rows) == 0 {
		return ""
	}
	html := `<div class="notion-table-wrap"><table class="notion-table">`
	if hasHead {
		html += "<thead>" + rows[0] + "</thead>"
		rows = rows[1:]
	}
	if len(rows) > 0 {
		html += "<tbody>" + strings.Join(rows, "") + "</tbody>"
	}
	return html + "</table></div>"
}

type tab struct{ id, title, content string } // Title and content are HTML.

// tabBlock renders tabs. Each child paragraph is one: its text is the title, its children are the content.
func (r *Renderer) tabBlock(block value.Value) string {
	var tabs []tab
	for _, child := range block.Get("children").List() {
		data := child.Get(child.Get("type").String())
		title := r.richText(data.Get("rich_text"))
		if icon := r.icon(data.Get("icon")); icon != "" {
			title = `<span class="notion-icon">` + icon + `</span>` + title
		}
		tabs = append(tabs, tab{"notion-block-" + child.Get("id").String(), title, r.children(child)})
	}
	if len(tabs) == 0 {
		return ""
	}
	return tabsHTML(tabs)
}

// tabsHTML puts sections below each other. The script of the page turns them into tabs.
func tabsHTML(tabs []tab) string {
	html := `<div class="notion-tabs">`
	for _, tab := range tabs {
		html += `<section class="notion-panel"`
		if tab.id != "" {
			html += ` id="` + escape(tab.id) + `"`
		}
		html += `><div class="notion-tab-title">` + tab.title + `</div>` + tab.content + `</section>`
	}
	return html + `</div>`
}

func unsupported(kind string) string {
	kind = escape(kind)
	return `<div class="notion-unsupported" data-notion-block-type="` + kind + `"><!-- Unsupported Notion block: ` + kind + ` --></div>`
}

// ---------- Navigation

func (r *Renderer) tableOfContents() string {
	items := ""
	first := 0
	for _, heading := range r.headings {
		if first == 0 || heading.level < first {
			first = heading.level
		}
	}
	for _, heading := range r.headings {
		items += fmt.Sprintf(`<li class="notion-toc-level-%d"><a href="#notion-block-%s">%s</a></li>`, heading.level-first+1, escape(heading.id), escape(heading.text))
	}
	if items != "" {
		items = "<ul>" + items + "</ul>"
	}
	return `<nav class="notion-table-of-contents" aria-label="` + escape(r.language.text("Table of contents")) + `">` + items + `</nav>`
}

// Breadcrumbs writes the way from the top to a page.
func Breadcrumbs(trail []Crumb) string {
	var items []string
	for index, crumb := range trail {
		if index == len(trail)-1 {
			items = append(items, `<span aria-current="page">`+escape(crumb.Title)+`</span>`)
		} else {
			items = append(items, `<a href="`+escapeURL(crumb.Address)+`">`+escape(crumb.Title)+`</a>`)
		}
	}
	return strings.Join(items, `<span class="notion-breadcrumb-separator" aria-hidden="true">/</span>`)
}

func (r *Renderer) linkToPage(data value.Value) string {
	isDatabase := !data.Get("page_id").IsSet()
	id := data.Get("page_id").Or(data.Get("database_id").String())
	if id == "" {
		return ""
	}
	title := r.linkedTitle(id, isDatabase)
	if title == "" {
		title = r.language.text("View in Notion")
	}
	return r.pageLink("https://www.notion.so/"+notion.Normalize(id), title)
}

func (r *Renderer) pageLink(address, title string) string {
	return `<div class="notion-link-to-page">` + r.link(address, escape(title)) + `</div>`
}

// linkedTitle is empty if the page or database is not shared with the integration.
func (r *Renderer) linkedTitle(id string, isDatabase bool) string {
	if title, _ := r.site.Page(notion.Normalize(id)); title != "" {
		return title
	}
	var found value.Value
	var err error
	if isDatabase {
		if found, err = r.client.Database(r.ctx, id); err == nil {
			return PlainText(found.Get("title"))
		}
	} else if found, err = r.client.Page(r.ctx, id); err == nil {
		return PageTitle(found)
	}
	// The ID can also belong to something else, for example to a database instead of a page.
	if !notion.IsInaccessible(err) && !notion.IsWrongKind(err) {
		check(err)
	}
	return ""
}

// PageTitle reads the title of a page.
func PageTitle(page value.Value) string {
	for _, name := range page.Get("properties").Keys() {
		if title := page.Get("properties", name, "title"); title.IsSet() {
			return PlainText(title)
		}
	}
	return ""
}

// card shows a linked website, or a page of the same workspace, which has no preview without signing in.
func (r *Renderer) card(address string) string {
	page, _ := notion.ParseLink(address)
	title := ""
	if page != "" {
		title, _ = r.site.Page(page)
		if title == "" && notion.IsWorkspaceLink(address) {
			title = r.linkedTitle(page, parseURL(address).Query().Has("v"))
		}
	}
	if title != "" {
		return r.pageLink(address, title)
	}
	preview := r.site.Preview(r.ctx, address)
	if preview.Title == "" {
		preview.Title = address
	}
	html := `<a class="notion-embed-card notion-embed-fallback" href="` + escapeURL(address) + `" target="_blank" rel="noopener noreferrer"><span class="notion-embed-card-body"><strong>` + escape(preview.Title) + `</strong>`
	if preview.Description != "" {
		html += `<span class="notion-embed-card-description">` + escape(preview.Description) + `</span>`
	}
	html += `<span class="notion-embed-card-url">` + escape(strings.TrimPrefix(hostname(address), "www.")) + `</span></span>`
	if preview.Image != "" {
		html += `<img class="notion-embed-card-cover" src="` + escapeURL(preview.Image) + `" alt="" loading="lazy">`
	}
	return html + `</a>`
}

// ---------- Media

func (r *Renderer) icon(icon value.Value) string {
	if emoji := icon.Get("emoji"); emoji.IsSet() {
		return escape(emoji.String())
	}
	address := icon.Get("external", "url").Or(icon.Get("file", "url").Or(icon.Get("custom_emoji", "url").String()))
	if name := icon.Get("icon", "name"); name.IsSet() {
		address = "https://www.notion.so/icons/" + url.PathEscape(name.String()+"_"+icon.Get("icon", "color").Or("gray")) + ".svg"
	}
	if address == "" {
		return ""
	}
	return `<img class="notion-emoji" src="` + escapeURL(r.file(address, "", "", "image")) + `" alt="">`
}

func (r *Renderer) media(kind string, data value.Value) (html string, isKnown bool) {
	source := data.Get("type").Or("external")
	address := data.Get(source, "url").String()
	isHosted := source != "external"
	local := func(name, kind string) string {
		if isHosted {
			return escapeURL(r.file(address, name, "", kind))
		}
		return escapeURL(address)
	}
	switch kind {
	case "bookmark", "link_preview", "embed":
		address = data.Get("url").String()
	case "image", "video", "audio", "file", "pdf":
	default:
		return "", false
	}
	if address == "" {
		return "", true
	}
	switch kind {
	case "image":
		alt := PlainText(data.Get("caption"))
		html = `<figure class="wp-block-image"><img src="` + escapeURL(r.file(address, "", alt, "image")) + `" alt="` + escape(alt) + `">`
		if caption := r.richText(data.Get("caption")); caption != "" {
			html += `<figcaption class="wp-element-caption">` + caption + `</figcaption>`
		}
		html += `</figure>`
	case "video":
		player := r.videoPlayer(address)
		if player == "" {
			if !isHosted && kinds[extension(address)] != "video" {
				return r.embed(address, data), true // The page of a video, not a file.
			}
			player = `<video controls><source src="` + local("", "video") + `">` + escape(r.language.text("Your browser cannot play this video.")) + `</video>`
		}
		html = `<div class="notion-video">` + player + r.caption(data) + `</div>`
	case "audio":
		html = `<div class="notion-audio"><audio controls preload="metadata" src="` + local("", "audio") + `">` + escape(r.language.text("Your browser cannot play this audio.")) + `</audio>` + r.caption(data) + `</div>`
	case "file":
		name := data.Get("name").String()
		if name == "" {
			name = baseName(address)
		}
		link := local(name, "file")
		if name == "" {
			name = r.language.text("Download file")
		}
		html = `<div class="notion-file"><a href="` + link + `" download><span class="notion-file-name">` + escape(name) + `</span></a>` + r.caption(data) + `</div>`
	case "pdf":
		name := baseName(address)
		if isHosted {
			address = r.file(address, name, "", "pdf")
		}
		html = `<div class="notion-pdf">`
		if r.mayFrame(address) {
			html += `<iframe class="notion-pdf-frame" src="` + escapeURL(address) + `" title="` + escape(name) + `" loading="lazy"></iframe>`
		}
		html += `<div class="notion-pdf-fallback">` + outside(address, escape(r.language.text("View PDF document"))) + `</div>` + r.caption(data) + `</div>`
	case "bookmark":
		html = `<div class="notion-bookmark">` + r.card(address) + r.caption(data) + `</div>`
	case "link_preview":
		html = `<div class="notion-link-preview">` + r.card(address) + `</div>`
	case "embed":
		html = r.embed(address, data)
	}
	return html, true
}

func (r *Renderer) embed(address string, data value.Value) string {
	if notion.IsUploaded(address) {
		return r.uploadedEmbed(address, data)
	}
	content := r.videoPlayer(address)
	if content == "" && r.mayFrame(address) && r.site.CanFrame(r.ctx, address) {
		content = `<iframe src="` + escapeURL(address) + `" title="` + escape(hostname(address)) + `" width="100%" height="500" loading="lazy" referrerpolicy="strict-origin-when-cross-origin"></iframe>`
	}
	if content == "" {
		content = r.card(address)
	}
	return `<div class="notion-embed">` + content + r.caption(data) + `</div>`
}

// uploadedEmbed shows a file dropped into an embed: HTML runs in a frame without access to the site, everything else appears like its own block.
func (r *Renderer) uploadedEmbed(address string, data value.Value) string {
	kind := kinds[extension(address)]
	if kind == "html" {
		source, err := r.site.HTML(r.ctx, address)
		check(err)
		if source == "" {
			return ""
		}
		source = strings.NewReplacer("\r", "", "\n", "&#10;", "[", "&#91;").Replace(escape(source))
		return `<div class="notion-embed notion-html"><iframe sandbox="allow-scripts allow-popups allow-forms" srcdoc="` + source + `" title="` + escape(r.language.text("Embedded content")) + `" width="100%" height="500" loading="lazy"></iframe>` + r.caption(data) + `</div>`
	}
	if kind == "" {
		kind = "file"
	}
	html, _ := r.media(kind, value.Object("type", "file", "file", value.Object("url", address), "caption", data.Get("caption"), "name", data.Get("name")))
	return html
}

// mayFrame tells whether the configuration allows a website in a frame. Files of the site itself always are.
func (r *Renderer) mayFrame(address string) bool {
	name := hostname(address)
	if name == "" {
		return strings.HasPrefix(address, "/")
	}
	for _, allowed := range r.options.Frames {
		if allowed == "*" || strings.EqualFold(allowed, name) {
			return true
		}
	}
	return false
}

var (
	youtubePath = regexp.MustCompile(`^/(?:embed/|shorts/|live/|v/)?`)
	youtubeID   = regexp.MustCompile(`^[\w-]{11}$`)
	vimeoPath   = regexp.MustCompile(`/(\d+)(?:/([0-9a-f]+))?/?$`)
	bilibiliID  = regexp.MustCompile(`(?i)^/video/(BV\w+)`)
	number      = regexp.MustCompile(`^\d+`)
)

// videoPlayer is the player of a known video platform, or empty.
func (r *Renderer) videoPlayer(address string) string {
	parsed := parseURL(address)
	query := parsed.Query()
	player := ""
	switch strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www."), "m.") {
	case "youtu.be", "youtube.com", "youtube-nocookie.com":
		id := query.Get("v")
		if id == "" {
			id = youtubePath.ReplaceAllString(parsed.Path, "")
		}
		if youtubeID.MatchString(id) {
			player = "https://www.youtube.com/embed/" + id
			start := query.Get("t")
			if start == "" {
				start = query.Get("start")
			}
			if seconds, _ := strconv.Atoi(number.FindString(start)); seconds > 0 {
				player += "?start=" + strconv.Itoa(seconds)
			}
		}
	case "vimeo.com", "player.vimeo.com":
		if match := vimeoPath.FindStringSubmatch(parsed.Path); match != nil {
			player = "https://player.vimeo.com/video/" + match[1]
			if match[2] != "" {
				player += "?h=" + match[2]
			}
		}
	case "bilibili.com":
		if match := bilibiliID.FindStringSubmatch(parsed.Path); match != nil {
			part, _ := strconv.Atoi(query.Get("p"))
			player = "https://player.bilibili.com/player.html?bvid=" + match[1] + "&page=" + strconv.Itoa(max(1, part)) + "&autoplay=0"
		}
	}
	if player == "" || !r.mayFrame(player) {
		return ""
	}
	return `<iframe class="notion-player" src="` + escapeURL(player) + `" title="` + escape(r.language.text("Video player")) + `" width="560" height="315" loading="lazy" allow="encrypted-media; fullscreen; picture-in-picture" allowfullscreen></iframe>`
}
