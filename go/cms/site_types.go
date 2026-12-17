package cms

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/str"
)

/* cms.generated.ts: what the site gets besides a block's props and a page's
fields, each typed from its Go definition as blocks are: a layout's data
(page.layout.data, cms.shell.data) from its ResolveData or its fields, a
collection's entry from its ResolveEntry or its fields, a public settings
group from its fields without the Secret() ones, and the cms prop itself
(cms.settings, cms.shell, locale, languages, systemPages). */

// renderSpec is a block list field of a layout, as the site gets it.
const renderSpec = "z.object({ root: z.string(), elements: z.record(z.string(), z.object({ type: z.string(), props: z.record(z.string(), z.unknown()), children: z.array(z.string()).optional() })) })"

func layoutDataConst(key string) string { return identifier(str.Camel(key)) + "LayoutData" }
func entryConst(key string) string      { return identifier(str.Camel(key)) + "Entry" }
func settingsConst(key string) string   { return identifier(str.Camel(key)) + "Settings" }

// typeName is a const's exported type: shellLayoutData → ShellLayoutData.
func typeName(constName string) string {
	return strings.ToUpper(constName[:1]) + constName[1:]
}

func (g *zodGen) siteFile() string {
	var b strings.Builder
	b.WriteString(generatedHeader + "\nimport { usePage } from \"@inertiajs/react\";\nimport { z } from \"zod\";\n\n")
	b.WriteString("/** A layout's block list field: a render spec, drawn with <CmsBlocks spec={…} />. */\n")
	b.WriteString("export const renderSpec = " + renderSpec + ";\nexport type RenderSpec = z.infer<typeof renderSpec>;\n")

	b.WriteString("\n// Layouts: page.layout.data and cms.shell.data, by layout key.\n")
	var layouts, union []string
	for _, key := range g.c.layoutOrder {
		name := layoutDataConst(key)
		g.writeConst(&b, name, g.layoutData(key))
		layouts = append(layouts, "    "+objectKey(key)+": "+name+",")
		union = append(union, "z.object({ key: z.literal("+jsString(key)+"), data: "+name+" })")
	}
	b.WriteString("\nexport const layoutData = {\n" + strings.Join(layouts, "\n") + "\n} as const;\n")
	b.WriteString("export type LayoutData = { [K in keyof typeof layoutData]: z.infer<(typeof layoutData)[K]> };\n")
	b.WriteString("/** page.layout and cms.shell: the layout's key and data, narrowed by key. */\n")
	b.WriteString("export const cmsLayout = z.discriminatedUnion(\"key\", [" + strings.Join(union, ", ") + "]);\n")
	b.WriteString("export type CmsLayout = z.infer<typeof cmsLayout>;\n")

	b.WriteString("\n// Collections: one entry, as a collection field or rc.Collection gives it.\n")
	var entries []string
	for _, key := range g.c.collectionKeys {
		name := entryConst(key)
		g.writeConst(&b, name, g.entryObject(key, 0))
		entries = append(entries, "    "+objectKey(key)+": "+name+",")
	}
	b.WriteString("\nexport const collectionEntries = {\n" + strings.Join(entries, "\n") + "\n} as const;\n")

	b.WriteString("\n// Public settings groups: cms.settings.{key}, Secret() fields left out.\n")
	var groups []string
	for _, grp := range g.c.groups {
		if !isPublic(grp) {
			continue
		}
		name := settingsConst(grp.Key())
		fields := dataFields(formFields(grp.Fields(admin.NewS(nil))))
		g.writeConst(&b, name, object(g.formFields("Settings group ["+grp.Key()+"]", "", fields, 1), 0))
		groups = append(groups, "    "+objectKey(grp.Key())+": "+typeName(name)+";")
	}

	b.WriteString("\n/** cms.settings: the site.* settings, the contacts, each public group by key; seo.* as stored. */\n")
	b.WriteString("export type CmsSettings = {\n")
	b.WriteString("    \"site.name\"?: string | null;\n    \"site.logo\"?: string | null;\n    \"site.favicon\"?: string | null;\n")
	b.WriteString("    \"site.contacts.phones\": { number: string }[];\n")
	b.WriteString("    \"site.contacts.emails\": { address: string }[];\n")
	b.WriteString("    \"site.contacts.socials\": { label: string; name: string | null; href: string }[];\n")
	for _, line := range groups {
		b.WriteString(line + "\n")
	}
	b.WriteString("} & { [key: `seo.${string}`]: unknown };\n")

	var system []string
	for _, p := range g.c.systemPages {
		if !p.NoURL {
			system = append(system, jsString(p.Key))
		}
	}
	if len(system) == 0 {
		system = []string{"never"}
	}
	b.WriteString("\n/** A system page that has a URL: cms.systemPages holds the live ones. */\n")
	b.WriteString("export type SystemPageKey = " + strings.Join(system, " | ") + ";\n")
	b.WriteString(`
/** The cms prop every site page gets. */
export type CmsProp = {
    settings: CmsSettings;
    locale: string;
    defaultLocale: string;
    /** The languages the site shows. */
    languages: { locale: string; name: string; is_default: boolean }[];
    shell: Extract<CmsLayout, { key: "shell" }>;
    /** Legacy: the shell's block lists as resolved blocks. Read shell.data instead. */
    layout: unknown;
    /** The URL of each live system page, by key. */
    systemPages: Partial<Record<SystemPageKey, string>>;
    debug: boolean;
    strings: { previewBanner: string };
};

/** The cms prop of the page being drawn. */
export function useCms(): CmsProp {
    return usePage<{ cms: CmsProp }>().props.cms;
}

/** The URL of a live system page (the cart, the checkout), null while it has none: it follows a renamed slug. */
export function useSystemPath(key: SystemPageKey): string | null {
    return useCms().systemPages[key] ?? null;
}
`)

	return b.String()
}

