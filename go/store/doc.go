// Package store is the seam between Entity Component Runtime and the stores that keep its deeds: what a store owes,
// whatever keeps it. A store implements Store, and may implement the capabilities a caller finds by a type assertion
// (Importer for CommitAt at a named seq and commit time, Identified for the store's identity); package sqlite is the
// first and package mem the second. The package imports only the standard library, ecd and the Ecd ID, so a store
// depends on no runtime and the runtime on no store.
//
// A store owes the following.
//
//   - One transaction per Commit: the deeds of one call commit together at one seq or not at all, and every deed gets
//     one outcome, ecd.Committed, ecd.Conflict, ecd.Refused or ecd.Unknown. A deed answered Conflict or Refused leaves
//     nothing; an error answers every deed Unknown and commits nothing, except one that matches ErrUnconfirmed: the
//     deeds may have committed, the store refuses every later Commit until it is reopened, and a view after the
//     reopen settles each deed by its eid. Only a deed answered Committed reaches an engine.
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
//   - A record of its catalog: a store is created with the catalog of its host and records ecd.Record of it, the
//     catalog's components sorted by CID, which Catalog answers for the store's life; a store that keeps its data
//     reads and validates the record at open. Compare is the one comparison of a declared catalog with the record:
//     nil, or a *CatalogError that matches ErrCatalog and names each component that was added, dropped, resized,
//     reformed, renamed or repointered. A host compares after the store opens and before it hydrates.
//   - A context per unit of work: Commit, Hydrate and View take one, checked where the work starts (and between
//     kinds for Hydrate); the reads inside a view take none.
//
// Its errors match the sentinels of the package where they apply: ErrHeld, ErrNested, ErrSeq (CommitAt at a seq
// other than the expected one), ErrExist (a create where a store already is), ErrClosed (a call after Close), ErrBusy
// (the store's medium busy under another holder), ErrUnconfirmed (a commit whose outcome the store cannot confirm)
// and ErrCatalog (a declared catalog that differs from the record). A sentinel names an error of the store, never one
// of a caller's callback.
//
// A store that implements Identified answers its Identity: a store id drawn at create and kept for good, and a lineage
// drawn at create and drawn again when a new line of history starts, 16 bytes each from crypto/rand.
//
// Rebuild replays a DeedSource, as the Log of a view of another store, into a new store that is an Importer: one
// CommitAt per seq, with each deed's eid, Ord, trace id and span id and each seq's commit time, so the new store
// answers the same log; the Set and Unset ops of the components it is told to drop are skipped, and any other op of
// a component the new store's catalog does not declare is refused with an error that matches ErrCatalog. A store
// with a file of its own, as SQLite's, wraps it in a rebuild of that file.
//
// Class names what "Committed" means: at D0, held in the process's memory and lost with the process; at D1, written
// to the operating system, surviving the process and lost with the host's power; at D2, synced to the host's storage
// and surviving a power loss; at D3, committed locally as at D2 with its confirmation off the host to follow. A
// store claims the class it keeps for every deed it answers Committed, and no higher.
package store
