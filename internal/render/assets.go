package render

import (
	"embed"
	"encoding/json"
	"strings"
)

// The stylesheets and scripts of the plugin, as scripts/assets.sh takes them from there.
//
//go:embed assets
var assets embed.FS

func asset(name string) string {
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(data))
}

// Stylesheet for everything that is not Markdown.
func Stylesheet() string { return asset("foldship.css") + "\n" }

// CodeScript highlights source code within other blocks.
func CodeScript() string { return asset("code.js") + "\n" }

// Libraries has the addresses of KaTeX and Mermaid.
type Libraries struct{ KaTeX, Mermaid string }

// CDN gives their addresses at jsDelivr or a mirror with the same paths.
func CDN(base string) Libraries {
	return Libraries{KaTeX: base + "/npm/katex@0.19.6/dist/", Mermaid: base + "/npm/mermaid@11.17.2/dist/mermaid.min.js"}
}

// loader runs the scripts for the blocks on the page, also when a site replaces the page without loading another one.
const loader = `(() => {
  const source = document.currentScript?.src;
  const seen = new WeakSet();
  const update = () => {
    const blocks = [...document.querySelectorAll('.notion-block, .notion-equation')].filter(block => !seen.has(block));
    if (!blocks.length) return;
    blocks.forEach(block => seen.add(block));
    content();
    if (document.querySelector('.notion-equation, pre.mermaid')) math();
    if (source && document.querySelector('.notion-code > code')) {
      const script = document.createElement('script');
      script.src = source.replace('foldship.js', 'foldship-code.js');
      document.head.append(script);
    }
  };
  const start = () => {
    update();
    new MutationObserver(update).observe(document.body, { childList: true, subtree: true });
  };
  if (document.readyState === 'complete') start();
  else window.addEventListener('load', () => setTimeout(start));
})();
`

// Script has the texts in the language of the site and everything that pages need.
func Script(code string, libraries Libraries) string {
	language := findLanguage(code)
	define := func(name string, pairs ...any) string {
		data := map[string]any{}
		for i := 0; i < len(pairs); i += 2 {
			data[pairs[i].(string)] = pairs[i+1]
		}
		text, err := json.Marshal(data)
		if err != nil {
			panic(err)
		}
		return "window." + name + " = " + string(text) + ";\n"
	}
	return define("foldshipContent", "previous", language.text("Previous month"), "next", language.text("Next month"), "search", language.text("Search"), "more", language.text("Show more"), "none", language.text("No entries")) +
		define("foldshipCode", "copy", language.text("Copy"), "copied", language.text("Copied")) +
		define("foldshipRender", "mermaid", []string{libraries.Mermaid}, "katex", libraries.KaTeX+"katex.min.js", "mhchem", libraries.KaTeX+"contrib/mhchem.min.js", "styles", libraries.KaTeX+"katex.min.css",
			"formulaError", language.text("This formula could not be rendered. Its source is shown."), "diagramError", language.text("This diagram could not be rendered")) +
		"function content() {\n" + asset("content.js") + "\n}\nfunction math() {\n" + asset("math.js") + "\n}\n" + loader
}
