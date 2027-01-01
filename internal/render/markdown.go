package render

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Dialect says what a site generator understands beyond CommonMark.
type Dialect struct {
	// Tasks are lists with checkboxes, "- [x]".
	Tasks bool
	// Shortcodes are expanded in code blocks, too, as Hugo does.
	Shortcodes bool
	// Base is the folder of the site that the generator adds to the addresses in Markdown.
	Base string
}

// Markdown renders blocks as Markdown. What it cannot express becomes HTML on a single line.
// anchors are the blocks that other pages link to. hasHTML tells whether the page needs the stylesheet and the script.
func (r *Renderer) Markdown(blocks []value.Value, dialect Dialect, anchors []string) (text string, hasHTML bool, err error) {
	defer r.protect(&err)
	m := &markdown{Renderer: r, dialect: dialect}
	text = m.blocks(blocks)

	// The targets of links are only known at the end.
	wanted := map[string]bool{}
	for _, id := range anchors {
		wanted[Anchor(id)] = true
	}
	for _, match := range localLink.FindAllStringSubmatch(text, -1) {
		wanted[match[1]] = true
	}
	text = placeholder.ReplaceAllStringFunc(text, func(mark string) string {
		match := placeholder.FindStringSubmatch(mark)
		switch {
		case !wanted[match[2]]:
			return ""
		case match[1] == "i":
			return `<a id="` + match[2] + `"></a>`
		}
		return `<div id="` + match[2] + `"></div>` + "\n\n"
	})
	return strings.TrimSpace(text) + "\n", m.hasHTML, nil
}

var (
	placeholder = regexp.MustCompile("\x00([bi])([a-z0-9-]+)\x00")
	localLink   = regexp.MustCompile(`(?:\(|href=")#(notion-block-[a-f0-9-]{36})`)
)

type markdown struct {
	*Renderer
	dialect Dialect
	hasHTML bool
}

func (m *markdown) anchor(block value.Value, kind string) string {
	return "\x00" + kind + Anchor(block.Get("id").String()) + "\x00"
}

func (m *markdown) blocks(blocks []value.Value) string {
	var parts []string
	for index := 0; index < len(blocks); {
		kind := blocks[index].Get("type").String()
		end := index + 1
		if lists[kind] != "" {
			for end < len(blocks) && blocks[end].Get("type").String() == kind {
				end++
			}
		}
		if part := m.part(kind, blocks[index:end]); part != "" {
			parts = append(parts, part)
		}
		index = end
	}
	return strings.Join(parts, "\n\n")
}

// part renders one block, or all items of a list.
func (m *markdown) part(kind string, blocks []value.Value) string {
	if lists[kind] != "" {
		if m.isSimpleList(kind, blocks) {
			return m.list(kind, blocks)
		}
	} else if text, ok := m.simple(kind, blocks[0]); ok {
		if text == "" {
			return ""
		}
		return m.anchor(blocks[0], "b") + text
	}
	m.hasHTML = true
	return oneLine(m.render(blocks))
}

// oneLine keeps Markdown from ending a piece of HTML at an empty line.
func oneLine(html string) string {
	return strings.NewReplacer("\r", "", "\n", "&#10;").Replace(html)
}

func hasColor(data value.Value) bool { return data.Get("color").Or("default") != "default" }

func (m *markdown) simple(kind string, block value.Value) (text string, ok bool) {
	data := block.Get(kind)
	if hasColor(data) {
		return "", false
	}
	children := block.Get("children").List()
	switch kind {
	case "paragraph":
		if len(children) > 0 {
			return "", false
		}
		return atStart(m.text(data.Get("rich_text"))), true
	case "heading_1", "heading_2", "heading_3", "heading_4":
		text := m.text(data.Get("rich_text"))
		if len(children) > 0 || text == "" {
			return "", len(children) == 0
		}
		if strings.HasSuffix(text, "#") {
			text = text[:len(text)-1] + `\#`
		}
		return strings.Repeat("#", int(kind[len(kind)-1]-'0')) + " " + text, true
	case "quote":
		text := atStart(m.text(data.Get("rich_text")))
		if len(children) > 0 {
			if !m.areSimple(children) {
				return "", false
			}
			text = join([]string{text, m.blocks(children)}, "\n\n")
		}
		return "> " + strings.ReplaceAll(strings.ReplaceAll(text, "\n", "\n> "), "> \n", ">\n"), true
	case "code":
		return m.fence(data)
	case "divider":
		return "---", true
	case "image":
		if len(data.Get("caption").List()) > 0 {
			return "", false
		}
		source := data.Get(data.Get("type").Or("external"), "url").String()
		if source == "" {
			return "", true
		}
		return "![](" + m.target(m.file(source, "", "", "image")) + ")", true
	case "table":
		return m.pipeTable(data, children)
	}
	return "", false
}

