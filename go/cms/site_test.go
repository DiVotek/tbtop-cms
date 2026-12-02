package cms

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

func TestSafeHref(t *testing.T) {
	for href, want := range map[string]bool{
		"/about":                  true,
		"https://example.com":     true,
		"mailto:a@b.c":            true,
		"tel:+380":                true,
		"viber://chat?number=1":   true,
		"javascript:alert(1)":     false,
		" java\tscript:alert(1)":  false,
		"data:text/html,x":        false,
		"\x01javascript:alert(1)": false,
	} {
		if got := SafeHref(href); got != want {
			t.Errorf("SafeHref(%q) = %v, want %v", href, got, want)
		}
	}
}

func TestAcceptsMarkdown(t *testing.T) {
	for accept, want := range map[string]bool{
		"text/markdown":                             true,
		"text/markdown, text/html":                  true,
		"text/html, text/markdown":                  false,
		"text/html;q=0.5, text/markdown":            true,
		"text/markdown;q=0, */*":                    false,
		"text/html,application/xhtml+xml,*/*;q=0.8": false,
		"": false,
	} {
		if got := acceptsMarkdown(accept, false); got != want {
			t.Errorf("acceptsMarkdown(%q) = %v, want %v", accept, got, want)
		}
	}
	if acceptsMarkdown("text/markdown", true) {
		t.Error("an Inertia visit got markdown")
	}
}

func TestVerificationToken(t *testing.T) {
	for raw, want := range map[string]any{
		"abc-123_X=": "abc-123_X=",
		`<meta name="google-site-verification" content="tok" />`: "tok",
		`<meta name="msvalidate.01" content="tok" />`:            nil,
		"has space": nil,
	} {
		if got := verificationToken(raw, "google-site-verification"); got != want {
			t.Errorf("verificationToken(%q) = %v, want %v", raw, got, want)
		}
	}
}

type resolvingBlock struct{}

func (resolvingBlock) Kind() string                                { return "x" }
func (resolvingBlock) Form(*admin.S) []admin.Node                  { return nil }
func (resolvingBlock) Resolve(*ResolveContext, Input) (any, error) { return nil, nil }

func TestABlockWithResolveMustBeWrapped(t *testing.T) {
	if _, err := build(Config{Blocks: []Block{resolvingBlock{}}}); err == nil {
		t.Fatal("an unwrapped block with Resolve was registered")
	}
	if _, err := build(Config{Blocks: []Block{WithResolve(resolvingBlock{})}}); err != nil {
		t.Fatal(err)
	}
}
