package sync

import (
	"context"
	"net/url"
	"slices"
	gosync "sync"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/web"
)

const (
	websiteAge = 7 * 24 * time.Hour
	// The HTML of an embed becomes part of the page.
	maxHTML = 2 << 20
)

// site answers the questions of the renderer for one page, and notes what the page depends on.
type site struct {
	*Syncer
	lock    gosync.Mutex
	uses    map[string]string
	targets map[string][]string
	files   []string
}

func (s *Syncer) site() *site {
	return &site{Syncer: s, uses: map[string]string{}, targets: map[string][]string{}}
}

func (s *site) Page(id string) (title, address string) {
	title, address = s.known(id)
	s.lock.Lock()
	defer s.lock.Unlock()
	s.uses[id] = title + "\n" + address
	return title, address
}

func (s *site) Target(page, block string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if !slices.Contains(s.targets[page], block) {
		s.targets[page] = append(s.targets[page], block)
	}
}

func (s *site) Trail(id string) []render.Crumb {
	var trail []render.Crumb
	for id != "" && len(trail) < 50 {
		title, address := s.Page(id)
		if title == "" {
			break
		}
		if address == "" {
			address = "https://www.notion.so/" + id
		}
		trail = append(trail, render.Crumb{Title: title, Address: address})
		id = s.parent(id)
	}
	slices.Reverse(trail)
	return trail
}

// fileKey is the address of a file without its signature, which changes all the time.
func fileKey(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return address
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	return parsed.String()
}

func (s *site) File(ctx context.Context, address, name, _, kind string) (string, error) {
	if !notion.IsUploaded(address) {
		return address, nil
	}
	key := fileKey(address)
	unlock := s.handling.lock(key)
	defer unlock()
	s.Syncer.lock.Lock()
	known := s.state.Files[key]
	s.Syncer.lock.Unlock()
	local, err := s.output.File(ctx, address, name, kind, known)
	if err != nil {
		return "", err
	}
	if local != address {
		s.Syncer.lock.Lock()
		s.state.Files[key] = local
		s.Syncer.lock.Unlock()
		s.lock.Lock()
		defer s.lock.Unlock()
		if !slices.Contains(s.files, local) {
			s.files = append(s.files, local)
		}
	}
	return local, nil
}

func (s *site) HTML(ctx context.Context, address string) (string, error) {
	return web.Text(ctx, address, maxHTML)
}

// website remembers what other websites say, so that they are not asked at every sync.
func (s *site) website(address string, read func(*website)) website {
	s.Syncer.lock.Lock()
	entry := s.state.Websites[address]
	if entry == nil || time.Since(entry.Read) > websiteAge {
		entry = &website{Read: time.Now().UTC().Truncate(time.Second)}
	}
	found := *entry
	s.Syncer.lock.Unlock()
	read(&found)
	s.Syncer.lock.Lock()
	defer s.Syncer.lock.Unlock()
	s.state.Websites[address] = &found
	return found
}

func (s *site) Preview(ctx context.Context, address string) render.Preview {
	return *s.website(address, func(entry *website) {
		if entry.Preview == nil {
			entry.Preview = new(web.Preview(ctx, address))
		}
	}).Preview
}

func (s *site) CanFrame(ctx context.Context, address string) bool {
	return *s.website(address, func(entry *website) {
		if entry.CanFrame == nil {
			entry.CanFrame = new(web.CanFrame(ctx, address))
		}
	}).CanFrame
}

// locks lets one worker at a time handle the same file.
type locks struct{ all gosync.Map }

func (l *locks) lock(key string) (unlock func()) {
	entry, _ := l.all.LoadOrStore(key, &gosync.Mutex{})
	mutex := entry.(*gosync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}
