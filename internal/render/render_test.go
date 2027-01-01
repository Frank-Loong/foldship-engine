package render

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// recording has the requests of the plugin for one page, with the answers.
type recording struct {
	Page      string
	Tabs      bool
	Iframes   string
	Previews  map[string]Preview
	Frames    map[string]bool
	Responses map[string]struct {
		Status int
		Body   value.Value
	}
}

// emptySite publishes nothing but the page itself.
type emptySite struct{ *recording }

func (emptySite) Page(string) (string, string) { return "", "" }
func (emptySite) Target(string, string)        {}
func (emptySite) Trail(string) []Crumb         { return nil }
func (emptySite) File(_ context.Context, address, _, _, _ string) (string, error) {
	return address, nil
}
func (emptySite) HTML(context.Context, string) (string, error) { return "", nil }
func (s emptySite) Preview(_ context.Context, address string) Preview {
	return s.Previews[address]
}
func (s emptySite) CanFrame(_ context.Context, address string) bool { return s.Frames[address] }

// The plugin made the HTML files, see testdata/README.md. The engine must send the same requests and make the same HTML.
func TestSameHTMLAsThePlugin(t *testing.T) {
	for _, name := range []string{"content", "views", "first-view", "layouts", "dates", "groups", "charts"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file, err := os.Open("testdata/" + name + ".json.gz")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			unzipped, err := gzip.NewReader(file)
			if err != nil {
				t.Fatal(err)
			}
			var record recording
			if err := json.NewDecoder(unzipped).Decode(&record); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				body, _ := io.ReadAll(request.Body)
				key := request.Method + " " + strings.TrimPrefix(request.URL.RequestURI(), "/")
				if len(body) > 0 {
					key += " " + string(body)
				}
				answer, isKnown := record.Responses[key]
				if !isKnown {
					t.Errorf("the plugin did not send %s", key)
					answer.Status = http.StatusTeapot
				}
				w.WriteHeader(answer.Status)
				_ = json.NewEncoder(w).Encode(answer.Body)
			}))
			defer server.Close()
			client := notion.New("key")
			client.Base = server.URL + "/"
			client.Rate = 1e6
			blocks, err := client.Blocks(t.Context(), record.Page)
			if err != nil {
				t.Fatal(err)
			}
			zone, err := time.LoadLocation("Asia/Shanghai")
			if err != nil {
				t.Fatal(err)
			}
			options := Options{Zone: zone, TimeFormat: "g:i a", WeekStart: time.Monday, AllViews: record.Tabs, Tiles: Tiles}
			if record.Iframes != "" {
				options.Frames = strings.Split(record.Iframes, ",")
			}
			html, err := New(t.Context(), client, emptySite{&record}, options, record.Page, blocks).HTML(blocks)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile("testdata/" + name + ".html")
			if err != nil {
				t.Fatal(err)
			}
			compare(t, string(want), strings.ReplaceAll(html, "><", ">\n<")+"\n")
		})
	}
}

func compare(t *testing.T, want, got string) {
	t.Helper()
	expected, actual := strings.Split(want, "\n"), strings.Split(got, "\n")
	shown := 0
	for index := range max(len(expected), len(actual)) {
		a, b := "", ""
		if index < len(expected) {
			a = expected[index]
		}
		if index < len(actual) {
			b = actual[index]
		}
		if a != b {
			t.Errorf("line %d\nplugin: %s\nengine: %s", index+1, a, b)
			if shown++; shown == 4 {
				return
			}
		}
	}
}
