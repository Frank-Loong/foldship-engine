package notion

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

func serve(t *testing.T, handle func(number int, request *http.Request, body string) (status int, answer string)) *Client {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		count++
		body, _ := io.ReadAll(request.Body)
		status, answer := handle(count, request, string(body))
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "0.01")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	client := New("key")
	client.Base, client.Rate = server.URL+"/", 1e6
	return client
}

func TestRetry(t *testing.T) {
	client := serve(t, func(number int, _ *http.Request, _ string) (int, string) {
		if number < 3 {
			return http.StatusTooManyRequests, `{"message":"slow down"}`
		}
		return 200, `{"id":"x"}`
	})
	page, err := client.Page(t.Context(), "x")
	if err != nil || page.Get("id").String() != "x" || client.Requests() != 3 {
		t.Errorf("%v, %v, %d requests", page, err, client.Requests())
	}

	client = serve(t, func(int, *http.Request, string) (int, string) { return 404, `{"message":"gone"}` })
	if _, err := client.Page(t.Context(), "x"); !IsInaccessible(err) || client.Requests() != 1 {
		t.Errorf("%v, %d requests", err, client.Requests())
	}
}

func TestRowsGoOnAfterTheLimitOfAQuery(t *testing.T) {
	client := serve(t, func(number int, _ *http.Request, body string) (int, string) {
		switch number {
		case 1:
			return 200, `{"results":[{"id":"1","last_edited_time":"2026-01-01"}],"has_more":true,"next_cursor":"c"}`
		case 2:
			if !strings.Contains(body, `"start_cursor":"c"`) {
				t.Errorf("body: %s", body)
			}
			return 200, `{"results":[{"id":"2","last_edited_time":"2026-01-02"}],"has_more":false,"request_status":{"type":"incomplete"}}`
		}
		if !strings.Contains(body, `"on_or_after":"2026-01-02"`) {
			t.Errorf("body: %s", body)
		}
		return 200, `{"results":[{"id":"2","last_edited_time":"2026-01-02"},{"id":"3","last_edited_time":"2026-01-03"}],"has_more":false}`
	})
	rows, err := client.Rows(t.Context(), "db")
	if err != nil || len(rows) != 3 {
		t.Errorf("%v, %v", rows, err)
	}
}

func TestRowsOfAllDataSources(t *testing.T) {
	client := serve(t, func(_ int, request *http.Request, _ string) (int, string) {
		switch {
		case strings.HasSuffix(request.URL.Path, "databases/db/query"):
			return 400, `{"message":"…","additional_data":{"error_type":"multiple_data_sources_for_database"}}`
		case request.URL.Path == "/databases/db":
			if request.Header.Get("Notion-Version") != newVersion {
				t.Error("old version")
			}
			return 200, `{"data_sources":[{"id":"a"},{"id":"b"}]}`
		}
		return 200, `{"results":[{"id":"` + strings.Split(request.URL.Path, "/")[2] + `"}],"has_more":false}`
	})
	rows, err := client.Rows(t.Context(), "db")
	if err != nil || len(rows) != 2 || rows[1].Get("id").String() != "b" {
		t.Errorf("%v, %v", rows, err)
	}
}

func TestACopyInsideOfItselfEnds(t *testing.T) {
	client := serve(t, func(_ int, request *http.Request, _ string) (int, string) {
		if strings.HasPrefix(request.URL.Path, "/blocks/") {
			return 200, `{"results":[{"id":"loop","type":"synced_block","has_children":true,"synced_block":{"synced_from":{"block_id":"page"}}}],"has_more":false}`
		}
		return 200, `{}`
	})
	blocks, err := client.Blocks(t.Context(), "page")
	if err != nil || len(blocks) != 1 || client.Requests() != 2 {
		t.Errorf("%v, %v, %d requests", blocks, err, client.Requests())
	}
}

func TestPace(t *testing.T) {
	client := serve(t, func(int, *http.Request, string) (int, string) { return 200, `{}` })
	client.Rate = 50
	start := time.Now()
	for range requestBurst + 10 {
		if _, err := client.Page(t.Context(), "x"); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 180*time.Millisecond {
		t.Errorf("too fast: %s", took)
	}
}

func TestQuickFiltersJoinTheFilterOfAView(t *testing.T) {
	for given, want := range map[string]string{
		`{}`:                          `null`,
		`{"filter":{"property":"A"}}`: `{"property":"A"}`,
		`{"quick_filters":{"p":{"select":{"equals":"x"}}}}`:                                                `{"property":"p","select":{"equals":"x"}}`,
		`{"filter":{"or":[{"a":1},{"and":[{"b":1}]}]},"quick_filters":{"p":{"checkbox":{"equals":true}}}}`: `{"or":[{"and":[{"a":1},{"property":"p","checkbox":{"equals":true}}]},{"and":[{"b":1},{"property":"p","checkbox":{"equals":true}}]}]}`,
	} {
		view, err := value.Parse([]byte(given))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := json.Marshal(viewFilter(view)); string(got) != want {
			t.Errorf("%s\ngot:  %s\nwant: %s", given, got, want)
		}
	}
}

func TestLinks(t *testing.T) {
	page, block := strings.Repeat("ab", 16), strings.Repeat("cd", 16)
	for _, test := range []struct{ href, page, block string }{
		{"https://www.notion.so/team/My-page-" + page + "?pvs=4#" + block, page, block},
		{"/" + page, page, ""},
		{"https://team.notion.site/Db-" + block + "?v=1&p=" + page, page, ""},
		{"https://example.com/" + page, "", ""},
		{"#" + block, "", block},
	} {
		if page, block := ParseLink(test.href); page != test.page || block != test.block {
			t.Errorf("%s: %q, %q", test.href, page, block)
		}
	}
	if ParseID("https://www.notion.so/x/"+Hyphenate(page)+"?v=1") != page || ParseID("nothing") != "" {
		t.Error("ParseID")
	}
	if !IsUploaded("https://prod-files-secure.s3.us-west-2.amazonaws.com/a/b.png?X-Amz-Date=1") || IsUploaded("https://images.unsplash.com/a") {
		t.Error("IsUploaded")
	}
}
