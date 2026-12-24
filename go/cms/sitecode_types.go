package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/sitetypes"
	"github.com/DiVotek/tbtop-cms/go/cms/uisdk"
)

/* The type check of the site files (Config.SiteCode.TypeScript): esbuild drops
types, so a misspelled prop would render an empty place. TypeScript 7's native
compiler runs over the files in a temporary folder, with the d.ts of what they
may import. A process of its own, as TypeScript has no Go API: about 20 ms and
60 MB for a small site, where TypeScript 6 in moejs kept 400 MB. */

const siteTypesTimeout = 15 * time.Second

// siteRuntimeTypes is the d.ts of @tbtop/site for site files.
const siteRuntimeTypes = `/** The text in the page's language. */
export declare function t(texts: string | Record<string, string>): string;
/** A page's URL; id is a literal. */
export declare function link(id: number): string;
/** A file's URL; id is a literal. */
export declare function media(id: number | string): string;
/** A link inside the site: the next page loads without a reload and the Shell keeps its state. href is link(id) or a path; prefetch "hover" loads it on hover. */
export declare function Link(props: { href: string; children?: import("react").ReactNode; className?: string; prefetch?: boolean | "hover" | "click" | "mount"; preserveScroll?: boolean; replace?: boolean; [attr: string]: unknown }): import("react").ReactElement;
/** The page's row, as a template and data() get it. */
export interface SiteRecord { id: number; type: string; name: string | null; title: string | null; heading: string | null; summary: string | null; body: string; image?: string; url?: string; published_at: string | null; fields: Record<string, any>; /** Its path in each other language of the site, by locale. */ alternates: Record<string, string> }
/** A field of forms/{name}.tsx: export const fields: FormField[] = [...]. */
export interface FormField { name: string; label: string | Record<string, string>; type: "text" | "email" | "tel" | "textarea" | "date" | "time" | "number" | "select" | "checkbox"; required?: boolean; /** What the visitor reads under the field instead of the cms's "Fill in this field." and "Check this value.". */ messages?: { required?: string | Record<string, string>; invalid?: string | Record<string, string> }; options?: (string | { value: string; label: string | Record<string, string> })[]; min?: number; max?: number }
export declare const f: any;
`

// siteTypes are a view's type errors, "components/Faq:3:12: message", and the
// declaration of each file: its props.
type siteTypes struct {
	errs  []string
	files map[string]string
}

// checkSiteTypes is nil without Config.SiteCode.TypeScript.
func (c *CMS) checkSiteTypes(ctx context.Context, files map[string]string) (*siteTypes, error) {
	if c.cfg.SiteCode.TypeScript == "" {
		return nil, nil
	}
	// tsc refuses a project without files: a site before its first one.
	if !slices.ContainsFunc(slices.Collect(maps.Keys(files)), func(p string) bool { return strings.HasSuffix(p, ".tsx") }) {
		return &siteTypes{}, nil
	}
	dir, err := os.MkdirTemp("", "tbtop-types-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := c.writeSiteProject(dir, files); err != nil {
		return nil, err
	}
	deadline, cancel := context.WithTimeout(ctx, siteTypesTimeout)
	defer cancel()
	cmd := exec.CommandContext(deadline, c.cfg.SiteCode.TypeScript, "-p", dir, "--pretty", "false")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if deadline.Err() != nil {
		return nil, fmt.Errorf("the type check took more than %s", siteTypesTimeout)
	}
	if err != nil && !errors.As(err, &exit) {
		return nil, fmt.Errorf("running TypeScript: %w", err)
	}
	types := &siteTypes{errs: siteTypeErrors(string(out)), files: map[string]string{}}
	if exit != nil && len(types.errs) == 0 {
		return nil, fmt.Errorf("TypeScript failed: %s", truncateRunes(string(out), 500))
	}
	for path := range files {
		raw, err := os.ReadFile(filepath.Join(dir, "out", strings.TrimSuffix(path, ".tsx")+".d.ts"))
		if err == nil {
			types.files[path] = strings.TrimSpace(string(raw))
		}
	}

	return types, nil
}

