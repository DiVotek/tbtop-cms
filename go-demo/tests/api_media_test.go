package tests

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"
)

// mediaAPIClient is the blog whose media library downloads from canned answers.
func mediaAPIClient(t *testing.T, files map[string][]byte) *laraveltest.Client {
	t.Helper()
	fetch := func(_ context.Context, url string) (*http.Response, error) {
		body, ok := files[url]
		if !ok {
			return nil, errors.New("unreachable")
		}
		kind := "image/png"
		if bytes.HasPrefix(body, []byte("<")) {
			kind = "text/html"
		}

		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body))}, nil
	}
	client := laraveltest.New(t,
		bootstrap.OptionsWith(nil, func(p *admin.Panel) { p.Media = &admin.Media{Fetch: fetch} }),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("public"),
	)
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)

	return client
}

func pngImage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// POST media imports a public file into the library, as PHP MediaController:
// 201 with its id and absolute URL; a refused file is a 422 with the
// library's message, a bad request a 422 on its field, and a token without
// the media action or reaching no page a 403.
func TestTheAPIImportsMediaFromAURL(t *testing.T) {
	client := mediaAPIClient(t, map[string][]byte{
		"https://cdn.example.com/cat.png": pngImage(t),
		"https://cdn.example.com/page":    []byte("<html>"),
	})
	as := client.WithToken(goldenToken)

	got := status(t, as.PostJSON(api+"/media", map[string]any{"url": "https://cdn.example.com/cat.png", "name": "Cat", "alt": "A cat"}), 201)
	if url, _ := got["url"].(string); !strings.HasPrefix(url, "http") || !strings.HasSuffix(url, ".png") {
		t.Errorf("url = %v", got["url"])
	}
	client.AssertDatabaseHas("tbtop_media", map[string]any{"id": got["id"], "name": "Cat", "alt": "A cat"})

	refused := status(t, as.PostJSON(api+"/media", map[string]any{"url": "https://cdn.example.com/page"}), 422)
	if refused["message"] != "This file type is not allowed." {
		t.Errorf("refusal = %v", refused)
	}
	status(t, as.PostJSON(api+"/media", map[string]any{"url": "http://127.0.0.1/a.png"}), 422)
	invalid := status(t, as.PostJSON(api+"/media", map[string]any{"url": "ftp://x/a.png", "alt": 5}), 422)
	errs, _ := invalid["errors"].(map[string]any)
	if _, ok := errs["url"]; !ok {
		t.Errorf("errors = %v, want url", errs)
	}
	if _, ok := errs["alt"]; !ok {
		t.Errorf("errors = %v, want alt", errs)
	}

	reader := issue(t, client, "reader@example.com", "--parents=10 --actions=read")
	status(t, client.WithToken(reader).PostJSON(api+"/media", map[string]any{"url": "https://cdn.example.com/cat.png"}), 403)
	client.AssertDatabaseCount("tbtop_media", 1)
}
