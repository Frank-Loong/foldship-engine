package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/output"
)

type object = map[string]any

// workspace is a small Notion. Tests change its pages between two syncs.
type workspace struct {
	*httptest.Server
	t       *testing.T
	lock    gosync.Mutex
	pages   map[string]object
	blocks  map[string][]object
	listed  []string
	hidden  map[string]int // Status by path, for things that are not shared or broken.
	written []object       // What Ghost or WordPress received.
}

const database = "d0000000000040008000000000000000"

func id(number int) string { return fmt.Sprintf("a%031x", number) }

func rich(text string) []object {
	return []object{{"type": "text", "plain_text": text, "annotations": object{}}}
}

func paragraph(number int, text, href string) object {
	part := rich(text)
	if href != "" {
		part[0]["href"] = href
	}
	return object{"id": notion.Hyphenate(id(number)), "type": "paragraph", "has_children": false, "paragraph": object{"rich_text": part}}
}

func heading(number int, text string) object {
	return object{"id": notion.Hyphenate(id(number)), "type": "heading_2", "has_children": false, "heading_2": object{"rich_text": rich(text)}}
}

func newWorkspace(t *testing.T) *workspace {
	w := &workspace{t: t, pages: map[string]object{}, blocks: map[string][]object{}, hidden: map[string]int{}}
	w.Server = httptest.NewServer(http.HandlerFunc(w.serve))
	t.Cleanup(w.Close)
	return w
}

func (w *workspace) serve(out http.ResponseWriter, request *http.Request) {
	w.lock.Lock()
	defer w.lock.Unlock()
	path := strings.ReplaceAll(strings.TrimPrefix(request.URL.Path, "/"), "-", "")
	answer := func(status int, body any) {
		out.Header().Set("Content-Type", "application/json")
		out.WriteHeader(status)
		_ = json.NewEncoder(out).Encode(body)
	}
	parts := strings.Split(path, "/")
	if status := w.hidden[path]; status != 0 {
		answer(status, object{"message": "no"})
		return
	}
	switch parts[0] {
	case "databases":
		results := []object{}
		for _, id := range w.listed {
			if page := w.pages[id]; page["in_trash"] != true {
				results = append(results, page)
			}
		}
		answer(200, object{"results": results, "has_more": false})
	case "pages":
		if page := w.pages[parts[1]]; page != nil {
			answer(200, page)
			return
		}
		answer(404, object{"message": "Could not find page"})
	case "blocks":
		blocks := w.blocks[parts[1]]
		if blocks == nil {
			blocks = []object{}
		}
		answer(200, object{"results": blocks, "has_more": false})
	case "file":
		_, _ = io.WriteString(out, "data of "+parts[1])
	default:
		w.t.Errorf("unexpected request: %s %s", request.Method, request.URL)
		answer(400, object{})
	}
}

func (w *workspace) add(number int, title, edited string, blocks ...object) object {
	page := object{"id": notion.Hyphenate(id(number)), "created_time": "2026-01-02T03:04:00.000Z", "last_edited_time": edited, "properties": object{
		"Name":   object{"id": "title", "type": "title", "title": rich(title)},
		"Status": object{"id": "s", "type": "status", "status": object{"name": "Published"}},
	}}
	w.pages[id(number)], w.blocks[id(number)] = page, blocks
	return page
}

func (w *workspace) row(number int, title, edited string, blocks ...object) object {
	w.listed = append(w.listed, id(number))
	return w.add(number, title, edited, blocks...)
}

type run struct {
	Report
	log      string
	requests int
}

func (w *workspace) sync(folder string, options Options) run {
	w.t.Helper()
	result, err := w.trySync(folder, options)
	if err != nil {
		w.t.Fatal(err)
	}
	return result
}

func (w *workspace) trySync(folder string, options Options) (run, error) {
	w.t.Helper()
	c, err := config.Load(filepath.Join(folder, "foldship.toml"))
	if err != nil {
		w.t.Fatal(err)
	}
	out, err := output.New(c, func(string) string { return "id:abcd" })
	if err != nil {
		w.t.Fatal(err)
	}
	client := notion.New("key")
	client.Base, client.Rate = w.URL+"/", 1e6
	var log bytes.Buffer
	report, err := New(c, client, out, &log, options).Run(context.Background())
	return run{report, log.String(), report.Requests}, err
}

