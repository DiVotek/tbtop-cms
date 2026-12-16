<?php

declare(strict_types=1);

return [
    'trashed' => 'In trash',
    'title' => 'Pages',
    'tab_description' => ':tab — categories group content, pages stand alone, articles live under a category.',
    'tabs' => [
        'all' => 'All',
        'deleted' => 'Deleted',
    ],
    'tabs_deleted_description' => 'Pages moved to the trash — restore them or delete permanently.',
    'columns' => [
        'title' => 'Title',
        'type' => 'Type',
        'subtype' => 'Subtype',
        'parent' => 'Parent',
        'status' => 'Status',
        'seo' => 'SEO',
        'updated' => 'Updated',
        'updated_by' => 'Updated by',
        'deleted_at' => 'Deleted',
        'path' => 'Path',
        'source_backed' => 'Source-backed',
    ],
    'status' => [
        'published' => 'Published',
        'draft' => 'Draft',
        'scheduled' => 'Scheduled',
        'expired' => 'Expired',
    ],
    'seo_state' => [
        'fail' => 'Missing',
        'warn' => 'Needs work',
        'pass' => 'Good',
    ],
    // Badge tooltip lines: what this particular page is short of. The full
    // list of checks lives on the page's own SEO tab.
    'seo_state_reasons' => [
        'title' => 'No name and no title',
        'summary' => 'No summary',
        'not_indexable' => 'Excluded from indexing',
    ],
    'types' => [
        'page' => 'Page',
        'category' => 'Category',
        'article' => 'Article',
    ],
    'date_format' => 'M j, Y',
    'empty' => [
        'title' => 'Nothing here yet',
        'description' => 'Create your first page to get started.',
    ],
    'tabs_edit' => [
        'general' => 'General',
        'seo' => 'SEO',
        'add_block' => '+ Add block',
    ],
    'sections' => [
        'content' => 'Content',
        'settings' => 'Settings',
        'publication' => 'Publication',
        'structure' => 'Structure',
        'ordering' => 'Ordering',
        'social' => 'Social networks',
        'image' => 'Image',
        'schema' => 'Structured data',
        'source' => 'Source',
    ],
    'fields' => [
        'name' => 'Name',
        'name_hint' => 'Short name for the admin lists and tree; the site uses it as the breadcrumb and link label.',
        'slug' => 'Slug',
        'slug_edit_hint' => 'Changing the slug changes the page URL; an automatic redirect is created from the old address.',
        'slug_from_source' => 'The address in the default language comes from the page’s object (a product, a variant): change it there; the old address redirects. Other languages’ addresses are changed here.',
        'slug_from_source_only' => 'The page’s address comes from its object (a product, a variant): change it there; the old address redirects.',
        'heading' => 'Heading',
        'heading_hint' => 'The H1 shown on the page itself.',
        'summary' => 'Summary',
        'body' => 'Content',
        'type' => 'Type',
        'subtype' => 'Subtype',
        'subtype_none' => '— none —',
        'source_id' => 'Source ID',
        'source_label' => 'Source',
        'parent' => 'Parent',
        'category' => 'Category',
        'status' => 'Status',
        'published_at' => 'Publish at',
        'published_at_hint' => 'Leave empty to publish immediately.',
        'unpublish_at' => 'Unpublish at',
        'unpublish_at_hint' => 'Leave empty to keep published indefinitely.',
        'sort_order' => 'Sort order',
        'is_indexable' => 'Indexable in search',
        // Hints are deliberately short: a field left empty shows the value it
        // will actually resolve to as its placeholder (see
        // PageForm::computedPlaceholders()). "Falls back to Title, then Name"
        // restated in words what the field already shows, and cost three
        // lines under every input.
        'seo_title' => 'Meta title',
        'seo_title_hint' => 'The clickable headline in search results.',
        'seo_description' => 'Meta description',
        'seo_description_hint' => 'The snippet under the headline in search results.',
        'seo_focus_keyword' => 'Focus keyword',
        'seo_focus_keyword_hint' => 'The query this page should answer. Never shown on the site.',
        // The OG fields carry no hint: their placeholders show what they
        // inherit from the SEO fields above, and the "Social networks"
        // heading already says what they are for.
        'og_title' => 'OG title',
        'og_description' => 'OG description',
        'og_image' => 'OG image',
        'seo_canonical' => 'Canonical URL override',
        'seo_canonical_hint' => 'Advanced use only.',
        'image' => 'Image',
        // Only the keys the current page type offers appear in this select
        // (see PageForm::schemaSection()); everything else — name,
        // description, image, dates, url, author — is derived automatically.
        'schema_type' => 'Structured data kind',
    ],
    'schema_type' => [
        'WebPage' => 'Ordinary page',
        'AboutPage' => 'About us',
        'ContactPage' => 'Contacts',
        'ItemPage' => 'Item page',
        'Article' => 'Article',
        'NewsArticle' => 'News article',
        'BlogPosting' => 'Blog post',
        'CollectionPage' => 'Listing page',
    ],
    'actions' => [
        'new' => 'New',
        'view_on_site' => 'View on site',
        'preview_link' => 'Preview link',
        'preview_link_title' => 'Draft preview link',
        'create' => 'Create',
        'create_title' => 'New page',
        'created' => 'Page created',
        'save' => 'Save',
        'saved' => 'Page saved',
        'delete' => 'Delete',
        'delete_title' => 'Delete page?',
        'delete_confirm' => 'The page will be moved to Deleted, where you can restore it later.',
        'deleted' => 'Page deleted',
        'restore' => 'Restore',
        'restored' => 'Page restored',
        'force_delete' => 'Delete permanently',
        'force_delete_title' => 'Delete permanently?',
        'force_delete_confirm' => 'This cannot be undone.',
        'force_deleted' => 'Page deleted permanently',
        'duplicate' => 'Duplicate',
    ],
    'duplicate' => [
        'name_suffix' => '(copy)',
        'notify' => 'Page duplicated',
    ],
    'blocks' => [
        'section_title' => 'Blocks',
        'type' => 'Block type',
        'active' => 'Active',
        'sort' => 'Order',
        'add' => 'Add',
        'added' => 'Block added (inactive) and saved. Configure and activate it when ready.',
        'remove' => 'Remove block',
        'remove_title' => 'Remove block?',
        'remove_confirm' => 'This cannot be undone.',
        'removed' => 'Block removed',
    ],
    'problem_blocks' => [
        'action' => 'Problem blocks (:count)',
        'title' => 'Problem blocks',
        'description' => 'These blocks are not shown on the site. Their saved data is kept as it is until you delete the row.',
        'reasons' => [
            'unregistered' => 'The block [:kind] no longer exists in the code.',
            'shared_missing' => 'Shared block #:id no longer exists.',
            'shared_kind_mismatch' => 'Shared block #:id is a different kind.',
        ],
        'delete' => 'Delete row',
        'delete_title' => 'Delete this row?',
        'delete_confirm' => 'The row and its saved data are removed from the page. This cannot be undone.',
        'deleted' => 'Row deleted',
    ],
    'starter_blocks' => [
        'section_title' => 'Starter blocks',
        'section_hint' => 'The block structure new pages under this category start with — which block kinds, in which order. Only the structure: each block still starts empty and is filled in on the page itself. New articles and new subcategories each get their own starter — a subcategory\'s own starter overrides this one for everything under it.',
        'tabs' => [
            'article' => 'New articles',
            'category' => 'New subcategories',
        ],
        'empty' => 'No blocks yet.',
        'move_up' => 'Move up',
        'move_down' => 'Move down',
        'reordered' => 'Starter block order saved',
        'added' => 'Block added to the starter',
        'apply' => [
            'article' => 'Apply to existing articles',
            'category' => 'Apply to existing subcategories',
            'title' => 'Apply starter blocks now?',
            // :count is substituted by trans_choice() before the confirm
            // dialog ever renders — it needs the number up front, not as a
            // live placeholder, so PageEditStarterBlocks resolves it at
            // form-build time from StarterBlockSync::affectedCount().
            'confirm_zero' => 'No existing pages belong to this starter yet — nothing to update.',
            'confirm' => 'This changes the block structure on :count existing page|This changes the block structure on :count existing pages that belong to this starter: blocks the starter still defines are left exactly as they are — their content on those pages is not touched. Removing a block from the starter deletes it (and its content) from those pages — this is the only destructive part. New starter blocks are added disabled, ready to fill in. This cannot be undone.',
            'applied' => 'Starter blocks applied to :count page|Starter blocks applied to :count pages',
            'empty' => 'Add at least one block to this starter before applying it.',
        ],
    ],
    'status_bar' => [
        'updated' => 'Updated',
        'created' => 'Created',
        'scheduled_for' => 'Scheduled for :datetime',
        'expired_at' => 'Expired :datetime',
    ],
    'preview' => [
        // The sticky banner the frontend CmsPage shows over a draft opened by its preview link (cms.strings.previewBanner).
        'banner' => 'Draft preview — this page is not published.',
        'field_label' => 'Link',
        'helper' => 'Link is valid for :hours hours.',
        'copy' => 'Copy',
        'close' => 'Close',
        'no_slug' => 'Save a URL slug to get a preview link.',
    ],
    'revisions' => [
        'title' => 'Revisions',
        'empty' => 'No revisions yet.',
        'current' => 'Current',
        'author_unknown' => '—',
        'kinds' => [
            'create' => 'Created',
            'save' => 'Saved',
            'restore' => 'Restored',
        ],
        'restore' => 'Restore',
        'restore_title' => 'Restore this revision?',
        'restore_confirm' => 'Any unsaved changes in this form will be lost. The page will be reverted to this revision\'s content.',
        'restored' => 'Page restored to the selected revision',
    ],
    'conflict' => [
        // On conflict the form resyncs to the winning record (fresh
        // lock_version); the message must say the edits were dropped.
        'message' => 'This page was changed by someone else while you were editing, so your unsaved edits were not applied — the form now shows the latest version. You can restore any earlier version from Revisions.',
    ],
    'leaf_flip' => [
        'to_article_title' => 'Turn this page into an article?',
        'to_article' => 'It now has a category, so it becomes an article: the schema.org type and the type\'s fields switch to the article\'s, and the page moves to the Article tab. Content and SEO texts stay; the address gains the category segment (a redirect is created).',
        'to_page_title' => 'Turn this article into a page?',
        'to_page' => 'Without a category it becomes a standalone page: its category is removed, the schema.org type and the type\'s fields switch to the page\'s, and it moves to the Page tab. Content and SEO texts stay; the address loses the category segment (a redirect is created).',
    ],
    'subtype_change' => [
        'title' => 'Change the subtype?',
        'description' => 'Pages that reference this one through a field that does not accept the new subtype (:count): :pages. They keep the reference and the site keeps listing it, but the field will no longer offer this page in its search.',
        'more' => 'and :count more',
    ],
    'validation' => [
        'article_needs_category' => 'An article lives in a category — choose one.',
        'type_change_subtype' => 'This page has the subtype :subtype, which the new type does not have — clear the subtype first.',
        'parent_cycle' => 'A page cannot be placed under itself or one of its descendants.',
        'type_unregistered' => 'Page type [:type] is not registered.',
        'children_disallowed' => 'Page type [:type] cannot contain existing [:child] child.',
        'parent_required' => 'Page type [:type] requires a parent.',
        'parent_missing' => 'Parent page [:id] is missing or trashed.',
        'parent_disallows_child' => 'Page type [:parent] cannot contain a [:type] child.',
        'depth_exceeded' => 'Nesting depth :depth exceeds maximum :max for type [:type].',
        'subtype_invalid' => ':subtype is not a subtype of :type.',
        'type_is_subtype' => ':type is a subtype of :base: store :base in the type and :type in the subtype.',
        'type_source_backed' => 'Pages of type :type are created by their source, not by hand.',
        'status_invalid' => 'Status [:status] is not a valid page status.',
        'delete_has_children' => 'This page has child pages — move or delete them first.',
        'delete_system' => 'System pages cannot be deleted.',
        'status_change_system' => 'The status of a system page cannot be changed.',
        'system_key_immutable' => 'A system page\'s key cannot be changed.',
        'error_class_immutable' => 'An error page\'s class (4xx/5xx) cannot be changed after creation.',
        'restore_parent_trashed' => 'Restore the parent page first.',
        'unpublish_before_published' => 'Unpublish date must be after the publish date.',
    ],
    'serp_preview' => [
        'section_title' => 'Search preview',
        // The collapsed header. Both numbers ride along so an overflowing
        // title is visible without opening the card — :width/:length are
        // filled in by the block, same as the meters below.
        'summary' => ':width/:widthLimit px · :length/:lengthLimit',
        'expand' => 'Show the snippet',
        'collapse' => 'Hide the snippet',
        'empty_title' => 'No title yet',
        'empty_description' => 'No description yet — search engines will pick their own text from the page.',
        'device' => [
            'desktop' => 'Desktop',
            'mobile' => 'Mobile',
        ],
        // :width/:length/:limit are filled in by the preview block itself —
        // the numbers depend on the selected device and, for the title, on
        // text measured in the browser.
        'meter' => [
            'title_width' => 'Title: :width / :limit px · :length characters',
            'description_length' => 'Description: :length / :limit characters',
            'truncated' => 'Will be cut off',
        ],
    ],
    'og_preview' => [
        'section_title' => 'Social preview',
        'empty_title' => 'No title yet',
        'empty_description' => 'No description yet.',
        'no_image_hint' => 'No image resolved — set one here, on the page image, or as the site default.',
    ],
    'seo_checklist' => [
        'section_title' => 'SEO checklist',
        // Required = the page reads badly in a result list without it.
        // Optional = an improvement to a page already fit to publish.
        'groups' => [
            'required' => 'Required',
            'optional' => 'Worth doing',
        ],
        'status' => [
            'pass' => 'OK',
            'warn' => 'Check',
            'fail' => 'Missing',
        ],
        'labels' => [
            'title' => 'Meta title',
            'description' => 'Meta description',
            'og_image' => 'OG image',
            'indexable' => 'Indexable',
            'canonical' => 'Canonical URL',
            'hreflang' => 'Hreflang coverage',
            'focus_keyword' => 'Focus keyword',
            'focus_keyword_in_title' => 'Keyword in title',
            'focus_keyword_in_description' => 'Keyword in description',
            'focus_keyword_in_heading' => 'Keyword in heading (H1)',
            'focus_keyword_in_slug' => 'Keyword in slug',
            'duplicate_title' => 'Unique title',
            'duplicate_description' => 'Unique description',
        ],
        // Length is reported by the preview meters, which measure the title in
        // pixels — these say only whether the value exists.
        'title' => [
            'fail' => 'The meta title is empty.',
            'pass' => 'Set.',
        ],
        'description' => [
            'fail' => 'The meta description is empty.',
            'pass' => 'Set.',
        ],
        'og_image' => [
            'warn' => 'No OG image resolved — set one here, on the page image, or as the site default.',
            'pass' => 'An OG image is set.',
        ],
        'indexable' => [
            'warn' => 'This published page is set to noindex — make sure that is intentional.',
            'pass' => 'The page is indexable.',
        ],
        'canonical' => [
            'warn' => 'Canonical override points to a different host (:host) than this site.',
            'pass' => 'Canonical URL points to this site.',
        ],
        'hreflang' => [
            'warn' => 'Present in :present but missing in :missing — visitors in those locales won\'t see an alternate.',
            'pass' => 'Present in every active locale (or intentionally locale-specific).',
        ],
        'focus_keyword' => [
            'empty' => 'No focus keyword set — the checks below are skipped.',
        ],
        'focus_keyword_in_title' => [
            'pass' => 'Found in the meta title.',
            'fail' => 'Not found in the meta title.',
        ],
        'focus_keyword_in_description' => [
            'pass' => 'Found in the meta description.',
            'fail' => 'Not found in the meta description.',
        ],
        'focus_keyword_in_heading' => [
            'pass' => 'Found in the heading (H1).',
            'fail' => 'Not found in the heading (H1).',
        ],
        'focus_keyword_in_slug' => [
            'pass' => 'Found in the slug.',
            'fail' => 'Not found in the slug.',
        ],
        'duplicate_title' => [
            'warn' => 'Another page resolves to the same meta title in this locale.',
            'pass' => 'No other page shares this meta title in this locale.',
        ],
        'duplicate_description' => [
            'warn' => 'Another page resolves to the same meta description in this locale.',
            'pass' => 'No other page shares this meta description in this locale.',
        ],
    ],
    'refs' => [
        'invalid' => 'This page cannot be referenced here.',
        'create_needs_parent' => 'Create the first page of this type in Pages: new ones go under the same parent.',
    ],
];
