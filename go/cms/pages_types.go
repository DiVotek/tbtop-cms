package cms

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/str"
)

/* pages.generated.ts, PHP PageShapeExtractor + PageTypeScriptEmitter: one
page variant per registered type and subtype, discriminated by the literal
(type, subtype) pair, their union cmsPage and pageProps keyed by type or
subtype key. A part's page.fields come from its form, or from the Go type
its ResolveFields returns; a subtype's part goes over its base's. */

// pageCommon are the page prop's keys other than type, subtype and fields.
var pageCommon = []string{
	"id: z.union([z.string(), z.number()])",
	`status: z.enum(["draft", "published"])`,
	"name: z.string().nullable()",
	"title: z.string().nullable()",
	"heading: z.string().nullable()",
	"summary: z.string().nullable()",
	"body: z.string()",
	"image: z.string().nullable()",
	// null for a type without a layout; its data is the layout's resolve output, untyped here.
	"layout: z.object({ key: z.string(), data: z.record(z.string(), z.unknown()) }).nullable()",
}

// pageShape is one page variant.
type pageShape struct {
	key, typ string
	subtype  *string
	// fields are "key: zod" in order; a key both parts have keeps the base's place.
	fields []string
	loose  bool
}

// pagePart is one type's own page.fields.
type pagePart struct {
	names []string
	zod   map[string]string
	loose bool
}

func (g *zodGen) pagesFile() string {
	var shapes []pageShape
	parts := map[string]pagePart{}
	part := func(e *pageTypeEntry) pagePart {
		if p, ok := parts[e.key]; ok {
			return p
		}
		parts[e.key] = g.pagePart(e)

		return parts[e.key]
	}
	for _, key := range g.c.typeOrder {
		entry := g.c.pageTypes[key]
		base := entry.base()
		if base == key {
			shapes = append(shapes, mergeParts(key, key, nil, part(entry)))

			continue
		}
		baseEntry, ok := g.c.pageTypes[base]
		if !ok || baseEntry.isSubtype() {
			g.warnings = append(g.warnings, fmt.Sprintf("Page type [%s]: Base() names [%s], which is not a registered top-level type, so no page variant is written.", key, base))

			continue
		}
		sub := key
		shapes = append(shapes, mergeParts(key, base, &sub, part(baseEntry), part(entry)))
	}

	var b strings.Builder
	b.WriteString(generatedHeader + "\nimport { z } from \"zod\";\n\nconst pageCommon = {\n")
	for _, f := range pageCommon {
		b.WriteString("    " + f + ",\n")
	}
	b.WriteString("};\n\n")
	var pages, props []string
	for _, s := range shapes {
		fields, page := identifier(str.Camel(s.key))+"Fields", identifier(str.Camel(s.key))+"Page"
		subtype := "z.null()"
		if s.subtype != nil {
			subtype = "z.literal(" + jsString(*s.subtype) + ")"
		}
		obj := object(s.fields, 0)
		if s.loose {
			obj = "z.looseObject(" + strings.TrimPrefix(obj, "z.object(")
		}
		fmt.Fprintf(&b, "export const %s = %s;\nexport type %s = z.infer<typeof %s>;\n\n", fields, obj, identifier(str.Studly(s.key))+"Fields", fields)
		pageObj := object([]string{"...pageCommon", "type: z.literal(" + jsString(s.typ) + ")", "subtype: " + subtype, "fields: " + fields}, 0)
		fmt.Fprintf(&b, "export const %s = %s;\nexport type %s = z.infer<typeof %s>;\n\n", page, pageObj, identifier(str.Studly(s.key))+"Page", page)
		pages = append(pages, page)
		props = append(props, "    "+objectKey(s.key)+": "+page+",")
	}
	b.WriteString("export const cmsPage = z.union([" + strings.Join(pages, ", ") + "]);\n")
	b.WriteString("export type CmsPage = z.infer<typeof cmsPage>;\n\n")
	b.WriteString("export const pageProps = {\n")
	for _, p := range props {
		b.WriteString(p + "\n")
	}
	b.WriteString("} as const;\nexport type PageOf<K extends keyof typeof pageProps> = z.infer<(typeof pageProps)[K]>;\n")

	return b.String()
}

// pagePart is a type's page.fields: its ResolveFields' struct, or its form.
func (g *zodGen) pagePart(e *pageTypeEntry) pagePart {
	p := pagePart{zod: map[string]string{}}
	add := func(line string) {
		name, zod, _ := strings.Cut(line, ": ")
		if _, seen := p.zod[name]; !seen {
			p.names = append(p.names, name)
		}
		p.zod[name] = zod
	}
	if e.fields == nil {
		for _, line := range g.formFields(e.key, "", formFields(e.pageType.Fields(admin.NewS(nil))), 1) {
			add(line)
		}

		return p
	}
	out := e.fields.Out
	for out.Kind() == reflect.Pointer {
		out = out.Elem()
	}
	if out.Kind() != reflect.Struct || out == reflect.TypeFor[time.Time]() {
		g.warnings = append(g.warnings, fmt.Sprintf("Page type [%s]: ResolveFields returns %s, so its page.fields accept any key, typed as unknown.", e.key, e.fields.Out))
		p.loose = true

		return p
	}
	for _, line := range g.structFields(out, 1) {
		add(line)
	}

	return p
}

// mergeParts lays the subtype's part over its base's.
func mergeParts(key, typ string, subtype *string, parts ...pagePart) pageShape {
	s := pageShape{key: key, typ: typ, subtype: subtype}
	var names []string
	zod := map[string]string{}
	for _, p := range parts {
		for _, name := range p.names {
			if _, seen := zod[name]; !seen {
				names = append(names, name)
			}
			zod[name] = p.zod[name]
		}
		s.loose = s.loose || p.loose
	}
	for _, name := range names {
		s.fields = append(s.fields, name+": "+zod[name])
	}

	return s
}

func jsString(s string) string {
	raw := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)

	return `"` + raw + `"`
}
