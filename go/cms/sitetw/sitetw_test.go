package sitetw

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The bundled compiler builds utilities, variants, arbitrary values and the
// host's own theme from a component's source.
func TestCompile(t *testing.T) {
	src := "<div className={`p-6 rounded-xl bg-brand md:grid-cols-3 hover:bg-emerald-700 w-[calc(100%-1rem)] ${on ? \"text-white\" : \"\"}`}>"
	entry := DefaultEntry + "\n@theme { --color-brand: #6d28d9; }"
	started := time.Now()
	css, err := Compile(context.Background(), entry, Candidates(src))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compiled in %s, %d bytes", time.Since(started), len(css))
	for _, want := range []string{".p-6", ".rounded-xl", "--color-brand: #6d28d9", ".bg-brand", `.md\:grid-cols-3`, `.hover\:bg-emerald-700`, `.w-\[calc\(100\%-1rem\)\]`, ".text-white"} {
		if !strings.Contains(css, want) {
			t.Errorf("no %s in\n%s", want, css)
		}
	}
	if _, err := Compile(context.Background(), `@import "./fonts.css";`, nil); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("a foreign import = %v", err)
	}
}
