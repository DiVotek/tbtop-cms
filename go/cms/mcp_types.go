package cms

/* The answers of the cms's operations as describe prints them: a script
knows the keys it reads next (page.blocks, list.items) without a call to
look. The handlers build the answers; go-demo's tests hold the two
together. */

// pageView is a page as cms.pages.get and cms.pages.list give it.
type pageView struct {
	ID           int64                 `json:"id"`
	ParentID     *int64                `json:"parent_id"`
	Type         string                `json:"type"`
	Subtype      *string               `json:"subtype"`
	ChildType    *string               `json:"child_type" desc:"A category's: the type a new child page takes."`
	Status       string                `json:"status" desc:"draft or published."`
	DisplayState string                `json:"display_state" desc:"draft, scheduled, published or expired now."`
	PublishedAt  *string               `json:"published_at"`
	UnpublishAt  *string               `json:"unpublish_at"`
	IsIndexable  bool                  `json:"is_indexable"`
	Image        *int64                `json:"image" desc:"A media id."`
	OgImage      *int64                `json:"og_image" desc:"A media id."`
	Translations map[string]pageTexts  `json:"translations" desc:"By locale."`
	Fields       any                   `json:"fields" desc:"The page type's own fields by key, as cms.site.describe lists them."`
	URL          map[string]*string    `json:"url" desc:"By locale; null where the page has no address."`
	PreviewURL   map[string]*string    `json:"preview_url" desc:"By locale: a signed link to the draft while the page is not live or has edits not published yet."`
	CreatedAt    *string               `json:"created_at"`
	UpdatedAt    *string               `json:"updated_at"`
	ExternalID   *string               `json:"external_id"`
	LockVersion  int64                 `json:"lock_version" desc:"Pass it to the next write."`
	Schema       map[string]any        `json:"schema" desc:"Its JSON-LD type and facts."`
	Blocks       []blockView           `json:"blocks" desc:"In order; send them back to cms.pages.setBlocks as they are, changed."`
	Draft        *bool                 `json:"draft,omitempty" desc:"On a site that keeps drafts: the page has edits not published yet, and this answer includes them."`
	PublishAt    *string               `json:"publish_at,omitempty" desc:"When those edits go live by themselves."`
	Starters     map[string][]blockRef `json:"starter_blocks,omitempty" desc:"A category's: by child type, the blocks a new child page starts with."`
}

// pageBrief is a page as cms.pages.list gives it: enough to pick the pages
// to read whole with cms.pages.get.
type pageBrief struct {
	ID           int64              `json:"id"`
	ParentID     *int64             `json:"parent_id"`
	Type         string             `json:"type"`
	Subtype      *string            `json:"subtype"`
	Status       string             `json:"status" desc:"draft or published."`
	DisplayState string             `json:"display_state" desc:"draft, scheduled, published or expired now."`
	Name         map[string]*string `json:"name" desc:"By locale."`
	URL          map[string]*string `json:"url" desc:"By locale; null where the page has no address."`
	UpdatedAt    *string            `json:"updated_at"`
	LockVersion  int64              `json:"lock_version"`
	Draft        bool               `json:"draft,omitempty" desc:"It has edits not published yet; the rest here includes them."`
	Blocks       []string           `json:"blocks" desc:"Its block kinds, in order."`
	SEOMissing   []string           `json:"seo_missing" desc:"SEO texts it lacks in the locales the site shows: \"uk.title\", \"en.description\"."`
}

// pageTexts are a page's texts in one locale.
type pageTexts struct {
	Name    *string        `json:"name"`
	Heading *string        `json:"heading"`
	Summary *string        `json:"summary"`
	Body    *string        `json:"body" desc:"HTML."`
	Slug    *string        `json:"slug"`
	SEO     map[string]any `json:"seo" desc:"title, description, og_title, og_description, canonical, focus_keyword."`
}

// blockView is one block of a page or a layout area.
type blockView struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Active     bool           `json:"active"`
	Registered *bool          `json:"registered,omitempty" desc:"false: a kind the site no longer has; kept as stored."`
	Shared     *int64         `json:"shared,omitempty" desc:"A shared block placed here: its data is the shared block's."`
	Data       map[string]any `json:"data,omitempty" desc:"Field values by key; translatable ones by locale. A repeater's value is its whole list of rows: a write replaces it, so send every row with every locale."`
}