func folderWith(t *testing.T, settings string) string {
	folder := t.TempDir()
	text := "[[source]]\ndatabase = \"" + database + "\"\n" + settings
	if err := os.WriteFile(filepath.Join(folder, "foldship.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is missing in:\n%s", part, text)
		}
	}
}

func files(t *testing.T, folder string) string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			name, _ := filepath.Rel(folder, path)
			names = append(names, filepath.ToSlash(name))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(names, " ")
}

const old, newer = "2026-05-01T10:00:00.000Z", "2026-06-01T10:00:00.000Z"

func TestOnlyChangedPagesAreRead(t *testing.T) {
	w := newWorkspace(t)
	w.row(1, "First post", old, paragraph(11, "one", ""))
	w.row(2, "第二篇", old, paragraph(12, "two", ""))
	folder := folderWith(t, "[output]\ntype = \"hugo\"\n")
	if got := w.sync(folder, Options{}); got.Written != 2 || got.Requests != 3 {
		t.Errorf("first sync: %+v", got)
	}
	if got := files(t, folder+"/content/posts"); got != "first-post.md 第二篇.md" {
		t.Errorf("files: %s", got)
	}
	has(t, read(t, folder, "content/posts/first-post.md"), "---\ntitle: \"First post\"\ndate: 2026-01-02T03:04:00.000Z\nlastmod: "+old, "\n---\n\none\n")

	if got := w.sync(folder, Options{}); got.Written != 0 || got.Requests != 1 {
		t.Errorf("nothing changed: %+v", got)
	}
	w.pages[id(1)]["last_edited_time"] = newer
	w.blocks[id(1)] = []object{paragraph(11, "changed", "")}
	if got := w.sync(folder, Options{}); got.Written != 1 || got.Requests != 2 {
		t.Errorf("one changed: %+v", got)
	}
	has(t, read(t, folder, "content/posts/first-post.md"), "\nchanged\n")
	if got := w.sync(folder, Options{Full: true}); got.Written != 0 || got.Requests != 3 {
		t.Errorf("full sync: %+v", got)
	}
}

func TestPagesAreRemovedOnlyWhenNotionConfirms(t *testing.T) {
	w := newWorkspace(t)
	w.row(1, "Deleted", old)
	w.row(2, "Not shared", old)
	w.row(3, "Draft", old)
	w.row(4, "Broken", old)
	folder := folderWith(t, "[output]\ntype = \"hugo\"\n")
	w.sync(folder, Options{})

	w.pages[id(1)]["in_trash"] = true
	w.listed = []string{id(1), id(3)}
	w.hidden["pages/"+id(2)] = 404
	w.hidden["pages/"+id(4)] = 400
	w.pages[id(3)]["properties"].(object)["Status"] = object{"type": "status", "status": object{"name": "Draft"}}
	got := w.sync(folder, Options{})
	if got.Removed != 2 {
		t.Errorf("%+v", got)
	}
	if got := files(t, folder+"/content/posts"); got != "broken.md not-shared.md" {
		t.Errorf("files: %s", got)
	}

	// Without the database, nothing may be removed.
	w.hidden["databases/"+database+"/query"] = 404
	if _, err := w.trySync(folder, Options{}); err == nil {
		t.Error("a database that cannot be read must stop the sync")
	}
	if got := files(t, folder+"/content/posts"); got != "broken.md not-shared.md" {
		t.Errorf("files: %s", got)
	}
}

func TestLinksFollowTheirPages(t *testing.T) {
	w := newWorkspace(t)
	link := "https://www.notion.so/" + id(2) + "#" + id(22)
	w.row(1, "A", old, paragraph(11, "go", link))
	w.row(2, "B", old, paragraph(21, "text", ""), heading(22, "Part"))
	folder := folderWith(t, "[output]\ntype = \"hugo\"\nbase = \"/blog\"\n")
	w.sync(folder, Options{})
	anchor := "notion-block-" + notion.Hyphenate(id(22))
	has(t, read(t, folder, "content/posts/a.md"), "[go](/blog/posts/b/#"+anchor+")")
	has(t, read(t, folder, "content/posts/b.md"), "<div id=\""+anchor+"\"></div>\n\n## Part")
	if got := w.sync(folder, Options{}); got.Requests != 1 {
		t.Errorf("nothing changed: %+v", got)
	}

	// Another address of a page changes the links to it, and nothing else.
	w.pages[id(2)]["properties"].(object)["Slug"] = object{"type": "rich_text", "rich_text": rich("New place")}
	if got := w.sync(folder, Options{}); got.Written != 2 {
		t.Errorf("moved: %+v", got)
	}
	has(t, read(t, folder, "content/posts/a.md"), "(/blog/posts/new-place/#")
	if got := files(t, folder+"/content/posts"); got != "a.md new-place.md" {
		t.Errorf("files: %s", got)
	}

	// The last link is gone, and with it the anchor.
	w.pages[id(1)]["last_edited_time"] = newer
	w.blocks[id(1)] = []object{paragraph(11, "alone", "")}
	w.sync(folder, Options{})
	if text := read(t, folder, "content/posts/new-place.md"); strings.Contains(text, anchor) {
		t.Errorf("the anchor is still there:\n%s", text)
	}
}