// areSimple tells whether blocks within another one can be Markdown.
func (m *markdown) areSimple(blocks []value.Value) bool {
	for _, block := range blocks {
		kind := block.Get("type").String()
		switch kind {
		case "paragraph", "quote":
			if hasColor(block.Get(kind)) || (kind == "paragraph" && len(block.Get("children").List()) > 0) || !m.areSimple(block.Get("children").List()) {
				return false
			}
		case "bulleted_list_item", "numbered_list_item":
			if !m.isSimpleList(kind, []value.Value{block}) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (m *markdown) isSimpleList(kind string, items []value.Value) bool {
	for _, item := range items {
		if hasColor(item.Get(kind)) || item.Get(kind, "list_format").Or("numbers") != "numbers" || (kind == "to_do" && !m.dialect.Tasks) {
			return false
		}
		for _, child := range item.Get("children").List() {
			childKind := child.Get("type").String()
			if lists[childKind] == "" || !m.isSimpleList(childKind, []value.Value{child}) {
				return false
			}
		}
	}
	return true
}

func (m *markdown) list(kind string, items []value.Value) string {
	number := 1
	if start := items[0].Get(kind, "list_start_index"); start.IsSet() {
		number = start.Int()
	}
	var lines []string
	for index, item := range items {
		marker, indent := "- ", "  "
		switch kind {
		case "numbered_list_item":
			marker = strconv.Itoa(number+index) + ". "
			indent = strings.Repeat(" ", len(marker))
		case "to_do":
			// Another character than that of an ordinary list, which would go on otherwise.
			marker = "* [ ] "
			if item.Get(kind, "checked").Bool() {
				marker = "* [x] "
			}
		}
		text := m.text(item.Get(kind, "rich_text"))
		if kind != "to_do" {
			text = atStart(text)
		}
		line := marker + m.anchor(item, "i") + text
		if children := item.Get("children").List(); len(children) > 0 {
			line += "\n" + indent + strings.ReplaceAll(strings.ReplaceAll(m.blocks(children), "\n\n", "\n"), "\n", "\n"+indent)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

var ticks = regexp.MustCompile("`+")

var fenceNames = map[string]string{"plain text": "text", "c++": "cpp", "c#": "csharp", "f#": "fsharp", "visual basic": "vb", "java/c/c++/c#": "text", "vb.net": "vb", "webassembly": "wasm", "llvm ir": "llvm", "ascii art": "text", "flow": "js"}

func (m *markdown) fence(data value.Value) (text string, ok bool) {
	language := strings.ToLower(data.Get("language").Or("text"))
	code := strings.TrimRight(PlainText(data.Get("rich_text")), "\n")
	hasShortcode := strings.Contains(code, "{{<") || strings.Contains(code, "{{%")
	if language == "mermaid" || len(data.Get("caption").List()) > 0 || (m.dialect.Shortcodes && hasShortcode) {
		return "", false
	}
	if name := fenceNames[language]; name != "" {
		language = name
	}
	fence := "```"
	for _, run := range ticks.FindAllString(code, -1) {
		if len(run) >= len(fence) {
			fence = run + "`"
		}
	}
	return fence + strings.ReplaceAll(language, " ", "-") + "\n" + code + "\n" + fence, true
}

func (m *markdown) pipeTable(data value.Value, rows []value.Value) (text string, ok bool) {
	if !data.Get("has_column_header").Bool() || data.Get("has_row_header").Bool() || data.Get("merged_cells").Bool() || len(rows) == 0 {
		return "", false
	}
	var lines []string
	for index, row := range rows {
		line := "|"
		cells := row.Get("table_row", "cells").List()
		for _, cell := range cells {
			line += " " + strings.ReplaceAll(m.text(cell), "|", `\|`) + " |"
		}
		if index == 0 {
			line = m.anchor(row, "i") + line + "\n|" + strings.Repeat(" --- |", len(cells))
			// An anchor cannot stand before the first cell.
			line = strings.Replace(line, m.anchor(row, "i")+"| ", "| "+m.anchor(row, "i"), 1)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), true
}

// ---------- Text

var (
	special     = regexp.MustCompile("[\\\\`*_\\[\\]<>~{|]")
	entity      = regexp.MustCompile(`&(#?\w+;)`)
	emojiCode   = regexp.MustCompile(`:([\w+-]+:)`)
	bareAddress = regexp.MustCompile(`(?i)(\b(?:https?|ftp))(://)|(\bwww)(\.)`)
	blockStart  = regexp.MustCompile(`^(?:[#+=:-]|\d+[.)])`)
)

// quoted escapes what has a meaning in Markdown.
func quoted(text string) string {
	text = entity.ReplaceAllString(text, "&amp;$1")
	text = special.ReplaceAllString(text, `\$0`)
	text = emojiCode.ReplaceAllString(text, `\:$1`)
	// An address without a link stays one: generators would take the escapes for a part of it.
	text = bareAddress.ReplaceAllString(text, `$1$3\$2$4`)
	return strings.ReplaceAll(text, "\n", "<br>")
}

// atStart escapes what has a meaning only at the start of a line.
func atStart(text string) string {
	text = strings.TrimLeft(text, " \t")
	if mark := blockStart.FindString(text); mark != "" {
		return text[:len(mark)-1] + `\` + text[len(mark)-1:]
	}
	return text
}

// Heading writes plain text for a heading in Markdown.
func Heading(text string) string { return quoted(strings.Join(strings.Fields(text), " ")) }

// target writes the address of a link or an image.
func (m *markdown) target(address string) string {
	if base := m.dialect.Base; base != "" && strings.HasPrefix(address, base+"/") {
		address = address[len(base):]
	}
	address = strings.NewReplacer("&#038;", "&", "&#039;", "%27", "(", "%28", ")", "%29", "*", "%2A").Replace(escapeURL(address))
	if address == "" {
		return "#"
	}
	return address
}

func (m *markdown) text(richText value.Value) string {
	out := ""
	for _, part := range richText.List() {
		out += m.textPart(part, out)
	}
	return strings.TrimSpace(out)
}

// textPart writes a piece of text that follows another one.
func (m *markdown) textPart(part value.Value, before string) string {
	annotations := part.Get("annotations")
	content := ""
	isPlain := false
	switch {
	case part.Get("type").String() == "equation":
		html := equation(part.Get("equation", "expression").String(), false)
		if html == "" {
			return ""
		}
		m.hasHTML = true
		// Markdown goes on between the tags.
		at := strings.Index(html, ">") + 1
		formula := strings.TrimSuffix(html[at:], "</span>")
		content = oneLine(html[:at]) + special.ReplaceAllString(strings.ReplaceAll(formula, "\n", " "), `\$0`) + "</span>"
	case part.Get("mention", "custom_emoji", "url").Bool():
		m.hasHTML = true
		content = m.Renderer.textPart(part)
	default:
		text := m.partText(part)
		if text == "" {
			return ""
		}
		if annotations.Get("code").Bool() {
			content = codeSpan(text)
			if strings.HasSuffix(before, "`") { // Two pieces of code would become one.
				content = "<code>" + quoted(text) + "</code>"
			}
			break
		}
		// Spaces stay outside of the marks.
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			return strings.ReplaceAll(text, "\n", "<br>")
		}
		start := strings.Index(text, trimmed)
		inner := m.marked(part, quoted(trimmed), isWord(trimmed) && !strings.HasSuffix(before, "*") && !strings.HasSuffix(before, "~"))
		return quoted(text[:start]) + inner + quoted(text[start+len(trimmed):])
	}
	return m.marked(part, content, isPlain)
}

// marked adds the formatting. With characters other than letters at the ends, Markdown would not see its marks.
func (m *markdown) marked(part value.Value, content string, useMarks bool) string {
	annotations := part.Get("annotations")
	for _, entry := range []struct{ annotation, mark, tag string }{{"bold", "**", "strong"}, {"italic", "*", "em"}, {"strikethrough", "~~", "del"}, {"underline", "", "u"}} {
		if !annotations.Get(entry.annotation).Bool() {
			continue
		}
		if entry.mark == "~~" && !isWord(content) {
			useMarks = false // It would enclose other marks.
		}
		if useMarks && entry.mark != "" {
			content = entry.mark + content + entry.mark
		} else {
			content = "<" + entry.tag + ">" + content + "</" + entry.tag + ">"
			useMarks = false
		}
	}
	if hasColor(annotations) {
		m.hasHTML = true
		content = `<span class="notion-color-` + escape(annotations.Get("color").String()) + `">` + content + `</span>`
	}
	if href := part.Get("href").Or(part.Get("mention", "link_mention", "href").String()); href != "" {
		return "[" + content + "](" + m.target(m.resolve(href)) + ")"
	}
	return content
}

func isWord(text string) bool {
	isLetter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(text)
	last, _ := utf8.DecodeLastRuneInString(text)
	return isLetter(first) && isLetter(last)
}

func codeSpan(code string) string {
	code = strings.ReplaceAll(code, "\n", " ")
	if strings.TrimSpace(code) == "" {
		return code
	}
	lengths := []int{}
	for _, run := range ticks.FindAllString(code, -1) {
		lengths = append(lengths, len(run))
	}
	count := 1
	for slices.Contains(lengths, count) {
		count++
	}
	fence := strings.Repeat("`", count)
	if strings.HasPrefix(code, "`") || strings.HasSuffix(code, "`") || (strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ")) {
		code = " " + code + " "
	}
	return fence + code + fence
}
