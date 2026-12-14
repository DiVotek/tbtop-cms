package cms

import (
	"context"
	"errors"
)

/* What a package beside the cms reads from it to fit in: the site's languages
and the media library's files. */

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

// MediaImages are the library items of ids as an <img>, as rc.MediaImage
// gives them inside a page (src, the srcset of its smaller copies, size,
// alt), for what renders a picture away from a page: a JSON route, a mail.
// One query; an id not in the library (or with no URL) is left out. Inside
// a page (ctx a ResolveContext or made from one) the items are read with
// the request's other loads.
func (c *CMS) MediaImages(ctx context.Context, ids []int64) (map[int64]MediaImage, error) {
	out := map[int64]MediaImage{}
	if len(ids) == 0 {
		return out, nil
	}
	if rc := resolvingFrom(ctx); rc != nil {
		loaded, err := rc.LoadMany(mediaSource, ids)
		if !errors.Is(err, ErrLoadOutsideResolve) {
			for id, row := range loaded {
				if image, ok := c.mediaImage(row); ok {
					out[id] = image
				}
			}

			return out, err
		}
	}
	rows, err := c.store.media(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if image, ok := c.mediaImage(&rows[i]); ok {
			out[rows[i].ID] = image
		}
	}

	return out, nil
}

// MediaImage is one library item as an <img>; false when id is not in the
// library. For many ids, MediaImages reads them in one query.
func (c *CMS) MediaImage(ctx context.Context, id int64) (MediaImage, bool, error) {
	images, err := c.MediaImages(ctx, []int64{id})
	image, ok := images[id]

	return image, ok, err
}
