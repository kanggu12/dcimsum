package collect

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// What a scan of the network needs of what collection knows: the credentials a person picked for
// it, and the jump hosts of a path.

// OpenCredential reads a credential and its secret. It is for one a person has named for the use:
// nothing here asks whose device it goes to.
func (m *Manager) OpenCredential(ctx context.Context, id int64, kinds ...string) (c *model.Credential, a Auth, err error) {
	err = m.atOnce(ctx, func(q store.Querier) (err error) {
		c, a, err = m.open(ctx, q, id, kinds...)
		return err
	})
	return c, a, err
}

// OpenPath reads an access path with how to sign in to each of its hosts.
func (m *Manager) OpenPath(ctx context.Context, id int64) (p Path, err error) {
	err = m.atOnce(ctx, func(q store.Querier) (err error) {
		p, _, err = m.path(ctx, q, id)
		return err
	})
	return p, err
}