func TestATitleDoesNotChangeTheAddress(t *testing.T) {
	w := newWorkspace(t)
	page := w.row(1, "Before", old)
	folder := folderWith(t, "[output]\ntype = \"hugo\"\n")
	w.sync(folder, Options{})
	page["properties"].(object)["Name"].(object)["title"] = rich("After")
	w.sync(folder, Options{})
	has(t, read(t, folder, "content/posts/before.md"), `title: "After"`)
}

func TestSubpages(t *testing.T) {
	w := newWorkspace(t)
	child := object{"id": notion.Hyphenate(id(2)), "type": "child_page", "has_children": true, "child_page": object{"title": "Child"}}
	w.row(1, "Parent", old, child)
	w.add(2, "Child", old, object{"id": id(21), "type": "breadcrumb", "has_children": false, "breadcrumb": object{}})
	folder := folderWith(t, "[output]\ntype = \"hugo\"\n")
	w.sync(folder, Options{})
	if got := files(t, folder+"/content/posts"); got != "parent/child.md parent.md" {
		t.Errorf("files: %s", got)
	}
	has(t, read(t, folder, "content/posts/parent/child.md"), `<a href="/posts/parent/">Parent</a>`, `<span aria-current="page">Child</span>`, `<script src="/notion/foldship.js" defer>`)
	if got := w.sync(folder, Options{}); got.Requests != 2 || got.Written != 0 {
		t.Errorf("nothing changed: %+v", got)
	}

	// While the parent cannot be read, its subpages stay.
	w.pages[id(1)]["last_edited_time"] = newer
	w.hidden["blocks/"+id(1)+"/children"] = 400
	got := w.sync(folder, Options{})
	if len(got.Failed) != 1 || got.Removed != 0 {
		t.Errorf("%+v", got)
	}
	delete(w.hidden, "blocks/"+id(1)+"/children")
	w.blocks[id(1)] = nil
	w.pages[id(2)]["in_trash"] = true
	if got := w.sync(folder, Options{}); got.Removed != 1 {
		t.Errorf("%+v", got)
	}
	if got := files(t, folder+"/content/posts"); got != "parent.md" {
		t.Errorf("files: %s", got)
	}
}

func TestPasswordsAndForeignFiles(t *testing.T) {
	w := newWorkspace(t)
	w.row(1, "Secret", old)["properties"].(object)["Password"] = object{"type": "rich_text", "rich_text": rich("1234")}
	w.row(2, "Mine", old)
	folder := folderWith(t, "[output]\ntype = \"astro\"\n")
	own := filepath.Join(folder, "src/content/blog/mine.md")
	_ = os.MkdirAll(filepath.Dir(own), 0o755)
	_ = os.WriteFile(own, []byte("---\ntitle: My own\n---\n"), 0o600)
	got := w.sync(folder, Options{})
	has(t, got.log, "skipped   Secret", "exists already")
	if got := files(t, folder+"/src/content/blog"); got != "mine.md" {
		t.Errorf("files: %s", got)
	}
	has(t, read(t, own), "My own")
}

func TestDryRunChangesNothing(t *testing.T) {
	w := newWorkspace(t)
	w.row(1, "First post", old)
	folder := folderWith(t, "[output]\ntype = \"vitepress\"\n")
	has(t, w.sync(folder, Options{DryRun: true}).log, "new       First post")
	if got := files(t, folder); got != "foldship.toml" {
		t.Errorf("files: %s", got)
	}
}

func TestNotionIsDown(t *testing.T) {
	w := newWorkspace(t)
	w.row(1, "A", old)
	folder := folderWith(t, "[output]\ntype = \"hugo\"\n")
	w.hidden["databases/"+database+"/query"] = 401
	if _, err := w.trySync(folder, Options{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("error: %v", err)
	}
}
