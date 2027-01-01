package render

import (
	"bytes"
	"context"
	"html"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	gfm "github.com/yuin/goldmark/extension"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

var parser = goldmark.New(goldmark.WithExtensions(gfm.GFM, gfm.Footnote, gfm.DefinitionList), goldmark.WithRendererOptions(goldmarkhtml.WithUnsafe()))

func toHTML(t *testing.T, markdown string) string {
	t.Helper()
	var out bytes.Buffer
	if err := parser.Convert([]byte(markdown), &out); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out.String())
}

func part(text string, annotations ...string) value.Value {
	marks := value.Object()
	for _, name := range annotations {
		marks = marks.With(name, value.Of(true))
	}
	return value.Object("type", "text", "plain_text", text, "annotations", marks)
}

func block(kind string, pairs ...any) value.Value {
	return value.Object("id", "a0000000-0000-4000-8000-000000000001", "type", kind, kind, value.Object(pairs...))
}

func rich(parts ...value.Value) value.Value { return value.Of(parts) }

func markdownOf(t *testing.T, blocks ...value.Value) (string, bool) {
	t.Helper()
	r := New(context.Background(), nil, emptySite{&recording{}}, Options{}, "page", blocks)
	text, hasHTML, err := r.Markdown(blocks, Dialect{Tasks: true, Shortcodes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return text, hasHTML
}

func TestMarkdown(t *testing.T) {
	text := func(kind, text string) value.Value { return block(kind, "rich_text", rich(part(text))) }
	item := func(words string, children ...value.Value) value.Value {
		return text("bulleted_list_item", words).With("children", value.Of(children))
	}
	tests := []struct {
		name   string
		blocks []value.Value
		want   string
	}{
		{"marks", []value.Value{block("paragraph", "rich_text", rich(part("a "), part("bold ", "bold"), part("both", "bold", "italic"), part("x", "strikethrough"), part("y", "underline")))}, "a **bold** ***both***<del>x</del><u>y</u>"},
		{"neighbours", []value.Value{block("paragraph", "rich_text", rich(part("a", "bold"), part("b", "italic")))}, "**a**<em>b</em>"},
		{"punctuation at the edge", []value.Value{block("paragraph", "rich_text", rich(part("中文"), part("“引号”", "bold"), part("中文")))}, "中文<strong>“引号”</strong>中文"},
		{"letters that mean something", []value.Value{text("paragraph", "# no *heading* [x](y) <b> &amp; {{< x >}} 1|2")}, `\# no \*heading\* \[x\](y) \<b\> &amp;amp; \{\{\< x \>}} 1\|2`},
		{"number at the start", []value.Value{text("paragraph", "2026. A year")}, `2026\. A year`},
		{"code with ticks", []value.Value{block("paragraph", "rich_text", rich(part("a`b", "code")))}, "``a`b``"},
		{"heading", []value.Value{text("heading_2", "Title #")}, `## Title \#`},
		{"lists", []value.Value{item("one", item("below")), item("two"), text("numbered_list_item", "first"), block("to_do", "rich_text", rich(part("done")), "checked", true)}, "- one\n  - below\n- two\n\n1. first\n\n* [x] done"},
		{"code", []value.Value{block("code", "rich_text", rich(part("a\n```\nb")), "language", "c++")}, "````cpp\na\n```\nb\n````"},
		{"quote", []value.Value{text("quote", "one\ntwo").With("children", value.Of([]value.Value{text("paragraph", "three")}))}, "> one<br>two\n>\n> three"},
		{"image", []value.Value{block("image", "type", "external", "external", value.Object("url", "https://a.example/b (1).png"))}, "![](https://a.example/b%20%281%29.png)"},
		{"table", []value.Value{block("table", "has_column_header", true).With("children", value.Of([]value.Value{
			block("table_row", "cells", []value.Value{rich(part("A")), rich(part("B"))}), block("table_row", "cells", []value.Value{rich(part("1|2")), rich()}),
		}))}, "| A | B |\n| --- | --- |\n| 1\\\\|2 |  |"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, _ := markdownOf(t, test.blocks...)
			if strings.TrimSpace(got) != test.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, test.want)
			}
		})
	}
}

