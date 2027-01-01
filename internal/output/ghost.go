package output

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/render"
	"github.com/Frank-Loong/foldship-engine/internal/value"
	"github.com/Frank-Loong/foldship-engine/internal/web"
)

// ghost publishes posts through the Admin API.
type ghost struct {
	*server
	config *config.Config
	base   string
}

func newGhost(c *config.Config, key string) (*ghost, error) {
	id, secret, _ := strings.Cut(key, ":")
	bytes, err := hex.DecodeString(secret)
	if id == "" || err != nil || len(bytes) == 0 {
		return nil, fmt.Errorf("GHOST_ADMIN_KEY is not an Admin API key, which has an ID and a secret with a colon between them")
	}
	return &ghost{
		server: newServer("Ghost", func(request *http.Request) {
			request.Header.Set("Authorization", "Ghost "+ghostToken(id, bytes, time.Now()))
			request.Header.Set("Accept-Version", "v5.0")
		}),
		config: c,
		base:   c.Output.URL + "/ghost/api/admin/",
	}, nil
}

// ghostToken signs a request. It is valid for five minutes.
func ghostToken(id string, secret []byte, now time.Time) string {
	encode := base64.RawURLEncoding.EncodeToString
	text := encode([]byte(`{"alg":"HS256","typ":"JWT","kid":"`+id+`"}`)) + "." +
		encode(fmt.Appendf(nil, `{"iat":%d,"exp":%d,"aud":"/admin/"}`, now.Unix(), now.Add(5*time.Minute).Unix()))
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(text))
	return text + "." + encode(mac.Sum(nil))
}

func (g *ghost) TakesDrafts() bool { return false }

func (g *ghost) Prepare(ctx context.Context) error {
	_, err := g.call(ctx, http.MethodGet, g.base+"posts/?limit=1&fields=id", nil)
	return err
}

// Address guesses: Ghost writes slugs in Latin letters, and its routes can differ. Its answer has the real address.
func (g *ghost) Address(slug string) string { return g.config.Output.URL + "/" + path.Base(slug) + "/" }

func (g *ghost) Discard(string) error { return nil } // Its API does not remove files.

func (g *ghost) Render(r *render.Renderer, blocks []value.Value, anchors []string) (string, bool, error) {
	return r.Cards(blocks, anchors)
}

func (g *ghost) File(ctx context.Context, address, name, kind, known string) (string, error) {
	if known != "" {
		return known, nil
	}
	var data bytes.Buffer
	media, err := web.Download(ctx, address, &data)
	if err != nil {
		return "", err
	}
	if media, _, err = mime.ParseMediaType(media); err != nil {
		media = "application/octet-stream"
	}
	if parsed, err := url.Parse(address); err == nil && name == "" {
		name = path.Base(parsed.Path)
	}
	folder, field := "files", "files"
	switch strings.Split(media, "/")[0] {
	case "image":
		folder, field = "images", "images"
	case "video", "audio":
		folder, field = "media", "media"
	}
	if kind == "file" || kind == "pdf" {
		folder, field = "files", "files"
	}
	uploaded, err := g.upload(ctx, folder, field, name, media, data.Bytes())
	if status := statusOf(err); folder != "files" && (status == http.StatusUnsupportedMediaType || status == http.StatusUnprocessableEntity) {
		uploaded, err = g.upload(ctx, "files", "files", name, media, data.Bytes())
	}
	return uploaded, err
}

func (g *ghost) upload(ctx context.Context, folder, field, name, kind string, data []byte) (string, error) {
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": name}))
	header.Set("Content-Type", kind)
	part, err := writer.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err = part.Write(data); err != nil {
		return "", err
	}
	if err = writer.Close(); err != nil {
		return "", err
	}
	answer, err := g.send(ctx, http.MethodPost, g.base+folder+"/upload/", writer.FormDataContentType(), form.Bytes())
	if err != nil {
		return "", err
	}
	for _, file := range answer.Get(field).List() {
		if address := file.Get("url").String(); address != "" {
			return address, nil
		}
	}
	return "", fmt.Errorf("Ghost did not say where it stored %s", name)
}

func (g *ghost) Write(ctx context.Context, document Document, place Place) (Place, bool, error) {
	post := map[string]any{
		"title":              document.Title,
		"slug":               path.Base(document.Path),
		"html":               document.Content,
		"status":             "published",
		"custom_excerpt":     nil,
		"feature_image":      nil,
		"codeinjection_head": nil,
	}
	if document.Description != "" {
		post["custom_excerpt"] = string([]rune(document.Description)[:min(300, len([]rune(document.Description)))])
	}
	if document.Cover != "" {
		post["feature_image"] = document.Cover
	}
	if date, ok := render.ParseDate(document.Date, g.config.Zone()); ok {
		post["published_at"] = date.UTC().Format("2006-01-02T15:04:05.000Z")
		if date.After(time.Now()) {
			post["status"] = "scheduled"
		}
	}
	tags := []map[string]string{}
	for _, name := range append(append([]string{}, document.Categories...), document.Tags...) {
		tags = append(tags, map[string]string{"name": name})
	}
	post["tags"] = tags
	if document.HasHTML {
		post["codeinjection_head"] = "<style>" + render.Stylesheet() + "</style>\n<script>" + render.Script(g.config.Language, render.CDN(g.config.CDN)) + "</script>"
	}

	method, address := http.MethodPost, g.base+"posts/?source=html"
	if place.Remote != "" {
		old, err := g.call(ctx, http.MethodGet, g.base+"posts/"+place.Remote+"/?fields=id,updated_at,status", nil)
		switch {
		case err == nil:
			current := first(old.Get("posts"))
			post["updated_at"] = current.Get("updated_at").String()
			if current.Get("status").String() == "published" && post["status"] == "scheduled" {
				post["status"] = "published" // Ghost refuses to schedule what is public already.
			}
			method, address = http.MethodPut, g.base+"posts/"+place.Remote+"/?source=html"
		case statusOf(err) != http.StatusNotFound:
			return place, false, err
		}
	}
	answer, err := g.call(ctx, method, address, map[string]any{"posts": []any{post}})
	if err != nil {
		return place, false, err
	}
	saved := first(answer.Get("posts"))
	return Place{Remote: saved.Get("id").String(), Address: saved.Get("url").String()}, true, nil
}

func first(list value.Value) value.Value {
	if items := list.List(); len(items) > 0 {
		return items[0]
	}
	return value.Value{}
}

// Remove turns a post into a draft, so that nothing written in Ghost is lost.
func (g *ghost) Remove(ctx context.Context, _ string, place Place) error {
	address := g.base + "posts/" + place.Remote + "/"
	old, err := g.call(ctx, http.MethodGet, address+"?fields=id,updated_at", nil)
	if statusOf(err) == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = g.call(ctx, http.MethodPut, address, map[string]any{"posts": []any{map[string]any{"status": "draft", "updated_at": first(old.Get("posts")).Get("updated_at").String()}}})
	return err
}
