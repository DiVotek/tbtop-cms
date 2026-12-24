package tests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"
)

// mediaAPIClient is the blog whose media library downloads from canned answers.
func mediaAPIClient(t *testing.T, files map[string][]byte) *laraveltest.Client {
	t.Helper()
	fetch := fakeFetch(files)
	client := newTestClient(t,
		bootstrap.OptionsWith(nil, func(p *admin.Panel) { p.Media = &admin.Media{Fetch: fetch} }),
		testEnv(t),
		laraveltest.RefreshDatabase,
		laraveltest.FakeDisk("public"),
	)
	seedScenario(t, client, "blog")

	return client
}

// fakeFetch serves files by URL: HTML for a body that starts with <, a PNG
// otherwise; any other URL is unreachable.
func fakeFetch(files map[string][]byte) func(context.Context, string) (*http.Response, error) {
	return func(_ context.Context, url string) (*http.Response, error) {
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
// library's message, a bad request a 422 on its field, and a read-only
// token a 403.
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

	// The library reads back: an agent finds the file instead of importing it again.
	listed := status(t, as.Get(api+"/media?q=CAT"), 200)
	data := listed["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"] != got["id"] || data[0].(map[string]any)["alt"] != "A cat" || !strings.HasSuffix(data[0].(map[string]any)["url"].(string), ".png") {
		t.Errorf("GET media?q = %v", listed)
	}
	if meta := listed["meta"].(map[string]any); meta["total"] != float64(1) {
		t.Errorf("meta = %v", meta)
	}
	if none := status(t, as.Get(api+"/media?q=dog"), 200); len(none["data"].([]any)) != 0 {
		t.Errorf("q=dog = %v", none)
	}
	if one := status(t, as.Get(fmt.Sprintf("%s/media/%v", api, got["id"])), 200); one["name"] != "Cat" {
		t.Errorf("GET media/{id} = %v", one)
	}
	status(t, as.Get(api+"/media/999"), 404)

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

	reader := issue(t, client, "reader@example.com", "--read")
	status(t, client.WithToken(reader).PostJSON(api+"/media", map[string]any{"url": "https://cdn.example.com/cat.png"}), 403)
	client.AssertDatabaseCount("tbtop_media", 1)
}
