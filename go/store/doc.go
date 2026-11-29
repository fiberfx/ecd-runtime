// Package store is the seam between Entity Component Runtime and the stores that keep its deeds: what a store owes,
// whatever keeps it. A store implements Store, and may implement the capabilities a caller finds by a type assertion
// (Importer for CommitAt); package sqlite is the first. The package imports only the standard library, ecd and the
// Ecd ID, so a store depends on no runtime and the runtime on no store.
//
// A store owes the following.
//
//   - One transaction per Commit: the deeds of one call commit together at one seq or not at all, and every deed gets
//     one outcome, ecd.Committed, ecd.Conflict, ecd.Refused or ecd.Unknown. A deed answered Conflict or Refused leaves
//     nothing; an error answers every deed Unknown. Only a deed answered Committed reaches an engine.
//   - A dense seq that advances only when a deed commits: a Commit with no committed deed claims no seq and returns
//     0, and the seqs of the log run 1, 2, 3 and on with no gap.
//   - Tombstones: a destroyed entity keeps its eid's record, so the eid is never spawned again (a deed that spawns it
//     is answered Refused), and a committed deed keeps its eid's, so a deed committed twice is answered Conflict. A
//     destroyed entity holds no value and yields no row.
//   - A view at one seq: View hands its callback an ecd.View over one read transaction, whose Rows, Scan, Log and
//     Body answer the values at the view's seq whatever commits meanwhile, and which never blocks the writer. The
//     view is valid until the callback returns; the callback's error comes back unchanged, never wrapped. A View or a
//     Hydrate inside a view's callback answers ErrNested; another read inside one view's callback is a store's to
//     admit where its rows prove it.
//   - Ownership at open: an open that would make a second owner answers ErrHeld, in this process or another, and the
//     owner holds the store until Close. Ownership is the store's duty, never an optional capability.
//   - Hydrate all or nothing per kind, from one read transaction: every All kind of the catalog loads at one seq,
//     the startup cut, and a kind that fails leaves the engine's state of that kind as it was.
//   - A context per unit of work: Commit, Hydrate and View take one, checked where the work starts (and between
//     kinds for Hydrate); the reads inside a view take none.
//
// Its errors match the sentinels of the package where they apply: ErrHeld, ErrNested, ErrSeq (CommitAt at a seq
// other than the expected one), ErrExist (a create where a store already is), ErrClosed (a call after Close) and
// ErrBusy (the store's medium busy under another holder). A sentinel names an error of the store, never one of a
// caller's callback.
//
// Class names what "Committed" means: at D0, held in the process's memory and lost with the process; at D1, written
// to the operating system, surviving the process and lost with the host's power; at D2, synced to the host's storage
// and surviving a power loss; at D3, committed locally as at D2 with its confirmation off the host to follow. A
// store claims the class it keeps for every deed it answers Committed, and no higher.
package store