func (g *zodGen) writeConst(b *strings.Builder, name, zod string) {
	fmt.Fprintf(b, "export const %s = %s;\nexport type %s = z.infer<typeof %s>;\n", name, zod, typeName(name), name)
}

// layoutData is the layout's data: its ResolveData's output, else its own
// fields by kind; each block list field a render spec.
func (g *zodGen) layoutData(key string) string {
	layout := g.c.layouts[key]
	fields := formFields(layout.Fields(admin.NewS(nil)))
	var blockFields []string
	var own []admin.Field
	for _, f := range fields {
		if f.FieldKind() == BlocksKind {
			blockFields = append(blockFields, f.FieldName())
		} else {
			own = append(own, f)
		}
	}
	var lines []string
	if r := g.c.layoutResolvers[key]; r != nil {
		out := r.Out
		for out.Kind() == reflect.Pointer {
			out = out.Elem()
		}
		if out.Kind() == reflect.Map {
			value := "z.unknown()"
			if out.Elem().Kind() == reflect.Interface {
				g.warnings = append(g.warnings, fmt.Sprintf("Layout [%s]: ResolveData returns %s, so its data is typed as unknown.", key, r.Out))
			} else {
				value = g.goType(out.Elem(), 1)
			}

			return "z.record(z.string(), " + value + ")"
		}
		lines = g.structFields(out, 1)
	} else {
		lines = g.formFields("Layout ["+key+"]", "", own, 1)
	}
	// A block list field replaces whatever ResolveData put under its name.
	lines = slices.DeleteFunc(lines, func(line string) bool {
		name, _, _ := strings.Cut(line, ": ")
		return slices.Contains(blockFields, name)
	})
	for _, name := range blockFields {
		lines = append(lines, objectKey(name)+": renderSpec")
	}

	return object(lines, 0)
}

// entryObject is one entry of the collection: {id, ...} from its
// ResolveEntry's output, else from its fields.
func (g *zodGen) entryObject(key string, depth int) string {
	col := g.c.collections[key]
	fields := []string{"id: z.number()"}
	if r := g.c.entryResolvers[key]; r != nil {
		out := r.Out
		for out.Kind() == reflect.Pointer {
			out = out.Elem()
		}
		if out.Kind() == reflect.Map {
			value := "z.unknown()"
			if out.Elem().Kind() == reflect.Interface {
				g.warnings = append(g.warnings, fmt.Sprintf("Collection [%s]: ResolveEntry returns %s, so its entries are typed as unknown.", key, r.Out))
			} else {
				value = g.goType(out.Elem(), depth+1)
			}

			return "z.object({ id: z.number() }).catchall(" + value + ")"
		}
		for _, line := range g.structFields(out, depth+1) {
			if !strings.HasPrefix(line, "id: ") {
				fields = append(fields, line)
			}
		}

		return object(fields, depth)
	}
	fields = append(fields, g.formFields("Collection ["+key+"]", "", formFields(col.Fields(admin.NewS(nil))), depth+1)...)

	return object(fields, depth)
}
