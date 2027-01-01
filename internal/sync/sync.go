// Package sync brings the pages of Notion to a site, and keeps them up to date.
package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	gosync "sync"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/output"
	"github.com/Frank-Loong/foldship-engine/internal/page"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
)

const (
	// resultVersion changes when pages look different, so that all of them are written again.
	resultVersion = 1
	workers       = 4
	// Notion gives the time of an edit without seconds: an edit soon after the sync looks like one before it.
	editMargin = 2 * time.Minute
	saveEvery  = 25
	// Rounds in which pages that mention each other are brought in line.
	maxRounds = 3
)

// Options of a single run.
type Options struct {
	// Full writes every page again.
	Full bool
	// DryRun only tells what would happen.
	DryRun bool
}

// Report counts what a sync did.
type Report struct {
	Pages, Written, Removed int
	Failed                  []string
	Requests                int
	Duration                time.Duration
}

// Syncer holds what one run knows.
type Syncer struct {
	config  *config.Config
	client  *notion.Client
	output  output.Output
	log     io.Writer
	options Options

	lock     gosync.Mutex
	handling locks
	state    *state
	entries  map[string]*entry
	order    []string
	paths    map[string]string
	report   Report
}

// entry is a page that belongs on the site.
type entry struct {
	*page.Page
	path, address  string
	source, parent string
	// hasFailed tells whether the page could not be read or written in this run.
	hasFailed bool
}

// New prepares a run.
func New(c *config.Config, client *notion.Client, out output.Output, log io.Writer, options Options) *Syncer {
	return &Syncer{config: c, client: client, output: out, log: log, options: options, entries: map[string]*entry{}, paths: map[string]string{}}
}

func (s *Syncer) say(format string, arguments ...any) {
	s.lock.Lock()
	defer s.lock.Unlock()
	_, _ = fmt.Fprintf(s.log, format+"\n", arguments...)
}

// Run syncs everything once. Pages that failed keep their last version, and are named in the report.
func (s *Syncer) Run(ctx context.Context) (report Report, err error) {
	start := time.Now()
	if s.state, err = readState(s.config.Folder); err != nil {
		return report, err
	}
	if !s.options.DryRun {
		if err := s.output.Prepare(ctx); err != nil {
			return report, err
		}
		defer func() { err = errors.Join(err, s.state.write(s.config.Folder)) }()
	}
	gone, err := s.list(ctx)
	if err != nil {
		return report, err
	}
	if s.options.DryRun {
		s.preview(gone)
	} else {
		if err := s.publish(ctx); err != nil {
			return report, err
		}
		if err := s.remove(ctx, gone); err != nil {
			return report, err
		}
		s.discardFiles()
	}
	s.report.Pages = len(s.entries)
	s.report.Requests = s.client.Requests()
	s.report.Duration = time.Since(start)
	return s.report, nil
}

// ---------- Listing

// list reads the sources. gone are the pages that are published, but not listed any more.
func (s *Syncer) list(ctx context.Context) (gone []string, err error) {
	for _, source := range s.config.Sources {
		id := source.ID()
		var rows []value.Value
		if source.Page != "" {
			found, err := s.client.Page(ctx, id)
			if err != nil {
				return nil, describe("page", id, err)
			}
			rows = []value.Value{found}
		} else if rows, err = s.client.Rows(ctx, id); err != nil {
			return nil, describe("database", id, err)
		}
		reader := s.renderer(ctx, s.site(), "", nil)
		for _, row := range rows {
			if isTrashed(row) {
				continue
			}
			found := page.Read(row, s.config, reader)
			matches, missing := page.Matches(row, source.Only, reader)
			if missing != "" {
				return nil, fmt.Errorf("the database has no property %q, which decides what is published; nothing was changed", missing)
			}
			switch {
			case !matches || (!found.IsPublished && !s.output.TakesDrafts()):
			case found.HasPassword && !s.output.TakesDrafts():
				s.say("skipped   %s: it has a password, which only WordPress can ask for", found.Title)
			default:
				s.add(found, id, "")
			}
		}
	}
	for id, old := range s.state.Pages {
		if s.entries[id] == nil && old.Parent == "" {
			gone = append(gone, id)
		}
	}
	slices.Sort(gone)
	return gone, nil
}

func describe(kind, id string, err error) error {
	switch {
	case notion.IsInaccessible(err):
		return fmt.Errorf("cannot read the %s %s: it does not exist, or it is not shared with the integration (in Notion: ··· → Connections)", kind, id)
	case notion.IsWrongKind(err):
		return fmt.Errorf("cannot read the %s %s: %w; is it a %s?", kind, id, err, kind)
	}
	return fmt.Errorf("cannot read the %s %s: %w", kind, id, err)
}

