package admin

import "context"

type Authorize struct{ identities IdentityAuthorizer }

func NewAuthorize(i IdentityAuthorizer) *Authorize { return &Authorize{identities: i} }
func (u *Authorize) Execute(ctx context.Context, actor string, write bool) error {
	return u.identities.AuthorizeAdmin(ctx, actor, write)
}
