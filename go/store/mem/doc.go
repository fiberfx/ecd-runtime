// Package mem is an owner store of Entity Component Runtime held in the process's memory: a store.Store, a
// store.Importer and a store.Identified, of durability class D0. A deed that Commit answers ecd.Committed is held in
// the memory of the process and is lost with the process; the store writes no file and claims nothing more. It
// answers every call as package sqlite, the first store, answers it for the same history: the same outcomes, seqs,
// logs, rows, bodies and catalog record.
//
// It is for tests and fixtures, for short-lived hosts whose deeds need not outlive them, and for the conformance
// suite, which runs it beside SQLite as the seam's second implementation.
//
// # Ownership
//
// There is no file and no second process, so ownership is by handle: New returns a new empty store, which records
// the catalog it is given and draws a new identity, and the *Store is its one owner, from New to Close. Commit,
// CommitAt and Hydrate are called on the owner goroutine. Reader returns a handle that reads the same data and never
// writes; it has no Commit and no Hydrate, it may be used from another goroutine, and its Close closes it alone. A
// reader goes on reading the last state after the owner's Close, as a SQLite Reader goes on reading the file.
//
// # States and views
//
// The store is a chain of immutable states, the latest behind one atomic pointer. A state holds the store's seq, its
// entities, the eids of its committed deeds and its log. Entities and deed eids are persistent ordered maps keyed by
// the 16 bytes of the eid, whose byte order is eid order: treaps whose nodes are never changed once a state that holds
// them is published. A commit copies only the path from the root to each entity it changes, and the log is a slice
// that only grows: a state holds the length it had when it was published.
//
// View loads the pointer once and reads that state, so Rows, Scan, Log and Body answer the values at the view's seq
// whatever commits meanwhile, and a view never blocks the writer, nor the writer a view. A View holds its handle
// while its callback runs: a View or a Hydrate of the same handle made then, from the callback or from another
// goroutine, answers an error that matches store.ErrNested at once, as SQLite's one reader connection does. Reads
// inside one view, one after another or one inside another's callback, are admitted: they read one immutable state.
// A goroutine that reads beside another takes a Reader of its own.
//
// # Commit
//
// Commit builds the next state deed by deed, in slice order. A deed whose eid is committed, before or earlier in the
// call, is answered ecd.Conflict. A deed whose Ord another deed committed in the call holds is an error, as SQLite's
// unique index on seq and ord makes it. Each op of a deed then applies in list order: a spawn needs an eid that no
// entity, alive or destroyed, holds; a set, an unset and a destroy need a live entity; a destroy keeps the entity as
// a tombstone with no value, forever; any other code is refused. A deed with an op refused is answered ecd.Refused,
// and the state goes back to what it was before the deed. A value of length 0, a tag's or a nil value, is held as
// nil. Commit publishes the next state only when a deed committed, and after its last check of ctx: a ctx done
// before then answers every deed ecd.Unknown and an error that matches ctx.Err(), and nothing changes. Commit never
// answers an error that matches store.ErrUnconfirmed: it publishes the next state with one pointer swap, so its
// outcome is always known.
//
// # Hydration
//
// Hydrate reads one state and loads each All kind of the catalog, in catalog order, from the entities of the kind's
// eid range in eid order, then CID order. A row of a body of the catalog has a nil value, and so does a row of a value
// of length 0. A live entity with no component value is named by its presence row, CID 0 and a nil value
// (ecd.Row), as in SQLite, and so is it in a view's Rows.
//
// # Costs
//
// Memory: per entity, a tree node of about 72 bytes and a slice of its components of 32 bytes each plus its values;
// per committed deed, a node of about 48 bytes in the set of deed eids and a log record of about 96 bytes plus its
// body, 23 bytes per op plus the op's value, so each value is held twice, in the entities and in the log, as SQLite
// holds it in its state and deed_body tables. Nothing is ever freed but values unset or destroyed and the paths a
// later state replaced, which the garbage collector frees once no view holds a state that reaches them. Commit: per
// op, a lookup and a path copy of O(log n) nodes for n entities, and a copy of the entity's component slice; per
// deed, a lookup and a path copy in the set of deed eids and the encoding of its body. A view costs one atomic load.
package mem
