package render

import (
	"regexp"
	"strings"

	"github.com/Frank-Loong/foldship-engine/internal/value"
)

var (
	ownAttributes = regexp.MustCompile(` id="notion-block-[^"]*"| class="(?:notion-block|wp-)[^"]*"`)
	needsCard     = regexp.MustCompile(` class="(?:notion-|mermaid)|<!--|<(?:div|details|span|u|nav|section|table|iframe|video|audio|input)\b`)
	blockID       = regexp.MustCompile(` id="(notion-block-[^"]*)"`)
)

// Cards renders blocks for Ghost: simple ones as plain HTML that its editor understands, the others as HTML cards,
// which it leaves as they are.
func (r *Renderer) Cards(blocks []value.Value, anchors []string) (html string, hasHTML bool, err error) {
	defer r.protect(&err)
	var parts []string
	for index := 0; index < len(blocks); {
		kind := blocks[index].Get("type").String()
		end := index + 1
		for lists[kind] != "" && end < len(blocks) && blocks[end].Get("type").String() == kind {
			end++
		}
		if part := r.render(blocks[index:end]); part != "" {
			parts = append(parts, part)
		}
		index = end
	}

	wanted := map[string]bool{}
	for _, id := range anchors {
		wanted[Anchor(id)] = true
	}
	for _, part := range parts {
		for _, match := range localLink.FindAllStringSubmatch(part, -1) {
			wanted[match[1]] = true
		}
	}
	isTarget := func(part string) bool {
		for _, match := range blockID.FindAllStringSubmatch(part, -1) {
			if wanted[match[1]] {
				return true
			}
		}
		return false
	}

	isOpen := false
	var out strings.Builder
	card := func(wantsCard bool) {
		if wantsCard && !isOpen {
			out.WriteString("<!--kg-card-begin: html-->\n")
		} else if !wantsCard && isOpen {
			out.WriteString("\n<!--kg-card-end: html-->\n")
		}
		isOpen = wantsCard
	}
	for _, part := range parts {
		if plain := ownAttributes.ReplaceAllString(part, ""); !needsCard.MatchString(plain) && !isTarget(part) {
			card(false)
			out.WriteString(plain)
			continue
		}
		hasHTML = true
		card(true)
		out.WriteString(part)
	}
	card(false)
	return out.String(), hasHTML, nil
}
