package valkey

import (
	"context"
	"fmt"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// View is car D's (rung 37): it answers errNotBuilt.
func (s *Store) View(ctx context.Context, f func(v *ecd.View) error) error {
	return fmt.Errorf("valkey: view: car D: %w", errNotBuilt)
}

// Hydrate is car D's (rung 37): it answers errNotBuilt.
func (s *Store) Hydrate(ctx context.Context, e ecd.Engine, cat *ecd.Catalog) (uint64, error) {
	return 0, fmt.Errorf("valkey: hydrate: car D: %w", errNotBuilt)
}