func isTrashed(raw value.Value) bool { return raw.Get("in_trash").Bool() || raw.Get("archived").Bool() }

// add gives a page its place on the site.
func (s *Syncer) add(found *page.Page, source, parent string) *entry {
	s.lock.Lock()
	defer s.lock.Unlock()
	if known := s.entries[found.ID]; known != nil {
		return known
	}
	old := s.state.Pages[found.ID]
	slug := found.Slug
	prefix := ""
	if above := s.entries[parent]; above != nil {
		prefix = above.path + "/"
	}
	path := prefix + slug
	if slug == "" {
		path = prefix + page.Slug(found.Title)
		if old != nil && len(old.Path) > len(prefix) && old.Path[:len(prefix)] == prefix {
			path = old.Path // The address stays when the title changes.
		}
	}
	if path == prefix {
		path += found.ID[:min(8, len(found.ID))]
	}
	if s.paths[path] != "" {
		path += "-" + found.ID[max(0, len(found.ID)-6):]
	}
	s.paths[path] = found.ID
	item := &entry{Page: found, path: path, source: source, parent: parent, address: s.output.Address(path)}
	if old != nil && old.Address != "" && !s.config.IsStatic() && old.Path == path {
		item.address = old.Address
	}
	s.entries[found.ID] = item
	s.order = append(s.order, found.ID)
	return item
}

func (s *Syncer) known(id string) (title, address string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	item := s.entries[id]
	if item == nil || (item.hasFailed && s.state.Pages[id] == nil) {
		return "", ""
	}
	return item.Title, item.address
}

func (s *Syncer) parent(id string) string {
	s.lock.Lock()
	defer s.lock.Unlock()
	if item := s.entries[id]; item != nil {
		return item.parent
	}
	return ""
}

func (s *Syncer) renderer(ctx context.Context, site *site, id string, blocks []value.Value) *render.Renderer {
	return render.New(ctx, s.client, site, s.config.Rendering(), id, blocks)
}

// fingerprint covers everything about a page that its blocks do not.
func (s *Syncer) fingerprint(item *entry) string {
	about := *item.Page
	about.Cover = fileKey(about.Cover)
	raw := ""
	if s.output.TakesDrafts() { // WordPress reads the properties itself.
		data, _ := json.Marshal(item.Raw.Get("properties"))
		raw = signature.ReplaceAllString(string(data), "")
	}
	settings := *s.config
	settings.Folder, settings.Sources = "", nil
	return hash(resultVersion, settings, about, item.path, item.parent, raw)
}

