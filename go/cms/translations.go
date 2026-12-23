package cms

import (
	"embed"
	"io/fs"
)

// laravelTranslations are laravel-go's own messages (validation errors,
// pagination, login throttling, password reset mails) in the languages the
// cms speaks besides English, registered with app.Translations. A host's
// lang/{locale}.json translating the same text wins, so a host words them
// its own way without touching the cms.
//
//go:embed translations/*.json
var laravelTranslations embed.FS

func translationFiles() fs.FS {
	files, err := fs.Sub(laravelTranslations, "translations")
	if err != nil {
		panic(err)
	}

	return files
}
