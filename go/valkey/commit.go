package valkey

import (
	"context"
	"fmt"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// Commit is car C's (rung 37): it answers every deed ecd.Unknown and errNotBuilt.
func (s *Store) Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (uint64, error) {
	for i := range out {
		out[i] = ecd.Unknown
	}
	return 0, fmt.Errorf("valkey: commit: car C: %w", errNotBuilt)
}

// CommitAt is car C's (rung 37): it answers every deed ecd.Unknown and errNotBuilt.
func (s *Store) CommitAt(ctx context.Context, want uint64, ms int64, deeds []ecd.Deed,
	out []ecd.Outcome) (uint64, error) {
	for i := range out {
		out[i] = ecd.Unknown
	}
	return 0, fmt.Errorf("valkey: commit at: car C: %w", errNotBuilt)
}
