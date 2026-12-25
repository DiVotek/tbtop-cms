package cms

import (
	"context"
	"sync"

	"go.laravel.com/rate"
	"go.laravel.com/web"
)

/* One request, one sign-in: the operations a script calls, the read-only check
and the access check all ask for the request's token, which is looked up and
counted against Config.API.PerMinute once and kept beside the request. */

// apiSession is the token a request came with and whether its user is a CMS
// admin.
type apiSession struct {
	*apiToken
	admin bool
}

// apiSessionKey is the context key of the request's sessionSlot.
type apiSessionKey struct{}

// sessionSlot holds the session once it is looked up.
type sessionSlot struct {
	mu      sync.Mutex
	done    bool
	session *apiSession
	err     error
}

// keepAPISession gives a request to the API group (MCP, the operations) its
// slot; nothing is looked up until something asks. A sign-in that failed (over
// the limit: 429 with Retry-After) is the answer, where the operations' own
// would be a 401.
type keepAPISession struct{}

func (keepAPISession) Handle(r *web.Request, next web.Next) *web.Response {
	slot := &sessionSlot{}
	res := next(r.WithContext(context.WithValue(r.Context(), apiSessionKey{}, slot)))
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.err != nil {
		return web.Fail(slot.err)
	}

	return res
}

// apiSession is the session of r's bearer; nil for a token that does not check
// out. The first call of a request reads it and stamps the token's last use.
func (c *CMS) apiSession(r *web.Request) (*apiSession, error) {
	ctx := r.Context()
	slot, _ := ctx.Value(apiSessionKey{}).(*sessionSlot)
	if slot == nil {
		return c.openAPISession(ctx, r.BearerToken())
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if !slot.done {
		slot.session, slot.err = c.openAPISession(ctx, r.BearerToken())
		slot.done = true
	}

	return slot.session, slot.err
}

func (c *CMS) openAPISession(ctx context.Context, bearer string) (*apiSession, error) {
	token, err := c.apiToken(ctx, bearer)
	if err != nil || token == nil {
		return nil, err
	}
	ok, err := c.IsAdmin(ctx, token.userID)
	if err != nil {
		return nil, err
	}
	if ok && c.cfg.API.PerMinute > 0 {
		if _, err := rate.Attempt(ctx, "tbtop-cms.api:"+token.userID, rate.PerMinute(c.cfg.API.PerMinute)); err != nil {
			return nil, err
		}
	}

	return &apiSession{apiToken: token, admin: ok}, nil
}
