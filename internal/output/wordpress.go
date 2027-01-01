package output

import (
	"context"
	"net/http"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// wordPress hands pages to the plugin Foldship, which stores them with its own settings: fields, post types, files.
type wordPress struct {
	*server
	config *config.Config
}

func newWordPress(c *config.Config, password string) *wordPress {
	return &wordPress{
		server: newServer("WordPress", func(request *http.Request) { request.SetBasicAuth(c.Output.User, password) }),
		config: c,
	}
}

// route works whatever the permalinks of the site are.
func (w *wordPress) route(id string) string {
	address := w.config.Output.URL + "/?rest_route=/foldship/v1/ingest"
	if id != "" {
		address += "/" + id
	}
	return address
}

func (w *wordPress) TakesDrafts() bool { return true }

func (w *wordPress) Prepare(ctx context.Context) error {
	_, err := w.call(ctx, http.MethodGet, w.route(""), nil)
	if statusOf(err) == http.StatusNotFound {
		return &refusal{http.StatusNotFound, "WordPress has no Foldship 2.15 or later; install the plugin first"}
	}
	return err
}

// Address is empty: the plugin knows where its pages are, and changes the links itself.
func (w *wordPress) Address(string) string { return "" }

// File leaves the address. The plugin copies the file to the media library.
func (w *wordPress) File(_ context.Context, address, _, _, _ string) (string, error) {
	return address, nil
}

func (w *wordPress) Discard(string) error { return nil }

func (w *wordPress) Render(r *render.Renderer, blocks []value.Value, _ []string) (string, bool, error) {
	html, err := r.HTML(blocks)
	return html, false, err
}

func (w *wordPress) Write(ctx context.Context, document Document, _ Place) (Place, bool, error) {
	answer, err := w.call(ctx, http.MethodPost, w.route(""), map[string]any{"page": document.Raw, "html": document.Content, "parent": document.Parent})
	return Place{Remote: answer.Get("id").String(), Address: answer.Get("url").String()}, answer.Get("result").String() != "skipped", err
}

func (w *wordPress) Remove(ctx context.Context, id string, _ Place) error {
	_, err := w.call(ctx, http.MethodDelete, w.route(id), nil)
	return err
}
