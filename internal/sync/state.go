package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/output"
	"github.com/Frank-Loong/foldship-engine/internal/render"
)

// stateVersion changes when the file gets another form.
const stateVersion = 1

// state remembers what has been published, so that the next sync only touches what has changed.
type state struct {
	Version int `json:"version"`
	// Pages by Notion ID.
	Pages map[string]*record `json:"pages"`
	// Files has the address on the site of each file that Notion hosts.
	Files map[string]string `json:"files"`
	// Websites that pages link to or embed.
	Websites map[string]*website `json:"websites,omitempty"`
}

type record struct {
	output.Place
	Title string `json:"title"`
	Path  string `json:"path"`
	// Fingerprint of the properties and of the settings.
	Fingerprint string `json:"fingerprint"`
	// WasFresh tells whether the page had been edited just before, so that another edit could have gone unnoticed.
	WasFresh bool `json:"fresh,omitempty"`
	// Content is the fingerprint of the result.
	Content string `json:"content"`
	// IsVolatile tells whether the page shows content that can change without the page: databases and synced blocks.
	IsVolatile bool   `json:"volatile,omitempty"`
	Source     string `json:"source"`
	Parent     string `json:"parent,omitempty"`
	// Children are the subpages in the blocks.
	Children []string `json:"children,omitempty"`
	// Uses has the title and address of every page that this one mentions, as it knew them.
	Uses map[string]string `json:"uses,omitempty"`
	// Targets are the blocks of other pages that this one links to, and Anchors the blocks of this page that others do.
	Targets map[string][]string `json:"targets,omitempty"`
	Anchors []string            `json:"anchors,omitempty"`
	// Files are the addresses of its files on the site.
	Files []string `json:"files,omitempty"`
}

type website struct {
	Read     time.Time       `json:"read"`
	Preview  *render.Preview `json:"preview,omitempty"`
	CanFrame *bool           `json:"can_frame,omitempty"`
}

func statePath(folder string) string { return filepath.Join(folder, ".foldship", "state.json") }

func readState(folder string) (*state, error) {
	s := &state{Version: stateVersion}
	data, err := os.ReadFile(statePath(folder))
	if err == nil {
		err = json.Unmarshal(data, s)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("cannot read %s: %w", statePath(folder), err)
	}
	if s.Version > stateVersion {
		return nil, fmt.Errorf("%s comes from a newer version of foldship", statePath(folder))
	}
	if s.Pages == nil {
		s.Pages = map[string]*record{}
	}
	if s.Files == nil {
		s.Files = map[string]string{}
	}
	if s.Websites == nil {
		s.Websites = map[string]*website{}
	}
	return s, nil
}

func (s *state) write(folder string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	file := statePath(folder)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}
