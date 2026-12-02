package cms

// EditorContext is what a field type's Editor gets: the locales the page
// editor edits in.
type EditorContext struct {
	// Locale is the admin's default content locale.
	Locale string
	// Locales are the admin-active locales, the default first.
	Locales []string
}
