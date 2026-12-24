package features

var blocks = Area{Key: "blocks", Title: "Blocks and fields", Everyday: true, Features: []Feature{
	{
		Name: "Blocks", Why: "The pieces an editor builds a page from, each a Go type with its React component.",
		Handles: []string{"Config.Blocks", "Block", "Labeled", "Described", "Categorized", "Blocks()"},
	},
	{
		Name: "Generated site types", Why: "The frontend build breaks when a block, layout or collection changes shape, not the page.",
		Handles: []string{"cms:blocks:types", "CMS.BlockTypes()", "CMS.BlockTypesFor()", "ZodSchemer", "ZodModule()"},
	},
	{
		Name: "Batched reads", Why: "A page reads each table once, however many blocks ask for its records.",
		Handles: []string{"NewSource()"},
	},
	{
		Name: "Custom field types", Why: "A stored value with its own admin field and resolve (a product picker), reused across blocks.",
		Handles: []string{"Config.FieldTypes", "FieldType", "FieldEditor", "Field()"},
	},
	{
		Name: "Shared blocks", Why: "One block placed on many pages and edited in one place.",
		Handles: []string{"page:cms.shared-blocks*"},
	},
	{
		Name: "Layouts", Why: "What wraps a page (header, footer, banner areas), edited once for every page that uses it.",
		Handles: []string{"Config.Layouts", "Layout", "InLayout", "LayoutCaching", "CMS.Layouts()", "page:cms.layouts*"},
	},
	{
		Name: "Collections", Why: "Entries that are not pages (reviews, team members), with the built-in phones, emails and socials.",
		Handles: []string{"Config.Collections", "Collection", "SingularLabeled", "TitleFielded", "RelatedFielded", "CollectionPick()", "CMS.Entries()", "page:cms.collections*"},
	},
	{
		Name: "Media library", Why: "Files and pictures with sizes and alt texts, on a local or remote disk.",
		Handles: []string{"Config.MediaDisks", "CMS.MediaFiles()", "CMS.MediaImages()", "CMS.MediaImage()", "CMS.FileURL()", "page:media-library"},
	},
}}

var pages = Area{Key: "pages", Title: "Pages and page types", Everyday: true, Features: []Feature{
	{
		Name: "Pages", Why: "The page tree with its editor; host code writes pages through the same rules.",
		Handles: []string{"page:cms.pages*", "CMS.Pages()"},
	},
	{
		Name: "Page types", Why: "Kinds of page with fields of their own, and what each does in the tree and the pages list.",
		Handles: []string{"Config.PageTypes", "DefaultPageTypes()", "PageType"},
		Parts: []Feature{
			{
				Name: "Typed page fields", Why: "The type works out page.fields itself, typed for the frontend.",
				Handles: []string{"PageTypeResolver"},
			},
			{
				Name: "Subtypes", Why: "A variant of a type (a service under article) with its own fields and the base's tree rules.",
				Handles: []string{"Subtype", "ChildSubtyped"},
			},
			{
				Name: "Starter blocks", Why: "A new page of the type starts with blocks instead of empty.",
				Handles: []string{"PageTemplate"},
			},
			{
				Name: "Place in the tree and the list", Why: "Which parents a type takes, and its tab on the pages list.",
				Handles: []string{"Nesting", "ListedInAll", "PluralLabeled"},
			},
		},
	},
	{
		Name: "Page pickers", Why: "A field that picks pages: limited to some types, capped, or creating the missing page in place.",
		Handles: []string{"PagesOf()", "PagesMax()", "PagesCreatable()", "cms:page-refs:rebuild", "CMS.RebuildPageRefs()"},
	},
	{
		Name: "Archive pages", Why: "Tag and topic pages stay out of the index while no page picks them.",
		Handles: []string{"ArchiveType"},
	},
	{
		Name: "Source-backed pages", Why: "One page per object the host keeps in its own tables (a product, a listing), written by a sync.",
		Handles: []string{"SourceBacked", "SourceAdmin", "SourceSlugged", "CMS.SourcePages()"},
	},
	{
		Name: "System pages", Why: "Pages the site cannot work without (home, errors, search), found by key and not by slug.",
		Handles: []string{"Config.SystemPages", "SystemOnly", "cms:system-pages", "CMS.SystemPage()", "CMS.SyncSystemPages()", "CMS.InvalidSystemPages()"},
	},
	{
		Name: "Breadcrumbs through another page", Why: "A page at the root for a short URL shows the trail of its category.",
		Handles: []string{"BreadcrumbParented"},
	},
	{
		Name: "Revisions", Why: "Snapshots of a page's content the editor can go back to.", Switch: "Config.Revisions.Off",
		Handles: []string{"Config.Revisions.*"},
	},
	{
		Name: "Draft preview links", Why: "A signed link shows a page that is not live, without an admin session.",
		Handles: []string{"Config.Preview.LinkTTL"},
	},
}}
