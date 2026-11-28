// Package sqlite is an owner store of Entity Component Runtime in one SQLite file. A host passes a *Store to the
// Runtime as its rt.Committer, so that committed deeds outlive the process. After a restart, Hydrate brings a fresh
// engine to the store's seq with every All kind as it was committed, Log yields the committed deeds for replay, and
// Rows reads given entities of one kind at the store's seq. One owner holds a store at a time, and a Reader reads it
// beside the owner and never writes.
//
// # One owner and readers
//
// Open and Create take an exclusive flock on the lock file "<path>.lock", beside the store's real path, without
// waiting; a second Open or Create while another owner holds it, in this process or another, answers an error that
// matches ErrHeld before any connection is opened. Open holds the lock until Close, which drops it after both
// connections have closed; the kernel drops it when the process exits or is killed, so the next Open succeeds with no
// file removed. The lock file stays. A standby that waits for the lock retries Open. OpenReader takes no lock: it opens
// one connection in mode ro with query_only, which reads the store while its owner holds it, refuses every write and
// never creates, repairs or migrates a file. Its reads are the Store's Rows, Scan, Log, LogTime and Body.
//
// The reader of a Store, and of a Reader, is one connection, and each read holds it for its read transaction, while
// its callback runs. A read of the same store made then, from the callback or from another goroutine, answers an
// error that matches ErrNested at once, where it would wait for the connection forever; a Commit from a callback runs
// on the writer and succeeds.
//
// # Tables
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
// whose seq is another, with an error that matches ErrSeq; nothing is committed. A replay of Log through CommitAt
// keeps every seq, and a missing seq stops it instead of shifting every later deed.
//
// Each deed is answered one rt.Outcome. Conflict and Refused are read from a statement that changed no row, never
// from the text of an error:
//
//   - Committed: every op of the deed is written.
//   - Conflict: the deed's eid is committed already, as on a retry.
//   - Refused: an op that the store's state contradicts: a spawn of an eid that exists, alive or destroyed; a set,
//     an unset or a destroy of an entity that is not alive; a code that is not an op.
//   - Unknown: a SQL error. The transaction is rolled back, every deed is answered Unknown, and Commit returns 0
//     and the error.
//
// A deed answered Conflict or Refused is rolled back to its savepoint, and nothing of it stays.
//
// # Hydration and replay
//
// Hydrate reads the store's seq and then, for each All kind of the catalog in catalog order, the values in the
// kind's eid range in eid order, all in one read transaction on a connection of its own; the engine loads each kind at
// that seq. The connection reads through SQLite's C interface, so a row allocates nothing and the engine's copy is
// the hydration's only allocation of a value (G6). A row of a body of the catalog is read with a NULL value: it names
// the body's presence, which the engine keeps as a tag's, and the value stays in the store, where Body reads it. A kind
// that holds an entity alive with no component value, and no body, is refused with an error that matches
// ecd.ErrCold, before the engine changes, and stays Cold. Hydrate reads no value of a Touched kind; Rows reads such
// values back for given entities. Log yields the deeds above a seq, in seq order, then Ord order, from one read
// transaction, and LogTime yields each with its commit time in Unix milliseconds.
//
// When the catalog has no All kind and the seq is above 0, Hydrate calls the engine's Start at the seq, so that a new
// engine takes it with no kind loaded. Hydrating an All kind makes the engine serve it from memory. ecr.Open hydrates
// each All kind with a catalog of that kind alone, so that a kind that Hydrate refuses stays Cold while the others
// load, and the host reads that kind with Rows and Scan. Rows yields the stored values of given entities of one kind,
// in eid order, then CID order, with the store's seq, from one read transaction.
//
// # Settings
//
// Create refuses a path where anything exists, and a path with no file but a -wal or a -shm file, which it never
// removes. It sets page_size 4096 and auto_vacuum INCREMENTAL before the first
// table, then journal_mode WAL, and writes the schema and user_version 2 in one transaction. Open never creates or
// migrates a file, and refuses a file whose user_version is not 2 or whose journal_mode is not wal. Migrate brings
// a store of user_version 1, whose deed table has no trace_id and span_id, to user_version 2. The writer is one
// connection with busy_timeout 2000 ms, foreign_keys on, synchronous FULL and, on darwin, fullfsync and
// checkpoint_fullfsync; each of its transactions begins BEGIN IMMEDIATE. The reader is one connection with
// busy_timeout 2000 ms and query_only. Each Hydrate opens a connection of its own with the reader's settings, mode=rw,
// busy_timeout 2000 ms and query_only, through SQLite's C interface as modernc.org/sqlite compiles it, and closes it
// before it returns. An error of SQLite keeps its result code on every connection: errors.As with a target of type
// interface{ Code() int } finds it, from Hydrate as from Rows. wal_autocheckpoint keeps SQLite's default.
//
// # Limits
//
//   - No outbox, no intents, no feed, no store identity row, no lineage, no replication and no lake projection.
//   - One state table of opaque values: no typed column, no store-routed query and no index per declared query.
//     A value is stored whole, whatever its size.
//   - An entity with no component value is alive in the store, but no hydration can name it: Hydrate refuses an All
//     kind that holds one, and the kind stays Cold. An entity that holds only bodies is named by their rows.
//   - Rows yields no row both for an entity that is not alive and for one alive with no component value.
//   - Conflict is answered only for a deed whose eid is committed; the first seq and Ord of that deed are not
//     returned.
//   - The lock is a flock of one machine: it does not hold across machines, and two hard links of one file, or a
//     file on a filesystem that emulates flock, are not measured. Migrate takes no lock. On Windows the lock is
//     LockFileEx on the first byte of the lock file, built and not measured.
//   - A Reader opens one connection: it is used by one goroutine at a time, and a goroutine that reads concurrently
//     opens a Reader of its own. On a store that no owner holds, a Reader makes the -wal and -shm files that a WAL
//     reader needs when they are absent, and leaves them after Close. In a folder it cannot write, with no -shm file,
//     OpenReader fails (SQLite answers SQLITE_READONLY_DIRECTORY): a read-only mount is not served.
package sqlite
