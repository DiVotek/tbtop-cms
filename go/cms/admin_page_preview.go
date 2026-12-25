package cms

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

/* Draft previews: a page
that is not live (draft, scheduled or expired) answers on its own path to a
cms admin or to a request carrying a valid signed link, with isPreview set and
noindex. A page's draft (Config.Drafts) answers the same way at ?draft=1. The
editor hands out the signed links per site locale. */

func (c *CMS) previewTTL() time.Duration {
	if c.cfg.Preview.LinkTTL > 0 {
		return c.cfg.Preview.LinkTTL
	}

	return 72 * time.Hour
}

// draftParam asks the site for a page with its draft over it.
const draftParam = "draft"

// asksDraft reports a request for the draft: ?draft=1.
func (r siteRequest) asksDraft() bool {
	query, err := url.ParseQuery(r.query())

	return err == nil && query.Get(draftParam) == "1"
}

// previewLink is the signed, time-limited URL of path in locale; with draft
// it shows the page's draft.
func (c *CMS) previewLink(ctx context.Context, path, locale, def string, draft bool) (string, error) {
	var query url.Values
	if draft {
		query = url.Values{draftParam: {"1"}}
	}
	escaped := (&url.URL{Path: c.urlPath(path, locale, def)}).EscapedPath()

	return urls.TemporarySignedURL(ctx, escaped, c.previewTTL(), query)
}

// canPreview reports a page the signed link would show: one not live.
func canPreview(page *PageRow, at time.Time) bool { return !page.IsLive(at) }

// hasPreviewAccess: a user allowed into the cms admin, or a valid signature.
func (c *CMS) hasPreviewAccess(r *web.Request) (bool, error) {
	if userID := auth.ID(r.Context()); userID != "" {
		admin, err := c.IsAdmin(r.Context(), userID)
		if err != nil || admin {
			return admin, err
		}
	}

	return urls.Verify(r, r.URL) == nil, nil
}

// previewLocales are the site locales, in order, where the page has a path.
func (c *CMS) previewLocales(ctx context.Context, page *PageRow) ([]LanguageRow, map[string]string, string, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	slugs, err := c.store.slugs(ctx, []int64{page.ID})
	if err != nil {
		return nil, nil, "", err
	}
	paths := map[string]string{}
	var out []LanguageRow
	for _, l := range languages {
		if !l.IsFrontendActive {
			continue
		}
		if row := findSlug(slugs, l.Locale); row != nil {
			paths[l.Locale] = row.Path
			out = append(out, l)
		}
	}

	return out, paths, defaultLocale(languages), nil
}

func previewField(locale string) string { return "previewUrl_" + locale }

// previewLinkAction is the status bar's "Preview link": only for a page that is
// not live, or has a draft, and is not an error page. The modal shows one read-only link per locale
// with a path, signed when it opens; Copy signs the first again. The query
// keeps the default NeedRow: the Go admin cannot declare no needs ([]).
func (c *CMS) previewLinkAction(s *admin.S, ctx *admin.PageCtx, page *PageRow, draft bool) (*admin.ActionBuilder, error) {
	if (page.IsLive(now(ctx)) && !draft) || page.isErrorPage() {
		return nil, nil
	}
	locales, paths, def, err := c.previewLocales(ctx, page)
	if err != nil {
		return nil, err
	}
	t := ctx.Ctx
	closeAction := s.Action("pagePreviewLinkClose").Label(tr(t, "pages.preview.close")).
		Handle(func(*admin.ActionCtx) (admin.Outcome, error) { return admin.NewEffects().CloseModal(), nil })
	var body []admin.Node
	if len(locales) == 0 {
		body = []admin.Node{
			s.DisplayText(tr(t, "pages.preview.no_slug")).Variant("muted"),
			s.Flex(s.Spacer(), closeAction).Justify("end"),
		}
	} else {
		for _, l := range locales {
			body = append(body, s.Text(previewField(l.Locale)).Label(l.Name).SetMeta("disabled", true))
		}
		first := locales[0].Locale
		copyAction := s.Action("pagePreviewLinkCopy").Label(tr(t, "pages.preview.copy")).
			Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
				link, err := c.previewLink(actx, paths[first], first, def, draft)
				if err != nil {
					return nil, err
				}

				return admin.NewEffects().CopyToClipboard(link), nil
			})
		hours := strconv.Itoa(int(c.previewTTL() / time.Hour))
		body = append(body,
			s.DisplayText(tr(t, "pages.preview.helper", "hours", hours)).Variant("muted"),
			s.Flex(s.Spacer(), copyAction, closeAction).Justify("end"),
		)
	}
	form := s.Form("pagePreviewLinkForm", body...).GuardUnsaved(false)

	return s.Action("pagePreviewLink").Label(tr(t, "pages.actions.preview_link")).Icon("eye").
		Modal(tr(t, "pages.actions.preview_link_title"), form).
		Query(func(actx *admin.ActionCtx) (map[string]any, error) {
			out := map[string]any{}
			for _, l := range locales {
				link, err := c.previewLink(actx, paths[l.Locale], l.Locale, def, draft)
				if err != nil {
					return nil, err
				}
				out[previewField(l.Locale)] = link
			}

			return out, nil
		}), nil
}
