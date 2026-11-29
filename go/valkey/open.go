package valkey

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// resolve answers the lease and the bound of o: a Lease of 0 is DefaultLease, and a Bound of 0 is half the lease, at
// most 10 s. A lease below 30 ms, a bound below 10 ms and a bound not below the lease are refused.
func (o Options) resolve() (lease, bound time.Duration, err error) {
	lease, bound = o.Lease, o.Bound
	if lease == 0 {
		lease = DefaultLease
	}
	if bound == 0 {
		bound = min(lease/2, replyBound)
	}
	switch {
	case lease < minLease:
		return 0, 0, fmt.Errorf("a lease of %v, below %v", lease, minLease)
	case bound < minBound:
		return 0, 0, fmt.Errorf("a bound of %v, below %v", bound, minBound)
	case bound >= lease:
		return 0, 0, fmt.Errorf("a bound of %v, not below the lease of %v", bound, lease)
	}
	return lease, bound, nil
}

// minBound is the shortest bound Options admits: Create's WAITAOF waits half of it, at least the 1 ms WAITAOF takes.
const minBound = 10 * time.Millisecond

// newEnough reports whether v, a valkey_version (major.minor.patch, digits), is 9.2.0 or later, the first whose EXEC
// takes conditions.
func newEnough(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	n := make([]int, 3)
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || p == "" || p[0] == '+' || p[0] == '-' {
			return false
		}
		n[i] = x
	}
	return n[0] > 9 || n[0] == 9 && n[1] >= 2
}

// infoField answers the value of field in the text of INFO, "" when it is absent. Under RESP3 INFO is a verbatim
// string, whose format prefix "txt:" valkey-go keeps.
func infoField(info, field string) string {
	for _, line := range strings.Split(strings.TrimPrefix(info, "txt:"), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), field+":"); ok {
			return v
		}
	}
	return ""
}

// admit reads INFO server and INFO persistence over w and refuses, with an error that matches ErrServer, a server
// below 9.2.0 and a server without AOF. op names the call.
func admit(ctx context.Context, w *writer, op string) error {
	r, err := w.send(ctx, pipeline{pre: [][]string{{"INFO", "server"}, {"INFO", "persistence"}}})
	if err != nil {
		return fmt.Errorf("valkey: %s: INFO: %w", op, err)
	}
	srv, err := r.pre[0].ToString()
	if err != nil {
		return fmt.Errorf("valkey: %s: INFO server: %w", op, err)
	}
	per, err := r.pre[1].ToString()
	if err != nil {
		return fmt.Errorf("valkey: %s: INFO persistence: %w", op, err)
	}
	if v := infoField(srv, "valkey_version"); !newEnough(v) {
		return fmt.Errorf("valkey: %s: valkey_version %q, below 9.2.0: %w", op, v, ErrServer)
	}
	if aof := infoField(per, "aof_enabled"); aof != "1" {
		return fmt.Errorf("valkey: %s: aof_enabled %q: no commit could be synced: %w", op, aof, ErrServer)
	}
	return nil
}

// connect dials the server at addr with the reply bound, dedicates the owner's connection and admits the server.
// On an error it closes what it opened. op names the call.
func connect(ctx context.Context, addr, op string, bound time.Duration) (*client, *writer, error) {
	c, err := dial(addr, bound)
	if err != nil {
		return nil, nil, fmt.Errorf("valkey: %s: %w", op, err)
	}
	w, err := c.openWriter(ctx)
	if err != nil {
		c.close()
		return nil, nil, fmt.Errorf("valkey: %s: %w", op, err)
	}
	if err := admit(ctx, w, op); err != nil {
		w.close()
		c.close()
		return nil, nil, err
	}
	return c, w, nil
}

// histRow is a lineage row of hist: the lineage, the parent lineage ("-" for none), the fork seq, the cause and the
// time in Unix milliseconds, separated by spaces.
func histRow(lineage [16]byte, parent *[16]byte, fork uint64, cause string, ms int64) string {
	p := "-"
	if parent != nil {
		p = hex.EncodeToString(parent[:])
	}
	return hex.EncodeToString(lineage[:]) + " " + p + " " + seqText(fork) + " " + cause + " " +
		strconv.FormatInt(ms, 10)
}

