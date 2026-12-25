package cms

import (
	"context"
	"strconv"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	laravel "go.laravel.com"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/sources"
)

/* Traffic sources: where a visitor came from (UTM tags, ad click ids, the
referring site), kept with the forms they send when they agreed to
marketing. The package is go/sources; here the cms wires it. */

// trackSources is the sources middleware the cms puts in the web group.
func (c *CMS) trackSources() web.Middleware {
	return sources.Track(func() string { return c.cfg.AdminPath }, func(r *web.Request) bool {
		return c.ConsentOf(r).Allows(ConsentMarketing)
	})
}

// recordArrival is POST /_cms/sources: a visitor who has just agreed to
// marketing sends the page they came to and its referrer, which consent.update
// of analytics.ts held in the page until then.
func (c *CMS) recordArrival(r *web.Request) *web.Response {
	in, err := r.Bind[struct {
		URL      string `json:"url"`
		Referrer string `json:"referrer"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	res := web.NoContent()
	if c.ConsentOf(r).Allows(ConsentMarketing) {
		sources.Record(r, res, c.cfg.AdminPath, in.URL, in.Referrer)
	}

	return res
}

// sourcesListeners keep the arrivals with each stored submission.
func sourcesListeners() []laravel.Listener {
	return []laravel.Listener{
		laravel.Listen(func(ctx context.Context, e model.Created[SubmissionRow]) error {
			id := strconv.FormatInt(e.Model.ID, 10)
			if err := sources.Keep(ctx, sources.Submission, id); err != nil {
				report(ctx, err, "keeping the traffic sources", "cms.sources.kind", sources.Submission, "cms.sources.subject", id)
			}

			return nil
		}),
	}
}

// SourcesView lists the arrivals that led to the page's record, of kind and
// with its id in the route parameter param, in a card below the page;
// nothing without any. The submission page has it; a package puts it on its
// own record's page:
//
//	p.Modify("shop.bookings.show", func(page *admin.Page) { page.EditView(cms.SourcesView("booking", "booking")) })
func SourcesView(kind, param string) admin.ViewEdit {
	return func(s *admin.S, ctx *admin.PageCtx, v *admin.View) error {
		node, err := sourcesCard(s, ctx, kind, ctx.Params[param])
		if node != nil {
			v.Append(node)
		}

		return err
	}
}

// SourcesPath is the names of the arrivals in chain in order, "Google →
// ChatGPT", in the panel's locale.
func SourcesPath(ctx *admin.Ctx, chain []sources.Arrival) string {
	return sources.Path(chain, tr(ctx, "sources.direct"))
}

// sourcesCard is the card of the arrivals that led to the record; nil
// without any.
func sourcesCard(s *admin.S, ctx *admin.PageCtx, kind, id string) (admin.Node, error) {
	chains, err := sources.Of(ctx, kind, id)
	if err != nil || len(chains[id]) == 0 {
		return nil, err
	}
	direct := tr(ctx.Ctx, "sources.direct")
	// Rows that wrap: a list's would cut the tags on a phone.
	rows := make([]admin.Entry, len(chains[id]))
	for i, a := range chains[id] {
		// Numbered: the keys must differ, and two may share a minute.
		rows[i] = admin.KV(strconv.Itoa(i+1)+". "+time.Unix(a.At, 0).In(zone(ctx.Timezone)).Format("02.01.2006 15:04"), a.Detail(direct))
	}

	return s.Section(s.DisplayKeyValue(rows...)).Title(tr(ctx.Ctx, "sources.title")).Variant("card").Key("sources"), nil
}

// createSources are the arrivals that led to each record.
func createSources(ctx context.Context) error {
	return createIfMissing(ctx, sources.Table, func(t *schema.Blueprint) {
		t.String("kind").Length(16)
		t.String("subject_id").Length(26)
		t.JSON("arrivals")
		t.Timestamp("created_at").Nullable()
		t.Primary("kind", "subject_id")
	})
}
