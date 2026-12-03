package cms

import (
	"context"
)

/* What a package beside the cms reads from it to fit in: the site's
languages and the media library's files. A port of what such PHP packages
take from Languages and Media/MediaResource. */

// Languages are the site's languages out of the trash, in their order; the
// default one has IsDefault.
func (c *CMS) Languages(ctx context.Context) ([]LanguageRow, error) {
	return c.store.languages(ctx)
}

// DefaultLocale is the default language's locale: the one content is written
// in first and every lookup falls back to; "" when the site has none yet.
func (c *CMS) DefaultLocale(ctx context.Context) (string, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return "", err
	}

	return defaultLocale(languages), nil
}

// MediaFile is a media library file as another package's admin shows or
// checks it.
type MediaFile struct {
	ID   int64
	URL  string
	Mime string
}

// IsImage reports whether the file is an image.
func (f MediaFile) IsImage() bool { return len(f.Mime) > 6 && f.Mime[:6] == "image/" }

// MediaFiles are the library files of ids, in one query; an id that is not
// in the library (or has no URL) is left out.
func (c *CMS) MediaFiles(ctx context.Context, ids []int64) (map[int64]MediaFile, error) {
	rows, err := c.store.media(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]MediaFile, len(rows))
	for i := range rows {
		url, ok := c.mediaURL(&rows[i])
		if !ok {
			continue
		}
		file := MediaFile{ID: rows[i].ID, URL: url}
		if rows[i].Mime != nil {
			file.Mime = *rows[i].Mime
		}
		out[file.ID] = file
	}

	return out, nil
}
