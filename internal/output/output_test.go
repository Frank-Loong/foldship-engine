package output

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/page"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

func load(t *testing.T, output string) *config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "foldship.toml")
	text := "[[source]]\ndatabase = \"d0000000000040008000000000000000\"\n[output]\n" + output
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// site answers requests and keeps them.
func site(t *testing.T, answer func(request *http.Request, body value.Value) (int, string)) (string, *[]string) {
	var log []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		data, _ := io.ReadAll(request.Body)
		if request.Method == http.MethodGet && (len(data) > 0 || request.Header.Get("Content-Type") != "") {
			t.Errorf("a GET request with a body: %s", data)
		}
		body, _ := value.Parse(data)
		log = append(log, request.Method+" "+request.URL.RequestURI())
		status, text := answer(request, body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(server.Close)
	return server.URL, &log
}

func open(t *testing.T, c *config.Config, secret string) Output {
	t.Helper()
	out, err := New(c, func(string) string { return secret })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func document() Document {
	return Document{Page: &page.Page{ID: "a1", Title: "A title", Date: "2026-01-02", Tags: []string{"x"}, Categories: []string{"c"}, Description: strings.Repeat("字", 400)}, Path: "up/a-title", Content: "<p>x</p>", HasHTML: true}
}

func TestGhost(t *testing.T) {
	var post value.Value
	url, log := site(t, func(request *http.Request, body value.Value) (int, string) {
		token := strings.TrimPrefix(request.Header.Get("Authorization"), "Ghost ")
		parts := strings.Split(token, ".")
		mac := hmac.New(sha256.New, []byte{0xab, 0xcd})
		mac.Write([]byte(parts[0] + "." + parts[1]))
		if parts[2] != base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) {
			t.Error("the signature is wrong")
		}
		if request.Method == http.MethodGet {
			return 200, `{"posts":[{"id":"7","updated_at":"then","status":"published"}]}`
		}
		post = body.Get("posts").List()[0]
		return 200, `{"posts":[{"id":"7","url":"https://example.com/a-title/"}]}`
	})
	out := open(t, load(t, "type = \"ghost\"\nurl = \""+url+"/\""), "key:abcd")
	place, _, err := out.Write(t.Context(), document(), Place{})
	if err != nil || place != (Place{"7", "https://example.com/a-title/"}) {
		t.Errorf("%+v, %v", place, err)
	}
	if got := post.Get("slug").String() + " " + post.Get("status").String() + " " + post.Get("published_at").String(); got != "a-title published 2026-01-02T00:00:00.000Z" {
		t.Errorf("got %s", got)
	}
	if len([]rune(post.Get("custom_excerpt").String())) != 300 || len(post.Get("tags").List()) != 2 || !strings.Contains(post.Get("codeinjection_head").String(), "<style>") {
		t.Errorf("got %v", post)
	}
	later := document()
	later.Date = time.Now().Add(48 * time.Hour).Format(time.RFC3339)
	if _, _, err = out.Write(t.Context(), later, place); err != nil || post.Get("status").String() != "published" || post.Get("updated_at").String() != "then" {
		t.Errorf("a public post cannot be scheduled: %v, %v", post, err)
	}
	if _, _, err = out.Write(t.Context(), later, Place{}); err != nil || post.Get("status").String() != "scheduled" {
		t.Errorf("a new one can: %v, %v", post, err)
	}
	if err = out.Remove(t.Context(), "a1", place); err != nil || post.Get("status").String() != "draft" {
		t.Errorf("removed posts are drafts: %v, %v", post, err)
	}
	if got := strings.Join(*log, "\n"); !strings.HasPrefix(got, "POST /ghost/api/admin/posts/?source=html\nGET /ghost/api/admin/posts/7/?") {
		t.Errorf("requests:\n%s", got)
	}
}

func TestGhostKey(t *testing.T) {
	c := load(t, "type = \"ghost\"\nurl = \"https://example.com\"")
	for _, key := range []string{"", "abc", "id:", "id:xyz"} {
		if _, err := New(c, func(string) string { return key }); err == nil || (key != "" && strings.Contains(err.Error(), key)) {
			t.Errorf("%q: %v", key, err)
		}
	}
}

func TestWordPress(t *testing.T) {
	status := 404
	url, log := site(t, func(request *http.Request, body value.Value) (int, string) {
		if user, password, _ := request.BasicAuth(); user != "admin" || password != "a b" {
			t.Errorf("signed in as %s", user)
		}
		if request.Method == http.MethodPost && (body.Get("html").String() != "<p>x</p>" || body.Get("page", "id").String() != "a1") {
			t.Errorf("body: %v", body)
		}
		return status, `{"id":5,"url":"https://example.com/?p=5","result":"skipped","message":"Nothing here"}`
	})
	out := open(t, load(t, "type = \"wordpress\"\nuser = \"admin\"\nurl = \""+url+"\""), "a b")
	if err := out.Prepare(t.Context()); err == nil || !strings.Contains(err.Error(), "2.15") {
		t.Errorf("without the plugin: %v", err)
	}
	status = 200
	sent := document()
	sent.Raw = value.Object("id", "a1")
	place, isChanged, err := out.Write(t.Context(), sent, Place{})
	if err != nil || isChanged || place != (Place{"5", "https://example.com/?p=5"}) {
		t.Errorf("%+v, %v, %v", place, isChanged, err)
	}
	if err = out.Remove(t.Context(), "a1", place); err != nil {
		t.Error(err)
	}
	status = 500
	if _, _, err = out.Write(t.Context(), sent, place); err == nil || !strings.Contains(err.Error(), "Nothing here") {
		t.Errorf("%v", err)
	}
	if got := strings.Join(*log, "\n"); !strings.Contains(got, "DELETE /?rest_route=/foldship/v1/ingest/a1") || strings.Count(got, "POST") != 2 {
		t.Errorf("requests:\n%s", got)
	}
}

func TestFrontMatter(t *testing.T) {
	c := load(t, "type = \"hugo\"\nbase = \"/blog\"")
	out := open(t, c, "")
	sent := document()
	sent.Title = "A \"title\": #1\n"
	sent.Description = "---"
	sent.Cover = "/notion/x.png"
	sent.Extra = []page.Extra{{Name: "weight", Value: 3.0}, {Name: "featured", Value: true}, {Name: "authors", Value: []string{"A, B", "C"}}, {Name: "due", Value: page.Date("2026-02-03")}}
	place, isChanged, err := out.Write(t.Context(), sent, Place{})
	if err != nil || !isChanged || place.Address != "/blog/posts/up/a-title/" {
		t.Fatalf("%+v, %v", place, err)
	}
	data, err := os.ReadFile(filepath.Join(c.Folder, "content", "posts", "up", "a-title.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`title: "A \"title\": #1\n"`, `description: "---"`, "date: 2026-01-02\n", "weight: 3\n", "featured: true\n", "due: 2026-02-03\n", `"A, B"`, "notion_id: \"a1\"\n"} {
		if !strings.Contains(string(data), line) {
			t.Errorf("%s is missing in:\n%s", line, data)
		}
	}
	if _, isChanged, err = out.Write(t.Context(), sent, place); err != nil || isChanged {
		t.Errorf("nothing changed: %v, %v", isChanged, err)
	}
	if err = out.Remove(t.Context(), "a1", place); err != nil {
		t.Error(err)
	}
	if _, err = os.Stat(filepath.Join(c.Folder, "content", "posts", "up")); !os.IsNotExist(err) {
		t.Errorf("an empty folder is left: %v", err)
	}
}

func TestRemovalStaysInsideTheFolder(t *testing.T) {
	c := load(t, "type = \"hugo\"")
	own := filepath.Join(c.Folder, "own.md")
	if err := os.WriteFile(own, []byte("---\nnotion_id: \"a1\"\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := open(t, c, "")
	_ = out.Remove(t.Context(), "a1", Place{Remote: "../../own.md"})
	_ = out.Discard("/notion/../../own.md")
	if _, err := os.Stat(own); err != nil {
		t.Error("a file outside the folder is gone")
	}
}