// Create makes a new store named name on the server at addr for the catalog cat and returns it opened and owned, as
// Open returns it, with no window in which another owner could open it. It refuses a nil catalog, an empty name, a
// catalog whose record the store cannot hold (a CID 0, a CID or a name declared twice, an unknown form, a size below
// 0) and Options it does not admit, before it dials; then a server below 9.2.0 or without AOF, with an error that
// matches ErrServer; then a name whose pointer exists, with an error that matches store.ErrExist and no change. It
// draws an instance, a store id, a lineage and the owner's token from crypto/rand and, in one pipeline on the owner's
// connection, takes the lease (SET own NX PX), then writes in one MULTI/EXEC meta (format ecr-valkey/1, created,
// class D2), id, the lineage row of the create in hist, the catalog record in cat, seq 0, vgen 0 and the name
// pointer, the EXEC guarded by NX on the name pointer and IFEQ own on the token, then WAITAOF 1 0; a create whose
// WAITAOF is short of local 1 is an error that matches store.ErrUnconfirmed. ctx bounds Create until its pipeline is
// handed over.
func Create(ctx context.Context, addr, name string, cat *ecd.Catalog, opts Options) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("valkey: create: %w", err)
	}
	switch {
	case cat == nil:
		return nil, errors.New("valkey: create: a nil catalog")
	case name == "":
		return nil, errors.New("valkey: create: an empty name")
	}
	if err := validRecord(cat.Components); err != nil {
		return nil, fmt.Errorf("valkey: create: the catalog: %w", err)
	}
	lease, bound, err := opts.resolve()
	if err != nil {
		return nil, fmt.Errorf("valkey: create: %w", err)
	}
	var id store.Identity
	inst, ierr := newToken()
	token, terr := newToken()
	_, serr := rand.Read(id.StoreID[:])
	_, lerr := rand.Read(id.Lineage[:])
	if err := errors.Join(ierr, terr, serr, lerr); err != nil {
		return nil, fmt.Errorf("valkey: create: crypto/rand: %w", err)
	}
	c, w, err := connect(ctx, addr, "create", bound)
	if err != nil {
		return nil, err
	}
	k := keysOf(inst)
	rec := ecd.Record(cat)
	ms := time.Now().UnixMilli()
	p := pipeline{
		pre: [][]string{acquireCmd(k, token, lease)},
		tx: [][]string{
			{"HSET", k.meta(), metaFieldFormat, metaFormat, metaFieldCreated, strconv.FormatInt(ms, 10),
				metaFieldClass, store.D2.String()},
			{"HSET", k.id(), idFieldStore, string(id.StoreID[:]), idFieldLineage, string(id.Lineage[:])},
			{"RPUSH", k.hist(), histRow(id.Lineage, nil, 0, causeCreate, ms)},
			{"SET", k.cat(), encodeCatalog(rec)},
			{"SET", k.seq(), seqText(0)},
			{"SET", k.vgen(), seqText(0)},
			{"SET", nameKey(name), inst},
		},
		conds: []string{"NX", nameKey(name), "IFEQ", k.own(), token},
		aof:   &barrier{local: 1, timeout: bound / 2},
	}
	fail := func(err error) (*Store, error) {
		w.close()
		c.close()
		return nil, err
	}
	r, err := w.send(ctx, p)
	switch {
	case isDiscarded(err):
		// EXEC's conditions failed: the name pointer exists (another store, or a Create that won the race), or the
		// lease of the fresh instance was taken.
		if terr := taken(k, r.pre[0]); terr != nil {
			return fail(fmt.Errorf("valkey: create %q: %w", name, terr))
		}
		release(context.Background(), w, k, token)
		return fail(fmt.Errorf("valkey: create %q: the name is taken: %w", name, store.ErrExist))
	case err != nil:
		return fail(fmt.Errorf("valkey: create %q: %w", name, unconfirmed(err)))
	case r.aofErr != nil || r.aofLocal < 1:
		return fail(fmt.Errorf("valkey: create %q: WAITAOF answered local %d (%v), want 1: %w", name, r.aofLocal,
			r.aofErr, store.ErrUnconfirmed))
	}
	return start(&Store{c: c, w: w, k: k, name: name, inst: inst, token: token, lease: lease, rec: rec, id: id}), nil
}

// start starts the lease renewal of s and answers s.
func start(s *Store) *Store {
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go s.keep()
	return s
}

