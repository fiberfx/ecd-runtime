// Package valkey is the Valkey store of Entity Component Runtime, under construction (rung 37, V3): an owner store on
// one Valkey server, 9.2.0 or later, behind the seam of package store. Create(ctx, addr, name, cat, opts) makes a
// store and Open(ctx, addr, name, opts) opens one; *Store implements store.Store, store.Importer and
// store.Identified. Its client layer, over valkey-go v1.0.78, the version trafeq pins, is rung 33's.
//
// Every key of a store is under the prefix "ecr:{<inst>}:", whose hash tag keeps them in one slot (no cluster is
// claimed); <inst> is drawn at Create, and the name pointer "ecr:name:<name>" holds it. keys.go names every key:
// meta (format ecr-valkey/1), id, hist, cat (the catalog record), own (the owner lease), seq, vgen, views, viewx,
// log, deeds, and per entity e:, v: and o:, per kind k: and x:, per seq g:.
//
// One owner holds a store, from Create or Open to Close: its token is in own, set by SET NX PX with a lease of 10 s
// by default and renewed every third of a lease, so that a second Create or Open, in this process or another,
// answers an error that matches store.ErrHeld, and the next Open after an owner died succeeds within one lease. A
// commit's EXEC is guarded by IFEQ own, so an owner that lost its lease writes nothing; a lost lease poisons the store.
//
// Its class is D2: a commit is answered Committed only when WAITAOF 1 0 on the owner's connection answers local 1,
// so the store requires AOF, and is fastest under appendfsync always. Create and Open refuse a server below 9.2.0,
// whose EXEC takes no conditions, and one without AOF, with an error that matches ErrServer; Open refuses a meta
// format other than ecr-valkey/1 and a catalog record or an identity it cannot read, with an error that matches
// ErrFormat. Open creates, repairs and migrates nothing.
//
// The client is opened as trafeq opens its own: valkey-go retries nothing, caches nothing on the client side and
// speaks to one standalone server. The writer dedicates one connection of the client for its life, so that the reads
// of a commit, its MULTI and EXEC and its WAITAOF go over one connection, since WAITAOF answers for the writes of the
// connection it runs on, and no other caller's command is pipelined into it. A send hands one pipeline over and reads
// its outcome as one of these classes, kept apart since each asks something else of the store:
//
//   - not handed over (the caller's context was done, the writer was broken or closed): nothing was sent, a definite
//     no-op;
//   - handed over, a reply lost (a failed write or read, the bound passed, a closed connection): the server may have
//     run any part of the pipeline, so the outcome is indeterminate; nothing is resent, and the writer is poisoned;
//   - EXEC answered Null (a condition of EXEC failed) or EXECABORT (a command was refused while queued): the
//     transaction did not run, a definite no-op;
//   - an error element inside EXEC's array: the transaction ran in part, since Valkey rolls nothing back, and the
//     writer is poisoned.
//
// A poisoned writer closes its connection and answers every later send without sending. It never takes another
// connection under the same handle, so that a store that lost a reply settles it before it writes again. The
// caller's context is read until the hand-over only; afterwards the replies are awaited for the client's fixed bound.
package valkey
