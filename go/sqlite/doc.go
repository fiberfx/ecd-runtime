// Package sqlite is an owner store of Entity Component Runtime in one SQLite file: a store.Store, and a
// store.Importer, of durability class D2. A host passes a *Store to the Runtime as its committer, so that committed
// deeds outlive the process. After a restart, Hydrate brings a fresh engine to the store's seq with every All kind as
// it was committed, and a View reads the store at one seq: the stored values of given entities of one kind (Rows), of
// one component across a kind (Scan), the committed deeds for replay with their commit time (Log), and one value
// whole (Body). One owner holds a store at a time, and a Reader reads it beside the owner and never writes.
//
// # One owner and readers
//
// Create and Open take an exclusive flock on the lock file "<path>.lock", beside the store's real path, without
// waiting; a second Create or Open while another owner holds it, in this process or another, answers an error that
// matches store.ErrHeld before any connection is opened. Create makes the store and returns it opened and owned, under
// the lock it took, so no other owner opens it between the two. The owner holds the lock until Close, which drops it
// after both connections have closed; the kernel drops it when the process exits or is killed, so the next Open
// succeeds with no file removed. The lock file stays. A standby that waits for the lock retries Open. OpenReader takes
// no lock: it opens one connection in mode ro with query_only, which reads the store while its owner holds it, refuses
// every write and never creates, repairs or migrates a file. Its View is the Store's.
//
// # Views
//
// Every read goes through a view: View calls its callback with an ecd.View of one read transaction on the reader at
// one seq, v.Seq(), and returns the callback's error unchanged, never wrapped. Rows, Scan, Log and Body inside the
// view answer the values at that seq, whatever the owner commits meanwhile, and a Commit from the callback runs on
// the writer and succeeds. A read may run inside the callback of another read of the same view, as a Body inside a
// Scan's callback, on the one transaction. The reader of a Store, and of a Reader, is one connection, and a view
// holds it while its callback runs: a View or a Hydrate of the same store made then, from the callback or from another
// goroutine, answers an error that matches store.ErrNested at once, where it would wait for the connection forever.
//
// # Contexts
//
// A context bounds each unit of work, never each read: Create, Open and OpenReader take one for the open; View for
// the start of its transaction (the wait for the reader, the BEGIN and the read of the seq), not for the reads inside;
// Commit and CommitAt for the transaction up to its COMMIT, so a ctx done before it rolls back, answers every deed
// ecd.Unknown and an error that matches ctx.Err(), while a Commit whose COMMIT succeeded returns its seq whatever ctx
// says, and a COMMIT sent that fails poisons the store whatever ctx says (# Commit), while a ctx done before
// database/sql sends the COMMIT rolls back as before it; Hydrate before its transaction begins and between kinds,
// never inside a kind's rows.
//
// # Tables
//
// The schema is user_version 3: the four tables of version 2, entity, state, deed and deed_body, as they were, and
// three that describe the store, _store, ecd_component and ecd_history, which Create writes in the transaction that
// makes the schema and which no Commit changes.
//
//   - entity: one row per spawned entity, with the seq of its last write and, after a destroy, that seq in gone.
//     The row of a destroyed entity is a tombstone that is never deleted, so its eid is never spawned again.
//   - state: one row per component value of a live entity, of every kind, keyed by eid and CID. A value of length
//     0, a tag or a nil value, is stored as NULL. A body's value, of any length up to its cap, is a row as well.
//   - deed: one row per committed deed: its eid, the seq of its transaction, its Ord, the commit time in Unix
//     milliseconds, which is kept for audit only, and the deed's trace id (16 bytes) and span id (8 bytes), each
//     NULL for its zero value.
//   - deed_body: the ops of each committed deed, for replay: for each op in list order, its code (1 byte), its
//     entity (16 bytes), its CID (2 bytes) and its value's length (4 bytes), both big-endian, then the value.
//   - _store: the store's identity, one row (its key one is 1): the store id and the lineage, 16 bytes each, drawn
//     from crypto/rand at Create. The store id is opaque, its text 32 hexadecimal characters; the store's seq is not
//     kept here, since it is the highest deed.seq. Store.Identity answers both.
//   - ecd_component: the catalog's record, one row per component of ecd.Record of the catalog given to Create: its
//     CID, from 1, its name, unique, its form as text ('component', 'tag', 'edge' or 'body'), its size and its
//     pointers flag, 0 or 1. Kinds, residency, budgets and queries are not recorded. Store.Catalog answers the
//     record in CID order, and store.Compare and ecr.Open compare it with the catalog a host declares.
//   - ecd_history: the store's lineages, one row per lineage: the lineage, its parent (NULL for the first), the seq
//     at which it forked from the parent (0 for the first) and its cause, one of create, restore, takeover and
//     rebuild, with the time in Unix milliseconds. Create writes one row, cause create; Rebuild keeps the store id,
//     draws a new lineage and writes the one row of the store it makes, cause rebuild, with the source's lineage as
//     parent, NULL for a source of version 2, and its last seq as fork.
//
// The store's seq is the highest deed.seq, or 0 for a store with no deed. Only a transaction that commits at least
// one deed advances it, by one.
//
// # Commit
//
// Commit writes the deeds of one flush in one SQLite transaction, begun BEGIN IMMEDIATE:
//
//  1. Read the store's seq; the transaction's seq is the next one.
//  2. For each deed in slice order, in a savepoint of its own: insert its deed row and its body, then write its
//     ops in list order. A spawn inserts the entity. A set or an unset requires a live entity and writes or
//     deletes the value. A destroy requires a live entity, marks it gone and deletes its values.
//  3. Commit when at least one deed committed, and return the transaction's seq. Otherwise roll back and
//     return 0.
//
// CommitAt takes the seq the caller expects and refuses, after step 1 and before any deed is written, a transaction
// whose seq is another, with an error that matches store.ErrSeq; nothing is committed. A replay of a view's Log
// through CommitAt keeps every seq, and a missing seq stops it instead of shifting every later deed.
//
// Each deed is answered one ecd.Outcome. Conflict and Refused are read from a statement that changed no row, never
// from the text of an error:
//
//   - Committed: every op of the deed is written.
//   - Conflict: the deed's eid is committed already, as on a retry.
//   - Refused: an op that the store's state contradicts: a spawn of an eid that exists, alive or destroyed; a set,
//     an unset or a destroy of an entity that is not alive; a code that is not an op.
//   - Unknown: an error. Before the COMMIT, a SQL error or a ctx done, which includes a ctx done before
//     database/sql sends the COMMIT: the transaction is rolled back, every deed is answered Unknown, and Commit
//     returns 0 and the error. An error of a COMMIT sent (contract row L08): every deed is answered Unknown and the
//     error matches store.ErrUnconfirmed as well, since the deeds may have committed.
//
// A deed answered Conflict or Refused is rolled back to its savepoint, and nothing of it stays.
//
// A COMMIT that fails poisons the store: every later Commit and CommitAt answers every deed Unknown and an error
// that matches store.ErrUnconfirmed and says the store is poisoned until it is reopened, before any SQL. Views and
// Hydrate go on reading. Close works as ever, and a new Open of the file is not poisoned: a view of it settles each
// deed of the unconfirmed COMMIT by its eid, in Log at its seq when it committed and absent when it did not. An error
// before the COMMIT committed nothing and poisons nothing. So a deed is answered Committed only after its COMMIT
// succeeded on the writer, which syncs it in full (# Settings).
//
// # Hydration and replay
//
// Hydrate reads the store's seq and then, for each All kind of the catalog in catalog order, the values in the
// kind's eid range in eid order, all in one read transaction on a connection of its own; the engine loads each kind at
// that seq. The connection reads through SQLite's C interface, so a row allocates nothing and the engine's copy is
// the hydration's only allocation of a value (G6). A row of a body of the catalog is read with a NULL value: it names
// the body's presence, which the engine keeps as a tag's, and the value stays in the store, where Body reads it. An
// entity alive with no component value, and no body, is named by its presence row, CID 0 and a nil value (ecd.Row),
// and the engine loads it with no component. Hydrate reads no value of a Touched kind; a view's Rows reads such
// values back for given entities, and the presence row of each entity alive with no component value. A view's Log yields the deeds above a seq up to the view's, in seq
// order, then Ord order, each with its commit time in Unix milliseconds, 0 for a stored time of 0, unknown.
//
// When the catalog has no All kind and the seq is above 0, Hydrate calls the engine's Start at the seq, so that a new
// engine takes it with no kind loaded. Hydrating an All kind makes the engine serve it from memory. ecr.Open hydrates
// each All kind with a catalog of that kind alone, so that a kind that Hydrate refuses stays Cold while the others
// load, and the host reads that kind through a View. A view's Rows yields the stored values of given entities of one
// kind, in eid order, then CID order, at the view's seq.
//
// # Rebuild
//
// Rebuild makes a new store at a path from the deeds of a view's Log, through store.Rebuild. A host whose store may be
// of user_version 2, which Open refuses, calls Upgrade (ecr.UpgradeStore) instead of Open: under the store's own lock,
// held from the read of the old file to the return of the owned store, it rebuilds the store this way from a view of
// OpenReader of the old file, with the zero Identity, so the new store draws a new store id and its history row names
// no parent, then renames the old file's -shm and -wal files and the file itself, last, to "<path>.v2.bak-shm",
// "<path>.v2.bak-wal" and "<path>.v2.bak", and the rebuilt store to the path; a move that a crash stopped after the old
// file's rename is finished by the next Upgrade, and any other mix of files is refused with an error that names them.
// No OpenReader of the path may run during Upgrade. A source of version 3 passes Reader.Identity to Rebuild: the new
// store keeps the store id, draws a new lineage and names the source's as its parent. Each deed keeps its eid, seq,
// Ord, trace id, span id and commit time; Set and Unset ops of the CIDs dropped are skipped, and an op of a CID that
// the catalog does not declare is refused. Rebuild takes the path's lock before it looks at the path (store.ErrHeld
// while an owner holds it, then store.ErrExist when anything is there), writes the store at "<path>.rebuild" under that
// lock, with no lock of the temporary store's own, and renames it to the path only after the last seq, the history's
// row, the close and the file's sync; the folder is synced after the rename. A failure or a panic at any step removes
// the temporary file, and a leftover of a killed Rebuild is removed under the lock by the next.
//
// # Settings
//
// Create refuses a nil catalog, and a catalog whose record ecd_component cannot hold, before it makes any file. It
// refuses a path where anything exists, and a path with no file but a -wal or a -shm file, which it never removes. It
// sets page_size 4096 and auto_vacuum INCREMENTAL before the first table, then journal_mode WAL, and writes the schema,
// the identity, the record, the history's first row and user_version 3 in one transaction. Open never creates or
// migrates a file, and refuses a file whose user_version is not 3 or whose journal_mode is not wal, with an error that
// matches ErrSchema: no migration is kept. A store of user_version 2 is refused with the text "user_version 2: upgrade
// with sqlite.Upgrade": Upgrade moves it to user_version 3 under the store's lock and keeps the version 2 file, never
// written, as "<path>.v2.bak" with its -wal and -shm files. A store of user_version 1, whose deed table has no trace_id
// and span_id, is refused too. Open reads _store and ecd_component once and keeps them: a missing table, a _store that
// does not hold exactly one row, and a row that the CHECKs refuse or a name held twice answer ErrSchema. OpenReader
// admits user_version 2 and 3 and reads both through the same views, since their four tables are the same; it answers
// no record, and the identity in _store of a store of version 3 only. The writer is one connection with busy_timeout
// 2000 ms, foreign_keys on, synchronous FULL and, on darwin, fullfsync and checkpoint_fullfsync; each of its
// transactions begins BEGIN IMMEDIATE. The reader is one connection with busy_timeout 2000 ms and query_only. Each
// Hydrate opens a connection of its own with the reader's settings, mode=rw, busy_timeout 2000 ms and query_only,
// through SQLite's C interface as modernc.org/sqlite compiles it, and closes it before it returns. An error of the
// store whose SQLite result is busy matches store.ErrBusy on every connection, from Hydrate as from a View or a Commit;
// an error of a view's callback is never wrapped. A call after Close answers an error that matches store.ErrClosed, and
// a Commit or a CommitAt after a COMMIT that failed answers one that matches store.ErrUnconfirmed until a new Open.
// wal_autocheckpoint keeps SQLite's default.
//
// # Limits
//
//   - No outbox, no intents, no feed, no replication and no lake projection. The identity has no seq token, and
//     only Create and Rebuild write a row of ecd_history, one each; a rebuilt store keeps no row of its source's
//     history.
//   - One state table of opaque values: no typed column, no store-routed query and no index per declared query.
//     A value is stored whole, whatever its size.
//   - An entity with no component value is alive in the store and named by its presence row only: Hydrate and a
//     view's Rows yield no other row for it. An entity that holds only bodies is named by their rows.
//   - Conflict is answered only for a deed whose eid is committed; the first seq and Ord of that deed are not
//     returned.
//   - The lock is a flock of one machine: it does not hold across machines, and two hard links of one file, or a
//     file on a filesystem that emulates flock, are not measured. On Windows the lock is LockFileEx on the first byte
//     of the lock file, built and not measured. On Windows Rebuild does not sync the folder after its rename.
//   - A Reader opens one connection: it is used by one goroutine at a time, one view at a time, and a goroutine that
//     reads concurrently opens a Reader of its own. On a store that no owner holds, a Reader makes the -wal and -shm files that a WAL
//     reader needs when they are absent, and leaves them after Close. In a folder it cannot write, with no -shm file,
//     OpenReader fails (SQLite answers SQLITE_READONLY_DIRECTORY): a read-only mount is not served.
//
// Deprecated: use code.jonnify.com/ecd-runtime/sqlite. This path, github.com/fiberfx/ecd-runtime/go/sqlite, takes no new versions.
package sqlite
