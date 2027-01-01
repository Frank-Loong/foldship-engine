// Package output writes pages to a site: as files for a site generator, or through the API of Ghost or WordPress.
package output

import (
	"context"
	"fmt"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/page"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Document is a page that is ready for the site.
type Document struct {
	*page.Page
	// Path has the slugs of the pages above this one and its own, with slashes between them.
	Path string
	// Parent is the Notion ID of the page above.
	Parent  string
	Content string
	// HasHTML tells whether the content needs the stylesheet and the script.
	HasHTML bool
}

// Place is where a page is on the site.
type Place struct {
	// Remote is the ID that a server gave to the page, or the name of the file.
	Remote  string `json:"remote,omitempty"`
	Address string `json:"address"`
}

// Output is a kind of site.
type Output interface {
	// Prepare checks the connection, or writes what all pages share.
	Prepare(ctx context.Context) error
	// TakesDrafts tells whether the site decides itself which pages are public.
	TakesDrafts() bool
	// Address predicts where a page will be.
	Address(path string) string
	// File copies a file that Notion hosts and gives its address on the site. known is the one it has already.
	File(ctx context.Context, address, name, kind, known string) (string, error)
	// Render turns blocks into what the site expects.
	Render(r *render.Renderer, blocks []value.Value, anchors []string) (content string, hasHTML bool, err error)
	Write(ctx context.Context, document Document, place Place) (now Place, isChanged bool, err error)
	// Remove takes a page off the site.
	Remove(ctx context.Context, id string, place Place) error
	// Discard removes a file that no page shows any more.
	Discard(address string) error
}

// New prepares the output that the configuration names. secret reads an environment variable.
func New(c *config.Config, secret func(string) string) (Output, error) {
	need := func(name, hint string) (string, error) {
		if found := strings.TrimSpace(secret(name)); found != "" {
			return found, nil
		}
		return "", fmt.Errorf("the environment variable %s is not set: %s", name, hint)
	}
	switch c.Output.Type {
	case "ghost":
		key, err := need("GHOST_ADMIN_KEY", "create a custom integration in Ghost and copy its Admin API key")
		if err != nil {
			return nil, err
		}
		return newGhost(c, key)
	case "wordpress":
		password, err := need("WORDPRESS_PASSWORD", "create an application password in your WordPress profile")
		if err != nil {
			return nil, err
		}
		return newWordPress(c, password), nil
	}
	return newStatic(c), nil
}