// Open opens the store named name on the server at addr and takes its owner lease. It never creates, repairs or
// migrates. It refuses Options it does not admit before it dials; then a server below 9.2.0 or without AOF, with an
// error that matches ErrServer; then a name without a pointer, with an error that matches fs.ErrNotExist. In one
// pipeline on the owner's connection it takes the lease (SET own NX PX), which another owner's, in this process or
// another, refuses with an error that names the store and matches store.ErrHeld, and reads meta, id and cat: a meta
// format other than ecr-valkey/1, a missing meta, id or cat, an id that is not two fields of 16 bytes and a catalog
// record that it cannot read are refused with an error that matches ErrFormat, and the lease is released. The record
// and the identity are read once and kept. ctx bounds Open until its last pipeline is handed over.
func Open(ctx context.Context, addr, name string, opts Options) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("valkey: open: %w", err)
	}
	lease, bound, err := opts.resolve()
	if err != nil {
		return nil, fmt.Errorf("valkey: open: %w", err)
	}
	token, err := newToken()
	if err != nil {
		return nil, fmt.Errorf("valkey: open: crypto/rand: %w", err)
	}
	c, w, err := connect(ctx, addr, "open", bound)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Store, error) {
		w.close()
		c.close()
		return nil, err
	}
	r, err := w.send(ctx, pipeline{pre: [][]string{{"GET", nameKey(name)}}})
	if err != nil {
		return fail(fmt.Errorf("valkey: open %q: %w", name, err))
	}
	inst, err := r.pre[0].ToString()
	switch {
	case isNil(err):
		return fail(fmt.Errorf("valkey: open %q: no store has the name: %w", name, fs.ErrNotExist))
	case err != nil:
		return fail(fmt.Errorf("valkey: open %q: GET %s: %w", name, nameKey(name), err))
	case !validInst(inst):
		return fail(fmt.Errorf("valkey: open %q: the name pointer holds %q, not an instance: %w", name, inst,
			ErrFormat))
	}
	k := keysOf(inst)
	r, err = w.send(ctx, pipeline{pre: [][]string{acquireCmd(k, token, lease), {"HGETALL", k.meta()},
		{"HGETALL", k.id()}, {"GET", k.cat()}}})
	if err != nil {
		return fail(fmt.Errorf("valkey: open %q: %w", name, err))
	}
	if err := taken(k, r.pre[0]); err != nil {
		return fail(fmt.Errorf("valkey: open %q: %w", name, err))
	}
	id, rec, err := described(r.pre[1:])
	if err != nil {
		release(context.Background(), w, k, token)
		return fail(fmt.Errorf("valkey: open %q: %s: %w", name, k.prefix(), err))
	}
	return start(&Store{c: c, w: w, k: k, name: name, inst: inst, token: token, lease: lease, rec: rec, id: id}), nil
}

// isNil reports whether err is valkey-go's Null answer.
func isNil(err error) bool { return valkeygo.IsValkeyNil(err) }

// described reads the answers of HGETALL meta, HGETALL id and GET cat: the identity and the catalog record. What it
// refuses is an error that matches ErrFormat, and an error of the server is returned as it is.
func described(res []valkeygo.ValkeyResult) (store.Identity, ecd.CatalogRecord, error) {
	var id store.Identity
	var rec ecd.CatalogRecord
	refuse := func(what string, a ...any) error { return fmt.Errorf("%s: %w", fmt.Sprintf(what, a...), ErrFormat) }
	meta, err := res[0].AsStrMap()
	if err != nil {
		return id, rec, fmt.Errorf("HGETALL meta: %w", err)
	}
	if len(meta) == 0 {
		return id, rec, refuse("no meta")
	}
	if f := meta[metaFieldFormat]; f != metaFormat {
		return id, rec, refuse("meta format %q", f)
	}
	ids, err := res[1].AsStrMap()
	if err != nil {
		return id, rec, fmt.Errorf("HGETALL id: %w", err)
	}
	sid, lin := ids[idFieldStore], ids[idFieldLineage]
	if len(sid) != 16 || len(lin) != 16 {
		return id, rec, refuse("id holds a store id of %d bytes and a lineage of %d; want 16 each", len(sid), len(lin))
	}
	copy(id.StoreID[:], sid)
	copy(id.Lineage[:], lin)
	v, err := res[2].ToString()
	switch {
	case isNil(err):
		return id, rec, refuse("no catalog record")
	case err != nil:
		return id, rec, fmt.Errorf("GET cat: %w", err)
	}
	if rec, err = decodeCatalog(v); err != nil {
		return id, rec, refuse("%v", err)
	}
	return id, rec, nil
}
