package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, text string) (*Config, error) {
	path := filepath.Join(t.TempDir(), "foldship.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func TestTemplatesOnlyNeedTheirSource(t *testing.T) {
	for _, kind := range []string{"hugo", "astro", "vitepress", "ghost", "wordpress"} {
		text, _ := Template(kind)
		if _, err := load(t, text); err == nil {
			t.Errorf("%s: the address of the database is missing, and nobody says so", kind)
		}
	}
}

func TestMistakesAreExplained(t *testing.T) {
	source := "[[source]]\ndatabase = \"" + strings.Repeat("a", 32) + "\"\n"
	for text, word := range map[string]string{
		"":                                "source",
		"[[source]]\ndatabase = \"x\"":    "x",
		source:                            "type",
		source + "[output]\ntype = \"x\"": "x",
		source + "[output]\ntype = \"hugo\"\nfodler = \"x\"":           "fodler",
		source + "[output]\ntype = \"ghost\"":                          "url",
		"timezone = \"Mars\"\n" + source + "[output]\ntype = \"hugo\"": "Mars",
	} {
		if _, err := load(t, text); err == nil || !strings.Contains(err.Error(), word) {
			t.Errorf("%s\n→ %v", text, err)
		}
	}
	if _, err := load(t, source+"[output]\ntype = \"hugo\""); err != nil {
		t.Error(err)
	}
}