func (c *CMS) writeSiteProject(dir string, files map[string]string) error {
	write := func(path, contents string) error {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return err
		}

		return os.WriteFile(full, []byte(contents), 0o600)
	}
	for path, source := range files {
		if strings.HasSuffix(path, ".tsx") {
			if err := write("site/"+path, source); err != nil {
				return err
			}
		}
	}
	copyTypes := func(from fs.FS, to string) error {
		return fs.WalkDir(from, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := fs.ReadFile(from, path)
			if err != nil {
				return err
			}

			return write(to+path, string(raw))
		})
	}
	if err := copyTypes(sitetypes.Files, ""); err != nil {
		return err
	}
	paths := map[string][]string{
		"@site/*": {"./site/*"}, "react": {"./react/index.d.ts"}, "react/jsx-runtime": {"./react/jsx-runtime.d.ts"}, "csstype": {"./csstype/index.d.ts"},
	}
	for _, source := range files {
		if strings.Contains(source, "@ui-sdk/react/") {
			if err := copyTypes(uisdk.Types(), "node_modules/@ui-sdk/"); err != nil {
				return err
			}

			break
		}
	}
	modules := c.siteTypes()
	for name, dts := range modules {
		file := "modules/" + strings.NewReplacer("@", "", "/", "_").Replace(name) + ".d.ts"
		if err := write(file, dts+"\nexport {};\n"); err != nil {
			return err
		}
		paths[name] = []string{"./" + file}
	}
	// Props an author did not type are any: their names are still checked.
	config, err := json.Marshal(map[string]any{
		"include": []string{"site"},
		"compilerOptions": map[string]any{
			"jsx": "react-jsx", "target": "es2022", "lib": []string{"es2022", "dom", "dom.iterable"}, "module": "esnext", "moduleResolution": "bundler",
			"strict": true, "noImplicitAny": false, "strictNullChecks": false, "useUnknownInCatchVariables": false, "skipLibCheck": true,
			"types": []string{}, "paths": paths, "declaration": true, "emitDeclarationOnly": true, "rootDir": "site", "outDir": "out",
		},
	})
	if err != nil {
		return err
	}

	return write("tsconfig.json", string(config))
}

var siteTypeLine = regexp.MustCompile(`^(?:site/)?(.+)\((\d+),(\d+)\): error (TS\d+: .*)$`)

// siteTypeErrors reads tsc's output in the form of the compile errors: the
// file without .tsx, the line, the column from 0. An indented line explains
// the one above it.
func siteTypeErrors(out string) []string {
	var errs []string
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		if m := siteTypeLine.FindStringSubmatch(line); m != nil {
			column, _ := strconv.Atoi(m[3])
			errs = append(errs, fmt.Sprintf("%s:%s:%d: %s", strings.TrimSuffix(m[1], ".tsx"), m[2], column-1, m[4]))
		} else if strings.HasPrefix(line, " ") && len(errs) > 0 {
			errs[len(errs)-1] += "\n" + line
		}
	}

	return errs
}

var sitePosition = regexp.MustCompile(`^(.+?):\d+:\d+: `)

// newTypeErrors are after's errors that before had not, wherever they moved:
// a file that was wrong already (the host changed a type) must not block an
// edit elsewhere.
func newTypeErrors(after, before []string) (fresh, old []string) {
	key := func(e string) string { return sitePosition.ReplaceAllString(e, "$1 ") }
	known := map[string]int{}
	for _, e := range before {
		known[key(e)]++
	}
	for _, e := range after {
		if known[key(e)] > 0 {
			known[key(e)]--
			old = append(old, e)
		} else {
			fresh = append(fresh, e)
		}
	}

	return fresh, old
}

// siteTypeCheck refuses the type errors an edit brings; the ones that were
// there are warnings.
func (a *apiCall) siteTypeCheck(v, before *siteView) (errs, warnings []string, isChecked bool, err error) {
	after, err := a.c.checkSiteTypes(a, v.files)
	if err != nil || after == nil || len(after.errs) == 0 {
		return nil, nil, after != nil, err
	}
	was, err := a.c.checkSiteTypes(a, before.files)
	if err != nil {
		return nil, nil, false, err
	}
	errs, warnings = newTypeErrors(after.errs, was.errs)

	return errs, warnings, true, nil
}

// siteSignatures are the declarations of the files an agent imports or fills
// in: what props each takes.
func (a *apiCall) siteSignatures(files map[string]string) map[string]string {
	types, err := a.c.checkSiteTypes(a, files)
	if err != nil {
		report(a, err, "reading the site files' types")
	}
	if types == nil {
		return nil
	}
	maps.DeleteFunc(types.files, func(path, _ string) bool {
		return !slices.ContainsFunc([]string{"components/", "ui/", "layout/", "templates/"}, func(p string) bool { return strings.HasPrefix(path, p) })
	})

	return types.files
}
