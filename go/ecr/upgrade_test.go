package ecr_test

import (
	"context"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
)

// UpgradeStore is sqlite.Upgrade over the facade's aliases, Store and Upgraded are sqlite's, which this declaration
// checks at compile time.
var _ func(ctx context.Context, path string, cat *ecr.Catalog, drops []ecr.CID) (*sqlite.Store, sqlite.Upgraded,
	error) = ecr.UpgradeStore
