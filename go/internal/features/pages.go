package features

var pages = Area{Title: "Pages and page types", Everyday: true, Features: []Feature{
	{
		Name: "Pages", Why: "The page tree with its editor; host code writes pages through the same rules.",
		File:    "host_pages.go",
		Handles: []string{"page:cms.pages*", "CMS.Pages()"},
	},
	{
		Name: "Page types", Why: "Kinds of page with fields of their own, and what each does in the tree and the pages list.",
		File:    "pagetype.go",
		Handles: []string{"Config.PageTypes", "DefaultPageTypes()", "PageType"},
		Parts: []Feature{
			{
				Name: "Typed page fields", Why: "The type works out page.fields itself, typed for the frontend.",
				File:    "pagetype.go",
				Handles: []string{"PageTypeResolver"},
			},
			{
				Name: "Subtypes", Why: "A variant of a type (a service under article) with its own fields and the base's tree rules.",
				File:    "pagetype.go",
				Handles: []string{"Subtype", "ChildSubtyped"},
			},
			{
				Name: "Starter blocks", Why: "A new page of the type starts with blocks instead of empty.",
				File:    "template.go",
				Handles: []string{"PageTemplate"},
			},
			{
				Name: "Place in the tree and the list", Why: "Which parents a type takes, and its tab on the pages list.",
				File:    "page_hierarchy.go",
				Handles: []string{"Nesting", "ListedInAll", "PluralLabeled"},
			},
		},
	},
	{
		Name: "Page pickers", Why: "A field that picks pages: limited to some types, capped, or creating the missing page in place.",
		File:    "page_type_filter.go",
		Handles: []string{"PagesOf()", "PagesMax()", "PagesCreatable()", "cms:page-refs:rebuild", "CMS.RebuildPageRefs()"},
	},
	{
		Name: "Archive pages", Why: "Tag and topic pages stay out of the index while no page picks them.",
		File:    "page_refs.go",
		Handles: []string{"ArchiveType"},
	},
	{
		Name: "Source-backed pages", Why: "One page per object the host keeps in its own tables (a product, a listing), written by a sync.",
		File:    "source_pages.go",
		Handles: []string{"SourceBacked", "SourceAdmin", "SourceSlugged", "CMS.SourcePages()"},
	},
	{
		Name: "System pages", Why: "Pages the site cannot work without (home, errors, search), found by key and not by slug.",
		File:    "system_pages.go",
		Handles: []string{"Config.SystemPages", "SystemOnly", "cms:system-pages", "CMS.SystemPage()", "CMS.SyncSystemPages()", "CMS.InvalidSystemPages()"},
	},
	{
		Name: "Breadcrumbs through another page", Why: "A page at the root for a short URL shows the trail of its category.",
		File:    "pagetype.go",
		Handles: []string{"BreadcrumbParented"},
	},
	{
		Name: "Revisions", Why: "Snapshots of a page's content the editor can go back to.", Switch: "Config.Revisions.Off",
		File:    "revisions.go",
		Handles: []string{"Config.Revisions.*"},
	},
	{
		Name: "Scheduled publishing", Why: "A page goes live and comes down at the times the editor set (Publish at, Unpublish at), with no job to write.",
		File: "admin_page_status.go",
	},
	{
		Name: "Drafts over a published page", Why: "Edits of a page the site shows wait in a draft until someone publishes them, or go live at a set time.", Switch: "Config.Drafts",
		File:    "page_drafts.go",
		Handles: []string{"Config.Drafts"},
		Note:    "Host code (`site.Pages()`) still writes the page itself; shared blocks and layouts have no drafts.",
	},
	{
		Name: "Draft preview links", Why: "A signed link shows a page that is not live, without an admin session.",
		File:    "admin_page_preview.go",
		Handles: []string{"Config.Preview.LinkTTL"},
	},
}}
