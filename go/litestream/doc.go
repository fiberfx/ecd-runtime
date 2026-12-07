// Package litestream is a client of the control socket of a Litestream sidecar, for the protocol of Litestream
// v0.5.18: plain HTTP over a unix socket, with the calls GET /info, GET /list and POST /sync.
//
// Litestream runs beside the owner process as its own program. This package never imports, links or loads it, and
// holds no code taken from it: it speaks the socket's wire protocol only, with the standard library, so the module has
// no requirement.
//
// The client is for the Replicated capability that a later rung of Entity Component Runtime gives an owner store
// replicated by Litestream. That capability answers "covered >= seq s" with a SyncWait that succeeded and was sent
// after the commit at s returned: Litestream then reports that it uploaded every transaction it had seen, the commit at
// s among them. A SyncWait confirms only on HTTP 200 with the status "synced" or "no_change" and a replicated TXID at
// least the TXID; every other answer, a timeout of the server or of the caller's context and a dropped connection
// included, is ErrUnconfirmed, so a caller never reads coverage from an answer that does not prove it.
//
// A TXID in a Pos is Litestream's transaction id: opaque to Entity Component Runtime, compared only with the other
// TXID of the same answer, and never compared across answers of different sidecar processes or lineages, since a
// sidecar restart or a new lineage may number transactions afresh. A SyncWait blocks for up to the seconds left of its
// context, so it never runs on the owner goroutine's commit path: a host calls it from another goroutine, after the
// commit returned.
//
// Dial refuses a path that is not a socket and asks the sidecar for its Info once. CheckVersion compares that Info
// with the version the host pins; the pin is the host's, and the package holds none. Close ends the client, after
// which every call answers ErrClosed.
//
// Limits: the client fences nothing (two owners or two sidecars on one database are not detected here) and restores
// nothing; fencing and restore are later rungs, RR2 and RR3.
//
// Deprecated: use code.jonnify.com/ecd-runtime/litestream. This path, github.com/fiberfx/ecd-runtime/go/litestream, takes no new versions.
package litestream
