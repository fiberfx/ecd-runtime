package ecd

import eid "github.com/fiberfx/ecd-id/go"

// StoreReader is a store that answers its stored values from one read transaction at one seq: the values of whole
// entities (Rows), of one component across the entities of a kind (Scanner) and of one component of one entity, whole
// (BodyReader). It reads the store, never an engine, so it answers a kind that an engine holds Cold, and a body. The
// owner store of package sqlite implements it. Generated code in core mode reads whole entities through it (the Read
// and ReadOne of a kind that lists components) with no import of a store.
type StoreReader interface {
	// Rows calls f once, inside one read transaction, with the store's seq and a RowSource of the stored values of the
	// entities ids of kind k, in eid order, then CID order. ids may be in any order and may repeat; an eid of another
	// kind than k is an error before f is called. An entity that is not alive in the store, or alive with no value,
	// yields no row. f must not call the store; the source is valid only until f returns. An error of f is returned
	// unchanged.
	Rows(k Kind, ids []eid.ID, f func(at uint64, src RowSource) error) error
	Scanner
	BodyReader
}