func hash(parts ...any) string {
	data, err := json.Marshal(parts)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

// signature is the part of an address at Notion that changes at every request.
var signature = regexp.MustCompile(`\?[^"'\s<>]*X-Amz-[^"'\s<>]*`)

// ---------- Publishing

// publish works through all pages, level by level, as subpages are found in the blocks of their parents.
func (s *Syncer) publish(ctx context.Context) error {
	for level := slices.Clone(s.order); len(level) > 0; {
		before := len(s.order)
		if err := s.each(ctx, level, s.publishPage); err != nil {
			return err
		}
		level = slices.Clone(s.order[before:])
	}
	for range maxRounds {
		var outdated []string
		anchors := s.anchors()
		for _, id := range s.order {
			if item := s.entries[id]; !item.hasFailed && s.isOutdated(s.state.Pages[id], anchors[id]) {
				outdated = append(outdated, id)
			}
		}
		if len(outdated) == 0 {
			break
		}
		if err := s.each(ctx, outdated, func(ctx context.Context, id string) error { return s.write(ctx, id, anchors[id]) }); err != nil {
			return err
		}
	}
	return nil
}

// each handles pages with several workers. One broken page does not stop the others; without Notion, all stop.
func (s *Syncer) each(ctx context.Context, ids []string, task func(context.Context, string) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	queue := make(chan string)
	var group gosync.WaitGroup
	done := 0
	for range workers {
		group.Go(func() {
			for id := range queue {
				err := task(ctx, id)
				if err == nil {
					s.lock.Lock()
					if done++; done%saveEvery == 0 {
						if err := s.state.write(s.config.Folder); err != nil {
							cancel(err)
						}
					}
					s.lock.Unlock()
					continue
				}
				if ctx.Err() != nil {
					continue
				}
				if notion.IsDown(err) {
					cancel(err)
					continue
				}
				item := s.entries[id]
				s.lock.Lock()
				item.hasFailed = true
				s.report.Failed = append(s.report.Failed, item.Title)
				s.lock.Unlock()
				s.say("failed    %s: %s", item.Title, err)
			}
		})
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		queue <- id
	}
	close(queue)
	group.Wait()
	return context.Cause(ctx)
}

func (s *Syncer) old(id string) *record {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.state.Pages[id]
}

func (s *Syncer) publishPage(ctx context.Context, id string) error {
	item := s.entry(id)
	old := s.old(id)
	if !s.needsReading(item, old) {
		return s.addChildren(ctx, item, old.Children)
	}
	var anchors []string
	if old != nil {
		anchors = old.Anchors
	}
	return s.write(ctx, id, anchors)
}

func (s *Syncer) entry(id string) *entry {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.entries[id]
}

func (s *Syncer) needsReading(item *entry, old *record) bool {
	return s.options.Full || old == nil || old.IsVolatile || old.WasFresh || old.Fingerprint != s.fingerprint(item)
}

// write reads the blocks of a page, renders them and brings the result to the site.
func (s *Syncer) write(ctx context.Context, id string, anchors []string) error {
	item := s.entry(id)
	old := s.old(id)
	started := time.Now()
	blocks, err := s.client.Blocks(ctx, notion.Hyphenate(id))
	if err != nil {
		return err
	}
	children, isVolatile := survey(blocks)
	if err := s.addChildren(ctx, item, children); err != nil {
		return err
	}
	site := s.site()
	content, hasHTML, err := s.output.Render(s.renderer(ctx, site, id, blocks), blocks, anchors)
	if err != nil {
		return err
	}
	about := *item.Page
	if about.Cover != "" {
		if about.Cover, err = site.File(ctx, about.Cover, "", about.Title, "image"); err != nil {
			return err
		}
	}
	document := output.Document{Page: &about, Path: item.path, Parent: item.parent, Content: content, HasHTML: hasHTML}
	now := &record{
		Title:       item.Title,
		Path:        item.path,
		Fingerprint: s.fingerprint(item),
		Content:     hash(signature.ReplaceAllString(content, ""), about.Cover != "" && hasHTML),
		IsVolatile:  isVolatile,
		Source:      item.source,
		Parent:      item.parent,
		Children:    children,
		Uses:        site.uses,
		Targets:     site.targets,
		Anchors:     anchors,
		Files:       site.files,
	}
	if edited, ok := render.ParseDate(item.Edited, time.UTC); ok && started.Sub(edited) < editMargin {
		now.WasFresh = true
	}
	isChanged := false
	isSame := old != nil && old.Content == now.Content && old.Fingerprint == now.Fingerprint
	if old != nil {
		now.Place = old.Place
	}
	if s.config.IsStatic() || !isSame || s.options.Full {
		if now.Place, isChanged, err = s.output.Write(ctx, document, now.Place); err != nil {
			return err
		}
	}
	s.lock.Lock()
	s.state.Pages[id] = now
	if now.Address != "" {
		item.address = now.Address
	}
	if isChanged {
		s.report.Written++
	}
	s.lock.Unlock()
	if isChanged {
		s.say("written   %s", item.Title)
	}
	return nil
}

// survey finds the subpages, and whether the page shows content from elsewhere.
func survey(blocks []value.Value) (children []string, isVolatile bool) {
	for _, block := range blocks {
		switch block.Get("type").String() {
		case "child_page":
			children = append(children, notion.Normalize(block.Get("id").String()))
		case "child_database":
			isVolatile = true
		case "synced_block":
			isVolatile = isVolatile || block.Get("synced_block", "synced_from").IsSet()
		}
		below, isShared := survey(block.Get("children").List())
		children = append(children, below...)
		isVolatile = isVolatile || isShared
	}
	return children, isVolatile
}

func (s *Syncer) addChildren(ctx context.Context, item *entry, ids []string) error {
	for _, id := range ids {
		raw, err := s.client.Page(ctx, notion.Hyphenate(id))
		if notion.IsInaccessible(err) {
			if old := s.old(id); old != nil {
				s.keep(id, old, item)
			}
			continue
		}
		if err != nil {
			return err
		}
		if !isTrashed(raw) {
			s.add(page.Read(raw, s.config, s.renderer(ctx, s.site(), "", nil)), item.source, item.ID)
		}
	}
	return nil
}

// keep leaves a page on the site that cannot be read at the moment.
func (s *Syncer) keep(id string, old *record, above *entry) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.entries[id] == nil {
		s.entries[id] = &entry{Page: &page.Page{ID: id, Title: old.Title}, path: old.Path, address: old.Address, source: old.Source, parent: above.ID, hasFailed: true}
		s.paths[old.Path] = id
	}
}

