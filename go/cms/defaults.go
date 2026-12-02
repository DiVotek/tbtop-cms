package cms

// defaultNotFoundIgnore are path fragments the 404 log drops as scanner
// noise (PHP NotFoundNoise::DEFAULT_IGNORE).
var defaultNotFoundIgnore = []string{".php", ".env", "wp-", ".git", ".well-known", "xmlrpc", ".aspx", ".cgi"}

// defaultLanguages is the language a fresh install starts with.
func defaultLanguages() []LanguageRow {
	return []LanguageRow{{
		Name:             "English",
		Locale:           "en",
		IsDefault:        true,
		IsAdminActive:    true,
		IsFrontendActive: true,
	}}
}
