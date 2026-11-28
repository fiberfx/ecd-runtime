package ecd

import eid "github.com/fiberfx/ecd-id/go"

// BodyReader is a store that answers the stored value of one component of one entity, whole, from one read
// transaction at one seq: the owner store of package sqlite implements it. It reads the store, never an engine, so it
// answers the value of a body, which no engine holds. Generated code in core mode reads a body through it with no
// import of a store.
type BodyReader interface {
	// Body appends the stored value of component c of entity id to dst, from one read transaction, and returns the
	// store's seq, the extended slice and true. An entity that holds no value of c, which includes an entity that is
	// not alive, answers the seq, dst and false. A value of length 0, as a tag's, appends nothing and answers true.
	Body(id eid.ID, c CID, dst []byte) (at uint64, b []byte, ok bool, err error)
}
