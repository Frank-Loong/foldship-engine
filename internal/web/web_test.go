package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Frank-Loong/foldship-engine/internal/render"
)

func serve(t *testing.T, header map[string]string, body string) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for name, value := range header {
			w.Header().Set(name, value)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server.URL + "/a/b"
}

func TestPreview(t *testing.T) {
	html := map[string]string{"Content-Type": "text/html; charset=utf-8"}
	address := serve(t, html, `<title>Site</title><meta property="og:title" content="网页 &amp; 标题"><META content='It’s "here"' name=description><meta property=og:image content="../c.png">`)
	want := render.Preview{Title: "网页 & 标题", Description: `It’s "here"`, Image: strings.TrimSuffix(address, "a/b") + "c.png"}
	if got := Preview(t.Context(), address); got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	address = serve(t, html, `<title>Site</title><meta property="og:title" content="网页卡片标题"><meta property="og:description" content="链接会显示网站的标题、简介和封面，离开本站前就能看到内容概要。">`)
	if got := Preview(t.Context(), address); got.Description == "" || got.Image != "" {
		t.Errorf("got %+v", got)
	}
	address = serve(t, html, "<title>\n Only a title </title>")
	if got := Preview(t.Context(), address); got != (render.Preview{Title: "Only a title"}) {
		t.Errorf("got %+v", got)
	}
	address = serve(t, html, `<title>x</title><meta property="og:image" content="javascript:alert(1)">`+strings.Repeat("字", pageSize/3))
	if got := Preview(t.Context(), address); got != (render.Preview{Title: "x"}) {
		t.Errorf("got %+v", got)
	}
	if got := Preview(t.Context(), serve(t, map[string]string{"Content-Type": "image/png"}, "<title>x</title>")); got != (render.Preview{}) {
		t.Errorf("got %+v", got)
	}
}

func TestCanFrame(t *testing.T) {
	for header, want := range map[string]bool{
		"X-Other: 1":            true,
		"X-Frame-Options: DENY": false,
		"Content-Security-Policy: default-src 'self'; frame-ancestors 'self'": false,
		"Content-Security-Policy: frame-ancestors *":                          true,
		"Content-Security-Policy: default-src 'self'":                         true,
	} {
		name, value, _ := strings.Cut(header, ": ")
		if got := CanFrame(t.Context(), serve(t, map[string]string{name: value}, "")); got != want {
			t.Errorf("%s: %v", header, got)
		}
	}
}

func TestMessagesDoNotShowSignatures(t *testing.T) {
	_, err := Text(t.Context(), "http://127.0.0.1:1/file?X-Amz-Signature=secret", 10)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
	if _, err = Text(t.Context(), serve(t, nil, "more than ten letters"), 10); err == nil {
		t.Error("too large")
	}
}
