package cms

import (
	"context"
	"sync"

	"go.laravel.com/web"
)

/* One request, one sign-in: the operations a script calls, the read-only check
and the access check all ask for the request's token, which is looked up once
and kept beside the request. */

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
	session *apiSession
}

// keepAPISession gives a request to the API group (MCP, the operations) its
// slot; nothing is looked up until something asks.
type keepAPISession struct{}

func (keepAPISession) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(context.WithValue(r.Context(), apiSessionKey{}, &sessionSlot{})))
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
	if slot.session != nil {
		return slot.session, nil
	}
	session, err := c.openAPISession(ctx, r.BearerToken())
	slot.session = session

	return session, err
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

	return &apiSession{apiToken: token, admin: ok}, nil
}