// anchors lists the blocks of each page that other pages link to.
func (s *Syncer) anchors() map[string][]string {
	all := map[string][]string{}
	for id, page := range s.state.Pages {
		if s.entries[id] == nil {
			continue
		}
		for target, blocks := range page.Targets {
			all[target] = append(all[target], blocks...)
		}
	}
	for id, blocks := range all {
		slices.Sort(blocks)
		all[id] = slices.Compact(blocks)
	}
	return all
}

// isOutdated tells whether a page mentions others by a title or address that they do not have any more, or lacks a target.
func (s *Syncer) isOutdated(page *record, anchors []string) bool {
	if page == nil {
		return false
	}
	for id, used := range page.Uses {
		if title, address := s.known(id); title+"\n"+address != used {
			return true
		}
	}
	return s.config.IsStatic() && !slices.Equal(page.Anchors, anchors)
}

// ---------- Removing

// remove takes pages off the site. Only what Notion confirms counts: lost access and failed requests leave the page.
func (s *Syncer) remove(ctx context.Context, gone []string) error {
	// Subpages that are no longer in the blocks of their parent.
	for id, old := range s.state.Pages {
		if old.Parent != "" && s.entries[id] == nil && !s.isBelowFailed(old) {
			gone = append(gone, id)
		}
	}
	slices.Sort(gone)
	for _, id := range gone {
		old := s.state.Pages[id]
		if reason := s.whyKept(ctx, id, old); reason != "" {
			s.say("kept      %s: %s", old.Title, reason)
			continue
		}
		if err := s.output.Remove(ctx, id, old.Place); err != nil {
			s.report.Failed = append(s.report.Failed, old.Title)
			s.say("failed    %s: %s", old.Title, err)
			continue
		}
		delete(s.state.Pages, id)
		s.report.Removed++
		s.say("removed   %s", old.Title)
	}
	return ctx.Err()
}

// isBelowFailed tells whether a page above this one could not be read, so that nobody knows its subpages.
func (s *Syncer) isBelowFailed(page *record) bool {
	for depth := 0; page != nil && page.Parent != "" && depth < 50; depth++ {
		if above := s.entries[page.Parent]; above != nil {
			return above.hasFailed
		}
		page = s.state.Pages[page.Parent]
	}
	return false
}

// whyKept says why a page stays although it is not listed any more. Without a reason, it goes.
func (s *Syncer) whyKept(ctx context.Context, id string, old *record) string {
	if !slices.ContainsFunc(s.config.Sources, func(source config.Source) bool { return source.ID() == old.Source }) {
		return "" // The configuration does not name its source any more.
	}
	_, err := s.client.Page(ctx, notion.Hyphenate(id))
	if notion.IsInaccessible(err) {
		return "Notion does not say whether it was deleted or is only not shared any more"
	}
	if err != nil {
		return err.Error()
	}
	return "" // It can be read, so it is in the trash, not published any more, or has moved.
}

// discardFiles removes the files that no page shows any more.
func (s *Syncer) discardFiles() {
	inUse := map[string]bool{}
	for _, page := range s.state.Pages {
		for _, file := range page.Files {
			inUse[file] = true
		}
	}
	for key, address := range s.state.Files {
		if inUse[address] || !s.config.IsStatic() {
			continue
		}
		if err := s.output.Discard(address); err != nil {
			s.say("failed    %s: %s", address, err)
			continue
		}
		delete(s.state.Files, key)
	}
	for address, entry := range s.state.Websites {
		if time.Since(entry.Read) > websiteAge {
			delete(s.state.Websites, address)
		}
	}
}

// preview says what a sync would do.
func (s *Syncer) preview(gone []string) {
	for _, id := range s.order {
		item := s.entries[id]
		switch old := s.state.Pages[id]; {
		case old == nil:
			s.say("new       %s → %s", item.Title, item.path)
			s.report.Written++
		case s.options.Full || old.Fingerprint != s.fingerprint(item):
			s.say("changed   %s", item.Title)
			s.report.Written++
		case old.IsVolatile:
			s.say("to check  %s", item.Title)
		}
	}
	for _, id := range gone {
		s.say("gone      %s", s.state.Pages[id].Title)
		s.report.Removed++
	}
}
