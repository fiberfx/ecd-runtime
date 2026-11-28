package ecr

import "github.com/fiberfx/ecd-runtime/go/ecd"

// StoreReader is ecd.StoreReader: a store that answers its stored values at one seq, by entity (Rows), by component
// across a kind (Scan) and by entity and component, whole (Body). Generated code in ecr mode reads whole entities
// through it, and the Store of a Host is one.
type StoreReader = ecd.StoreReader

var _ StoreReader = (*Store)(nil)