func TestShortcodesInCodeStayCode(t *testing.T) {
	got, hasHTML := markdownOf(t, block("code", "rich_text", rich(part("{{< figure >}}\n\nx")), "language", "html"))
	if !hasHTML || strings.Contains(got, "{{<") || strings.Count(strings.TrimSpace(got), "\n") != 0 {
		t.Errorf("got: %s", got)
	}
}

func TestAnchorsOnlyWhereLinked(t *testing.T) {
	heading := block("heading_2", "rich_text", rich(part("Title")))
	if got, _ := markdownOf(t, heading); got != "## Title\n" {
		t.Errorf("got: %s", got)
	}
	link := block("paragraph", "rich_text", rich(part("go").With("href", value.Of("/"+strings.Repeat("ab", 16)+"#a0000000000040008000000000000001"))))
	got, _ := markdownOf(t, heading, link)
	want := "<div id=\"notion-block-a0000000-0000-4000-8000-000000000001\"></div>\n\n## Title\n\n"
	if !strings.HasPrefix(got, want) || !strings.Contains(got, "[go](#notion-block-a0000000-0000-4000-8000-000000000001)") {
		t.Errorf("got: %s", got)
	}
}

var anyTag = regexp.MustCompile(`<[^>]*>`)

// Whatever people write in Notion, readers must see exactly that.
func TestTextSurvivesMarkdown(t *testing.T) {
	pieces := strings.Split("a|b|中|é|1| |*|**|_|__|`|``|~|~~|[|]|(|)|<|>|&|&amp;|#|##|+|-|--|=|.|!|!["+"|\\|{|}|{{|:|::|:smile:|\"|'|/|^|[^1]|$|@|http://a.example/|1.|1)|<b>|<!--|]:|%|,", "|")
	pieces = append(pieces, "|")
	random := rand.New(rand.NewPCG(1, 2))
	word := func() string {
		text := ""
		for range 1 + random.IntN(6) {
			text += pieces[random.IntN(len(pieces))]
		}
		return text
	}
	marks := []string{"bold", "italic", "strikethrough", "underline", "code"}
	clean := func(text string) string { return strings.Join(strings.Fields(text), " ") }
	for range 2000 {
		var parts []value.Value
		want := ""
		for range 1 + random.IntN(4) {
			text := word()
			want += text
			var chosen []string
			for _, mark := range marks {
				if random.IntN(6) == 0 {
					chosen = append(chosen, mark)
				}
			}
			parts = append(parts, part(text, chosen...))
		}
		for _, kind := range []string{"paragraph", "heading_2", "bulleted_list_item", "quote"} {
			markdown, _ := markdownOf(t, block(kind, "rich_text", rich(parts...)))
			got := clean(html.UnescapeString(anyTag.ReplaceAllString(toHTML(t, markdown), "")))
			if strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(clean(want), " ", "") {
				t.Fatalf("%s\ntext:     %s\nmarkdown: %s\nread as:  %s", kind, want, markdown, got)
			}
		}
	}
}

func TestCards(t *testing.T) {
	blocks, err := value.Parse([]byte(`[
		{"id":"a","type":"paragraph","paragraph":{"rich_text":[{"type":"text","plain_text":"plain","annotations":{"bold":true}}]}},
		{"id":"b","type":"code","code":{"language":"go","rich_text":[{"type":"text","plain_text":"x < y"}]}},
		{"id":"c","type":"code","code":{"language":"mermaid","rich_text":[{"type":"text","plain_text":"graph LR"}]}},
		{"id":"d","type":"equation","equation":{"expression":"x"}},
		{"id":"e","type":"paragraph","paragraph":{"rich_text":[{"type":"text","plain_text":"end"}]}}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	html, hasHTML, err := New(t.Context(), nil, emptySite{}, Options{}, "", blocks.List()).Cards(blocks.List(), nil)
	if err != nil || !hasHTML {
		t.Fatal(err, hasHTML)
	}
	plain, rest, _ := strings.Cut(html, "<!--kg-card-begin: html-->")
	card, end, _ := strings.Cut(rest, "<!--kg-card-end: html-->")
	if !strings.Contains(plain, "<p><strong>plain</strong></p>") || !strings.Contains(plain, "x &lt; y") {
		t.Errorf("plain: %s", plain)
	}
	if !strings.Contains(card, `class="mermaid`) || !strings.Contains(card, "notion-equation") || strings.TrimSpace(end) != "<p>end</p>" {
		t.Errorf("card: %s\nend: %s", card, end)
	}
}
