// Package web reads other websites: the titles of linked ones, and files that Notion hosts.
package web

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Frank-Loong/foldship-engine/internal/render"
)

const (
	pageSize = 256 << 10
	// MaxFile is the largest file that is copied. Notion allows 5 GB.
	MaxFile = 5 << 30
)

var (
	quick = &http.Client{Timeout: 6 * time.Second}
	slow  = &http.Client{Timeout: 15 * time.Minute}
)

func open(ctx context.Context, client *http.Client, method, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "text/html,*/*;q=0.8")
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; foldship-engine)")
	return client.Do(request)
}

var (
	titleTag  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	metaTag   = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	attribute = regexp.MustCompile(`(?is)([a-z][a-z:-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// Preview reads the title, description and picture of a website. All are empty if it does not answer.
func Preview(ctx context.Context, address string) render.Preview {
	response, err := open(ctx, quick, http.MethodGet, address)
	if err != nil {
		return render.Preview{}
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(response.Body, pageSize))
	if response.StatusCode != http.StatusOK || !strings.Contains(response.Header.Get("Content-Type"), "html") {
		return render.Preview{}
	}
	for range utf8.UTFMax - 1 {
		if last, size := utf8.DecodeLastRune(data); last == utf8.RuneError && size == 1 {
			data = data[:len(data)-1] // The limit may have cut a letter.
		}
	}
	if !utf8.Valid(data) {
		return render.Preview{}
	}
	return parse(string(data), response.Request.URL)
}

func parse(page string, base *url.URL) render.Preview {
	meta := map[string]string{}
	for _, tag := range metaTag.FindAllString(page, -1) {
		attributes := map[string]string{}
		for _, match := range attribute.FindAllStringSubmatch(tag, -1) {
			attributes[strings.ToLower(match[1])] = html.UnescapeString(match[2] + match[3] + match[4])
		}
		name := strings.ToLower(attributes["property"])
		if name == "" {
			name = strings.ToLower(attributes["name"])
		}
		if content := strings.TrimSpace(attributes["content"]); content != "" && meta[name] == "" {
			meta[name] = content
		}
	}
	preview := render.Preview{Title: meta["og:title"], Description: meta["og:description"]}
	if match := titleTag.FindStringSubmatch(page); preview.Title == "" && match != nil {
		preview.Title = strings.TrimSpace(html.UnescapeString(match[1]))
	}
	if preview.Description == "" {
		preview.Description = meta["description"]
	}
	if image, err := base.Parse(meta["og:image"]); err == nil && meta["og:image"] != "" && strings.HasPrefix(image.Scheme, "http") {
		preview.Image = image.String()
	}
	preview.Title, preview.Description = shorten(preview.Title, 200), shorten(preview.Description, 300)
	return preview
}

func shorten(text string, length int) string {
	letters := []rune(text)
	return string(letters[:min(len(letters), length)])
}

var ancestors = regexp.MustCompile(`(?i)(?:^|;)\s*frame-ancestors\s+([^;]+)`)

// CanFrame tells whether a website may be shown in a frame of another one.
func CanFrame(ctx context.Context, address string) bool {
	response, err := open(ctx, quick, http.MethodHead, address)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	if match := ancestors.FindStringSubmatch(strings.Join(response.Header.Values("Content-Security-Policy"), ";")); match != nil {
		for _, source := range strings.Fields(match[1]) {
			if source == "*" {
				return true
			}
		}
		return false
	}
	return response.Header.Get("X-Frame-Options") == ""
}

// Download copies a file. kind is its MIME type.
func Download(ctx context.Context, address string, to io.Writer) (kind string, err error) {
	for attempt := 1; ; attempt++ {
		response, err := open(ctx, slow, http.MethodGet, address)
		if err == nil && response.StatusCode == http.StatusOK {
			defer func() { _ = response.Body.Close() }()
			size, err := io.Copy(to, io.LimitReader(response.Body, MaxFile+1))
			if err == nil && size > MaxFile {
				err = fmt.Errorf("the file is larger than 5 GB")
			}
			return response.Header.Get("Content-Type"), err
		}
		if err == nil {
			_ = response.Body.Close()
			err = fmt.Errorf("the file server answered %s", response.Status)
			if response.StatusCode < 500 && response.StatusCode != http.StatusTooManyRequests {
				return "", err
			}
		}
		if attempt == 3 || ctx.Err() != nil {
			return "", fmt.Errorf("cannot download a file of the page: %w", withoutQuery(err))
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(attempt) * time.Second):
		}
	}
}

// withoutQuery removes the signature in the addresses of Notion's files from messages.
func withoutQuery(err error) error {
	if problem, ok := err.(*url.Error); ok {
		return problem.Err
	}
	return err
}

// Text reads a small file.
func Text(ctx context.Context, address string, limit int) (string, error) {
	out := &limited{limit: limit}
	_, err := Download(ctx, address, out)
	return out.text.String(), err
}

type limited struct {
	text  strings.Builder
	limit int
}

func (l *limited) Write(data []byte) (int, error) {
	if l.text.Len()+len(data) > l.limit {
		return 0, fmt.Errorf("the file is too large to be part of a page")
	}
	return l.text.Write(data)
}
