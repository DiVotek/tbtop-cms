package host

import (
	"net/mail"

	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// What the demo gives live components (spike): a data function, an action
// and its UI kit. The agent writes the blocks; these are the developer's.

// PostCard is a post as the latestPosts data function gives it.
type PostCard struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// LiveData are the demo's data functions.
func LiveData() []cms.LiveFunc {
	return []cms.LiveFunc{
		cms.LiveData("latestPosts", "The newest blog posts, as cards.", func(rc *cms.ResolveContext, in struct {
			Limit int `json:"limit,omitempty"`
		}) ([]PostCard, error) {
			links, err := rc.PagesOfLinks("article")
			if err != nil {
				return nil, err
			}
			if in.Limit > 0 && len(links) > in.Limit {
				links = links[:in.Limit]
			}
			out := make([]PostCard, len(links))
			for i, l := range links {
				out[i] = PostCard{ID: l.ID, Title: l.Name, URL: l.URL}
			}

			return out, nil
		}),
	}
}

// Subscribed is the subscribe action's answer.
type Subscribed struct {
	Email string `json:"email"`
}

// LiveActions are the demo's actions.
func LiveActions() []cms.LiveFunc {
	return []cms.LiveFunc{
		cms.LiveAction("subscribe", "Signs an email up for the newsletter.", func(_ *web.Request, in struct {
			Email string `json:"email"`
		}) (Subscribed, error) {
			if _, err := mail.ParseAddress(in.Email); err != nil {
				return Subscribed{}, cms.LiveRefusal{Message: "Check the email.", Errors: map[string]string{"email": "Enter a valid email."}}
			}

			return Subscribed{Email: in.Email}, nil
		}),
	}
}

// UITypes is the d.ts of resources/js/site/ui.tsx, @site/ui.
const UITypes = `import type { ReactNode } from "react";
/** The page's content column. */
export declare function Container(props: { children?: ReactNode }): JSX.Element;
/** The site's button. */
export declare function Button(props: { children?: ReactNode; variant?: "primary" | "ghost"; type?: "button" | "submit"; onClick?: () => void; disabled?: boolean }): JSX.Element;
/** A card with a title, linked when href is given. */
export declare function Card(props: { title: string; href?: string; children?: ReactNode }): JSX.Element;
`
