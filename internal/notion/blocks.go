package notion

import (
	"context"
	"net/url"
	"sync"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

// Blocks whose children belong to another page, or cannot be read at all.
var leaves = map[string]bool{"child_database": true, "child_page": true, "link_preview": true, "unsupported": true}

// Blocks reads everything on a page, nested under "children".
func (c *Client) Blocks(ctx context.Context, page string) ([]value.Value, error) {
	reader := blockReader{client: c, page: page, seen: map[string]bool{page: true}}
	blocks, err := reader.read(ctx, page, page)
	if err != nil {
		return nil, err
	}
	return blocks, nil
}

type blockReader struct {
	client *Client
	page   string
	lock   sync.Mutex
	seen   map[string]bool
}

// claim tells whether the children of a block still have to be read. A copy inside of itself would never end.
func (r *blockReader) claim(id string) bool {
	r.lock.Lock()
	defer r.lock.Unlock()
	if r.seen[id] {
		return false
	}
	r.seen[id] = true
	return true
}

// read lists the children of a block. original is the block that has the content if this one is a copy.
func (r *blockReader) read(ctx context.Context, id, original string) ([]value.Value, error) {
	blocks, err := r.children(ctx, id)
	if status(err) == 404 && id != r.page {
		// Removed meanwhile, or synced from a page that is not shared. Only fine while the page itself can be read.
		if _, err := r.client.Page(ctx, r.page); err != nil {
			return nil, err
		}
		blocks, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 && original != id && r.claim(original) {
		// Some copies of a synced block only list their content through the original.
		blocks, _ = r.children(ctx, original)
	}
	err = parallel(blocks, func(index int, block value.Value) error {
		kind := block.Get("type").String()
		own := block.Get("id").String()
		sections := block.Get(kind, "children").List()
		if !block.Get("has_children").Bool() && len(sections) > 0 && (kind == "meeting_notes" || kind == "transcription") {
			// Meeting notes name their sections instead of listing them as children.
			children := make([]value.Value, len(sections))
			err := parallel(sections, func(number int, section value.Value) error {
				children[number] = value.Object("id", section.String(), "type", "synced_block", "synced_block", value.Object())
				if !section.IsString() || !r.claim(section.String()) {
					return nil
				}
				content, err := r.read(ctx, section.String(), section.String())
				children[number] = children[number].With("children", value.Of(content))
				return err
			})
			blocks[index] = block.With("children", value.Of(children))
			return err
		}
		if !block.Get("has_children").Bool() || leaves[kind] || !r.claim(own) {
			return nil
		}
		source := block.Get("synced_block", "synced_from", "block_id").Or(own)
		children, err := r.read(ctx, own, source)
		blocks[index] = block.With("children", value.Of(children))
		return err
	})
	return blocks, err
}

func (r *blockReader) children(ctx context.Context, id string) ([]value.Value, error) {
	blocks, _, err := pages(func(cursor string) (value.Value, error) {
		path := "blocks/" + id + "/children?page_size=100"
		if cursor != "" {
			path += "&start_cursor=" + url.QueryEscape(cursor)
		}
		return r.client.get(ctx, path)
	})
	return blocks, err
}
