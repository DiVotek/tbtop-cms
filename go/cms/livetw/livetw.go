// Package livetw compiles Tailwind CSS v4 for live components in QuickJS
// (wazero, no Node): Tailwind's own compiler, bundled by gen.go, builds the
// CSS of the class names found in a component's source against the host's
// Tailwind entry (its @theme), so classes an agent writes at runtime are
// styled though the host's CSS was built without them.
package livetw

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fastschema/qjs"
)

//go:generate go run gen.go

var (
	//go:embed tailwind.js
	compilerJS string
	//go:embed index.css
	indexCSS string
	//go:embed theme.css
	themeCSS string
	//go:embed preflight.css
	preflightCSS string
	//go:embed utilities.css
	utilitiesCSS string
)

// DefaultEntry is the Tailwind entry without the host's: the default theme
// and the utilities, no preflight (the host's CSS has it).
const DefaultEntry = `@import "tailwindcss/theme" layer(theme);
@import "tailwindcss/utilities" layer(utilities);`

// Limits bound one compile.
var Limits = struct {
	Memory int
	Time   time.Duration
}{Memory: 128 << 20, Time: 10 * time.Second}

// Compile builds the CSS of candidates against entry, a Tailwind v4 entry
// stylesheet: @import of tailwindcss (or its theme, preflight, utilities),
// @theme, @utility, @custom-variant and plain CSS; no @plugin or other files.
func Compile(ctx context.Context, entry string, candidates []string) (out string, err error) {
	files, err := json.Marshal(map[string]string{
		"tailwindcss": indexCSS, "tailwindcss/index.css": indexCSS,
		"tailwindcss/theme": themeCSS, "tailwindcss/theme.css": themeCSS,
		"tailwindcss/preflight": preflightCSS, "tailwindcss/preflight.css": preflightCSS,
		"tailwindcss/utilities": utilitiesCSS, "tailwindcss/utilities.css": utilitiesCSS,
	})
	if err != nil {
		return "", err
	}
	css, _ := json.Marshal(entry)
	list, _ := json.Marshal(candidates)
	deadline, cancel := context.WithTimeout(ctx, Limits.Time)
	defer cancel()
	rt, err := qjs.New(qjs.Option{MemoryLimit: Limits.Memory, Context: deadline, CloseOnContextDone: true})
	if err != nil {
		return "", err
	}
	defer func() {
		defer func() { _ = recover() }()
		rt.Close()
	}()
	defer func() {
		if p := recover(); p != nil {
			out, err = "", fmt.Errorf("tailwind stopped: %v", p)
		}
	}()
	vm := rt.Context()
	if _, err := vm.Eval("tailwind.js", qjs.Code(compilerJS)); err != nil {
		return "", fmt.Errorf("loading tailwind: %w", err)
	}
	result, err := vm.Eval("build.js", qjs.Code(fmt.Sprintf("await __tw(%s, %s, %s)", css, files, list)), qjs.FlagAsync())
	if deadline.Err() != nil {
		return "", fmt.Errorf("tailwind took more than %s", Limits.Time)
	}
	if err != nil {
		return "", err
	}
	defer result.Free()

	return result.String(), nil
}

// token is a run of characters a class name can hold.
var token = regexp.MustCompile(`[^\s"'` + "`" + `{}<>;=\\]+`)

// Candidates are the possible class names in source, as Tailwind's scanner
// would find them: every run between quotes, braces and spaces, with
// trailing punctuation trimmed too. Tailwind drops those that are not one.
func Candidates(source string) []string {
	seen := map[string]bool{}
	for _, t := range token.FindAllString(source, -1) {
		for _, c := range []string{t, strings.TrimRight(t, ",)."), strings.TrimLeft(strings.TrimRight(t, ",)."), "(")} {
			if c != "" && len(c) < 200 {
				seen[c] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	slices.Sort(out)

	return out
}
