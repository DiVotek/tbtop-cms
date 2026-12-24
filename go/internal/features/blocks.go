package features

var blocks = Area{Title: "Blocks and fields", Everyday: true, Features: []Feature{
	{
		Name: "Blocks", Why: "The pieces an editor builds a page from, each a Go type with its React component.",
		File:    "block.go",
		Handles: []string{"Config.Blocks", "Block", "Labeled", "Described", "Categorized", "Blocks()"},
	},
	{
		Name: "Generated site types", Why: "The frontend build breaks when a block, layout or collection changes shape, not the page.",
		File:    "blocks_types.go",
		Handles: []string{"cms:blocks:types", "CMS.BlockTypes()", "CMS.BlockTypesFor()", "ZodSchemer", "ZodModule()"},
	},
	{
		Name: "Batched reads", Why: "A page reads each table once, however many blocks ask for its records.",
		File:    "loader.go",
		Handles: []string{"NewSource()"},
	},
	{
		Name: "Custom field types", Why: "A stored value with its own admin field and resolve (a product picker), reused across blocks.",
		File:    "fieldtype.go",
		Handles: []string{"Config.FieldTypes", "FieldType", "FieldEditor", "Field()"},
	},
	{
		Name: "Shared blocks", Why: "One block placed on many pages and edited in one place.",
		File:    "admin_shared.go",
		Handles: []string{"page:cms.shared-blocks*"},
	},
	{
		Name: "Layouts", Why: "What wraps a page (header, footer, banner areas), edited once for every page that uses it.",
		File:    "layout.go",
		Handles: []string{"Config.Layouts", "Layout", "InLayout", "LayoutCaching", "CMS.Layouts()", "page:cms.layouts*"},
	},
	{
		Name: "Collections", Why: "Entries that are not pages (reviews, team members), with the built-in phones, emails and socials.",
		File:    "collection.go",
		Handles: []string{"Config.Collections", "Collection", "SingularLabeled", "TitleFielded", "RelatedFielded", "CollectionPick()", "CMS.Entries()", "page:cms.collections*"},
	},
	{
		Name: "Media library", Why: "Files and pictures with sizes and alt texts, on a local or remote disk.",
		File:    "media.go",
		Handles: []string{"Config.MediaDisks", "CMS.MediaFiles()", "CMS.MediaImages()", "CMS.MediaImage()", "CMS.FileURL()", "page:media-library"},
	},
}}