// blockRef is a block by id and kind.
type blockRef struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// pageWritten is what a page write answers without return: "page".
type pageWritten struct {
	ID           int64              `json:"id"`
	Type         string             `json:"type"`
	Subtype      *string            `json:"subtype"`
	Status       string             `json:"status"`
	DisplayState string             `json:"display_state"`
	LockVersion  int64              `json:"lock_version" desc:"Pass it to the next write."`
	URL          map[string]*string `json:"url"`
	PreviewURL   map[string]*string `json:"preview_url"`
	Draft        *bool              `json:"draft,omitempty" desc:"On a site that keeps drafts: true while the page has edits visitors do not see yet."`
	PublishAt    *string            `json:"publish_at,omitempty" desc:"When those edits go live by themselves."`
	Blocks       []blockRef         `json:"blocks"`
	Changes      []blockMoved       `json:"changes,omitempty" desc:"cms.pages.updateBlock: the values it moved."`
}

// blockMoved is one value a block write moved.
type blockMoved struct {
	Path string `json:"path" desc:"In the block: data.title.uk, data.items.2.answer.en, active."`
	Was  any    `json:"was" desc:"A long text cut to 80 characters."`
	Now  any    `json:"now"`
}

type pageCheck struct {
	ID     int64        `json:"id"`
	OK     bool         `json:"ok" desc:"No error: the page may be published."`
	Issues []checkFound `json:"issues"`
}

type checkFound struct {
	Level   string `json:"level" desc:"error or warning."`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type pageMarkdown struct {
	ID       int64  `json:"id"`
	Locale   string `json:"locale"`
	Status   string `json:"status" desc:"draft or published."`
	Markdown string `json:"markdown"`
}

type settingsGroup struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type settingsView struct {
	Key    string         `json:"key"`
	Label  string         `json:"label"`
	Fields []string       `json:"fields" desc:"key (label): kind, flags."`
	Values map[string]any `json:"values" desc:"By key; translatable ones by locale; a secret only says whether it is set."`
}

// entryView is a collection entry.
type entryView struct {
	ID          int64          `json:"id"`
	Status      string         `json:"status" desc:"published or draft."`
	LockVersion int64          `json:"lock_version"`
	Title       string         `json:"title"`
	Data        map[string]any `json:"data" desc:"Field values by key; translatable ones by locale."`
	CreatedAt   *string        `json:"created_at"`
	UpdatedAt   *string        `json:"updated_at"`
}

type entryWrite struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	LockVersion int64  `json:"lock_version" desc:"Pass it to the next write."`
	Title       string `json:"title"`
}

type layoutView struct {
	Key    string                 `json:"key"`
	Label  string                 `json:"label"`
	Fields []string               `json:"fields" desc:"Its own values: key (label): kind, flags."`
	Values map[string]any         `json:"values"`
	Areas  map[string][]blockView `json:"areas" desc:"Each area's blocks, in order."`
}

type layoutAreaWrite struct {
	Layout string      `json:"layout"`
	Area   string      `json:"area"`
	Blocks []blockView `json:"blocks"`
}

type sharedBrief struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Uses        int64  `json:"uses" desc:"How many pages and layout areas place it."`
	LockVersion int64  `json:"lock_version"`
}

type sharedView struct {
	sharedBrief
	Data map[string]any `json:"data" desc:"Field values of its kind; translatable ones by locale."`
}

type sharedWrite struct {
	ID          int64 `json:"id"`
	LockVersion int64 `json:"lock_version" desc:"Pass it to the next write."`
}

type mediaView struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	URL       string  `json:"url"`
	Alt       *string `json:"alt"`
	Mime      *string `json:"mime"`
	Width     *int64  `json:"width"`
	Height    *int64  `json:"height"`
	Size      int64   `json:"size" desc:"Bytes."`
	CreatedAt *string `json:"created_at"`
}

type mediaImported struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
}

type redirectView struct {
	ID         int64   `json:"id"`
	Locale     *string `json:"locale"`
	FromPath   string  `json:"from_path"`
	ToPath     string  `json:"to_path"`
	StatusCode int     `json:"status_code"`
	IsAuto     bool    `json:"is_auto" desc:"Made by the cms when a page moved."`
	IsOwn      bool    `json:"is_own" desc:"Made by this token: only those change here."`
	CreatedAt  *string `json:"created_at"`
}

type submissionView struct {
	ID         int64          `json:"id"`
	Form       string         `json:"form"`
	PageID     *int64         `json:"page_id"`
	BlockID    string         `json:"block_id"`
	Locale     string         `json:"locale"`
	Status     string         `json:"status"`
	LeadStatus string         `json:"lead_status"`
	Error      *string        `json:"error"`
	Fields     map[string]any `json:"fields" desc:"What the visitor sent, by field."`
	CreatedAt  *string        `json:"created_at"`
	HandledAt  *string        `json:"handled_at"`
}

type opDone struct {
	OK bool `json:"ok"`
}
