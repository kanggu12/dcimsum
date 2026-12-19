package collect

import (
	"context"

	"github.com/kanggu12/dcimsum/internal/model"
)

// What a scan of the network needs of what collection knows: the credentials a person picked for
// it, and the jump hosts of a path.

// OpenCredential reads a credential and its secret. It is for one a person has named for the use:
// nothing here asks whose device it goes to.
func (m *Manager) OpenCredential(ctx context.Context, id int64, kinds ...string) (*model.Credential, Auth, error) {
	return m.open(ctx, id, kinds...)
}

// OpenPath reads the hosts of an access path with how to sign in to each.
func (m *Manager) OpenPath(ctx context.Context, id int64) ([]Hop, error) {
	hops, _, err := m.hops(ctx, id)
	return hops, err
}
