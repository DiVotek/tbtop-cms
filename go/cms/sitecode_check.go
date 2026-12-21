package cms

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.laravel.com/console"
)

// siteReport is the published site files against this build of the host.
type siteReport struct {
	release                  int64
	files, pages, renders    int
	isTyped, isRendered      bool
	fileErrors, typeErrors   []string
	renderErrors, reactNotes []siteFinding
}

// siteFinding is a message with every page that gives it.
type siteFinding struct {
	message string
	pages   []string
}

func (r *siteReport) isBroken() bool {
	return len(r.fileErrors)+len(r.typeErrors)+len(r.renderErrors) > 0
}

func addSiteFinding(list []siteFinding, message, page string) []siteFinding {
	for i := range list {
		if list[i].message == message {
			if !slices.Contains(list[i].pages, page) {
				list[i].pages = append(list[i].pages, page)
			}

			return list
		}
	}

	return append(list, siteFinding{message: message, pages: []string{page}})
}

// siteStuckRenders stops the check: each such page waits out ssrTimeout.
const siteStuckRenders = 5

// checkPublishedSite compiles, type-checks and renders what the newest
// release holds, every page in every active language; nil without a release.
// It writes nothing: a new binary runs it beside the one that serves.
func (c *CMS) checkPublishedSite(ctx context.Context) (*siteReport, error) {
	published, err := c.publishedSite(ctx)
	if err != nil || published == nil {
		return nil, err
	}
	// Without its release id the view is a draft, whose modules are not stored.
	v := newSiteView(published.files)
	report := &siteReport{release: published.release, files: len(v.files)}
	for _, path := range slices.Sorted(maps.Keys(v.files)) {
		if path == "theme.css" {
			continue
		}
		if _, err := c.linkFile(v, path); err != nil && !slices.Contains(report.fileErrors, err.Error()) {
			report.fileErrors = append(report.fileErrors, err.Error())
		}
	}
	if _, err := c.siteCSS(ctx, v); err != nil {
		report.fileErrors = append(report.fileErrors, err.Error())
	}
	types, err := c.checkSiteTypes(ctx, v.files)
	if err != nil {
		return nil, err
	}
	if types != nil {
		report.isTyped, report.typeErrors = true, types.errs
	}

	return report, c.renderPublished(ctx, v, report)
}

func (c *CMS) renderPublished(ctx context.Context, v *siteView, report *siteReport) error {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return err
	}
	pages, err := pagesQuery().OrderBy("id").Get[PageRow](ctx)
	if err != nil {
		return err
	}
	renderer, err := c.newSiteRenderer()
	if err != nil {
		return err
	}
	report.isRendered = renderer != nil
	call := &apiCall{Context: ctx, c: c, locales: newAPILocales(languages)}
	stuck := 0
	for i := range pages {
		isDrawn := false
		for _, locale := range call.locales.active {
			if _, ok := v.pageFiles(&pages[i], locale); !ok {
				continue
			}
			isDrawn = true
			report.renders++
			at := fmt.Sprintf("%d (%s)", pages[i].ID, locale)
			started := now(ctx)
			_, logs, err := call.siteRender(renderer, v, &pages[i], locale)
			for _, l := range logs {
				report.reactNotes = addSiteFinding(report.reactNotes, truncateRunes(l, 300), at)
			}
			if err == nil && renderer != nil {
				if _, err = call.siteTextOf(renderer, v, &pages[i], locale); err != nil {
					err = fmt.Errorf("its markdown: %w", err)
				}
			}
			if err == nil {
				continue
			}
			// A file that does not compile is reported already.
			if !slices.Contains(report.fileErrors, err.Error()) {
				report.renderErrors = addSiteFinding(report.renderErrors, err.Error(), at)
			}
			if now(ctx).Sub(started) >= ssrTimeout {
				if stuck++; stuck == siteStuckRenders {
					report.renderErrors = append(report.renderErrors, siteFinding{message: "stopped: too many pages take too long; the rest are not rendered"})

					return nil
				}
			}
			// The failed render may have left the runtime interrupted.
			if renderer, err = c.newSiteRenderer(); err != nil {
				return err
			}
		}
		if isDrawn {
			report.pages++
		}
	}

	return nil
}

type siteCheckCommand struct{}

func (siteCheckCommand) Name() string { return "cms:site-code:check" }
func (siteCheckCommand) Description() string {
	return "Check the published site files against this build: compile, types and a render of every page; exit 1 when one breaks"
}

func (siteCheckCommand) Run(ctx context.Context, out *console.Console) error {
	report, err := From(ctx).checkPublishedSite(ctx)
	if err != nil {
		return err
	}
	if report == nil {
		out.Info("No site files are published: nothing to check.")

		return nil
	}
	for _, e := range slices.Concat(report.fileErrors, report.typeErrors) {
		out.Line("[error] " + e)
	}
	print := func(level string, list []siteFinding) {
		for _, f := range list {
			out.Line("[" + level + "] " + f.message)
			if len(f.pages) > 0 {
				out.Line("  pages: " + listSome(f.pages, 10))
			}
		}
	}
	print("error", report.renderErrors)
	print("warning", report.reactNotes)
	if !report.isTyped {
		out.Line("[warning] Types are not checked (Config.SiteCode.TypeScript is empty): a renamed prop shows nowhere.")
	}
	if !report.isRendered {
		out.Line("[warning] Pages are not rendered (Config.SiteCode.SSR is empty): only their data() ran.")
	}
	out.NewLine()
	summary := fmt.Sprintf("Release %d: %d files, %d pages, %d renders.", report.release, report.files, report.pages, report.renders)
	if report.isBroken() {
		out.Error(summary + " This build breaks the published site.")

		return console.Exit(1)
	}
	out.Info(summary + " All work on this build.")

	return nil
}

func listSome(items []string, most int) string {
	if len(items) <= most {
		return strings.Join(items, ", ")
	}

	return fmt.Sprintf("%s and %d more", strings.Join(items[:most], ", "), len(items)-most)
}
