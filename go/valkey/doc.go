// Package valkey is the Valkey store of Entity Component Runtime, under construction. This edition, rung 33, holds
// the store's client layer only, over valkey-go v1.0.78, the version trafeq pins; the store over it, with its
// constructors, comes in a later rung (V3), and its exported API is the store's.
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
//
// Deprecated: use code.jonnify.com/ecd-runtime/valkey. This path, github.com/fiberfx/ecd-runtime/go/valkey, takes no new versions.
package valkey
