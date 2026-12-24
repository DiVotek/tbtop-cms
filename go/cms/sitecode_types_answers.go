package cms

/* The answers of the cms.files operations as describe prints them. The
handlers in sitecode_tools.go build them as maps; the demo scenario
(go-demo/site-code/run.ts) reads the keys back. */

// siteFileState is one file in cms.files.list.
type siteFileState struct {
	Path        string `json:"path"`
	LockVersion int64  `json:"lock_version" desc:"Pass it to cms.files.write."`
	State       string `json:"state" desc:"same, changed or new against the published release."`
	Page        string `json:"page,omitempty" desc:"A pages/ file's page name."`
}

// siteFileList is cms.files.list's answer.
type siteFileList struct {
	Data    []siteFileState `json:"data"`
	Deleted []string        `json:"deleted" desc:"Published files a draft removes."`
}

// siteFileSource is one file in cms.files.read.
type siteFileSource struct {
	Path        string `json:"path"`
	Source      string `json:"source,omitempty" desc:"Without types: the draft source."`
	LockVersion int64  `json:"lock_version,omitempty"`
	Types       string `json:"types,omitempty" desc:"With types: the props the file's components take."`
}

// siteFileSources is cms.files.read's answer.
type siteFileSources struct {
	Data    []siteFileSource `json:"data"`
	Missing []string         `json:"missing" desc:"Paths the site has no file at."`
}

// sitePreview is a page's signed draft links.
type sitePreview struct {
	Page int64             `json:"page"`
	URLs map[string]string `json:"urls" desc:"By locale: the page with every file draft, signed."`
}

// siteSaved is cms.files.write's answer.
type siteSaved struct {
	Saved []struct {
		Path        string `json:"path"`
		LockVersion int64  `json:"lock_version"`
	} `json:"saved"`
	Previews      []sitePreview `json:"previews" desc:"The first pages it changes; cms.files.preview gives any page's."`
	PagesAffected int           `json:"pages_affected"`
	PagesChecked  int           `json:"pages_checked"`
	Warnings      []string      `json:"warnings" desc:"What React logged while rendering."`
	TypesChecked  bool          `json:"types_checked"`
	TextChanges   []any         `json:"text_changes" desc:"The first pages' text and schema.org markup, before and after."`
	OtherDrafts   []string      `json:"other_drafts" desc:"Drafts of others or earlier calls, not published by your paths."`
}

// sitePublished is cms.files.publish's answer.
type sitePublished struct {
	Release    int64    `json:"release"`
	Changed    []string `json:"changed"`
	Added      []string `json:"added"`
	Deleted    []string `json:"deleted"`
	DraftsLeft []string `json:"drafts_left"`
}

// siteReleaseList is cms.files.releases' answer.
type siteReleaseList struct {
	Data []struct {
		ID        int64   `json:"id"`
		Note      string  `json:"note"`
		CreatedAt *string `json:"created_at"`
		Files     int     `json:"files"`
	} `json:"data"`
}

// siteRolledBack is cms.files.rollback's answer.
type siteRolledBack struct {
	Release  int64 `json:"release" desc:"The new release."`
	Restored int64 `json:"restored" desc:"The release it copied."`
}

// sitePreviews is cms.files.preview's answer.
type sitePreviews struct {
	Data []sitePreview `json:"data"`
}
