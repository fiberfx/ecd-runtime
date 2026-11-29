package sqlite_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
)

// timedLog returns copies of the deeds that a view of s yields from Log(0), each with its seq and its commit time, in
// the order it yields them.
func timedLog(t *testing.T, s store.Viewer) []v2Logged {
	t.Helper()
	var l []v2Logged
	err := logTime(s, 0, func(seq uint64, ms int64, d ecd.Deed) error {
		l = append(l, v2Logged{seq: seq, ms: ms, deed: copyDeeds([]ecd.Deed{d})[0]})
		return nil
	})
	if err != nil {
		t.Fatalf("Log(0): %v", err)
	}
	return l
}

// sameTimedLog fails the test unless got holds the deeds of want in the same order, each with its seq, its commit
// time and its bytes.
func sameTimedLog(t *testing.T, what string, got, want []v2Logged) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d deeds; want %d", what, len(got), len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.seq != w.seq || g.ms != w.ms || !bytes.Equal(encodeDeed(g.deed), encodeDeed(w.deed)) {
			t.Fatalf("%s: deed %d: seq %d, ms %d, %.40x; want seq %d, ms %d, %.40x", what, i, g.seq, g.ms,
				encodeDeed(g.deed), w.seq, w.ms, encodeDeed(w.deed))
		}
	}
}

// listSource is a store.DeedSource that yields the deeds of l above after, in order, and stops at the first deed of
// seq stop: it calls during, then returns fail, or panics when fail is nil. A stop of 0 never stops.
func listSource(l []v2Logged, stop uint64, during func(), fail error) store.DeedSource {
	return func(after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
		for _, x := range l {
			if x.seq <= after {
				continue
			}
			if x.seq == stop {
				during()
				if fail == nil {
					panic(fmt.Sprintf("the source panics at seq %d", stop))
				}
				return fail
			}
			if err := f(x.seq, x.ms, x.deed); err != nil {
				return err
			}
		}
		return nil
	}
}

// rebuildOf rebuilds the store that a view of src reads into a new store at path, through sqlite.Rebuild of the
// view's Log with the identity from and no drop, which must succeed, and returns the seq Rebuild returns.
func rebuildOf(t *testing.T, path string, cat *ecd.Catalog, src store.Viewer, from store.Identity) uint64 {
	t.Helper()
	var seq uint64
	err := src.View(bg, func(v *ecd.View) error {
		var err error
		seq, err = sqlite.Rebuild(bg, path, cat, v.Log, from, nil)
		return err
	})
	if err != nil {
		t.Fatalf("Rebuild(%s): %v", path, err)
	}
	return seq
}

// rebuildCaught calls sqlite.Rebuild with no drop and returns what it returns, and the value of its panic, nil when
// it returns.
func rebuildCaught(path string, cat *ecd.Catalog, src store.DeedSource, from store.Identity) (seq uint64,
	panicked any, err error) {
	defer func() { panicked = recover() }()
	seq, err = sqlite.Rebuild(bg, path, cat, src, from, nil)
	return seq, nil, err
}

// historyRow is one row of ecd_history; parent is nil for NULL.
type historyRow struct {
	lineage, parent []byte
	fork            int64
	cause           string
	at              int64
}

// historyOf reads every row of ecd_history of the store file at path through a connection of its own.
func historyOf(t *testing.T, path string) []historyRow {
	t.Helper()
	rows, err := rawDB(t, path).Query("SELECT lineage, parent, fork, cause, at FROM ecd_history")
	if err != nil {
		t.Fatalf("ecd_history: %v", err)
	}
	defer rows.Close()
	var h []historyRow
	for rows.Next() {
		var r historyRow
		if err := rows.Scan(&r.lineage, &r.parent, &r.fork, &r.cause, &r.at); err != nil { // NULL scans as nil
			t.Fatalf("ecd_history: %v", err)
		}
		h = append(h, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("ecd_history: %v", err)
	}
	return h
}

// oneRebuildRow fails the test unless the history of the store at path holds one row: of the lineage, the parent
// (nil for NULL) and the fork, cause rebuild, at a time in [from, to].
func oneRebuildRow(t *testing.T, path string, lineage [16]byte, parent []byte, fork uint64, from, to int64) {
	t.Helper()
	h := historyOf(t, path)
	if len(h) != 1 {
		t.Fatalf("ecd_history holds %d rows; want the rebuild's one", len(h))
	}
	r := h[0]
	sameParent := bytes.Equal(r.parent, parent) && (r.parent == nil) == (parent == nil)
	if !bytes.Equal(r.lineage, lineage[:]) || !sameParent || r.fork != int64(fork) || r.cause != "rebuild" ||
		r.at < from || r.at > to {
		t.Errorf("ecd_history: lineage %x, parent %x (NULL %v), fork %d, cause %q, at %d; want lineage %x, "+
			"parent %x (NULL %v), fork %d, cause rebuild, at in [%d, %d]", r.lineage, r.parent, r.parent == nil,
			r.fork, r.cause, r.at, lineage, parent, parent == nil, fork, from, to)
	}
}

// nothingAt fails the test unless nothing is at path, at "<path>.rebuild" and at the -wal and -shm files of both. The
// lock file stays, as after a refused Create.
func nothingAt(t *testing.T, what, path string) {
	t.Helper()
	for _, p := range []string{path, path + "-wal", path + "-shm", path + ".rebuild", path + ".rebuild-wal",
		path + ".rebuild-shm"} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: Lstat(%s): %v; want no file", what, p, err)
		}
	}
}

// kindRows reads the stored rows of the eids of each kind of storeCatalog among ids, in one view of s per kind, and
// returns them kind by kind in catalog order.
func kindRows(t *testing.T, s store.Viewer, ids []eid.ID) [][]storedRow {
	t.Helper()
	var all [][]storedRow
	for _, k := range []ecd.Kind{kindAll, kindTouch, kindOther} {
		var of []eid.ID
		for _, id := range ids {
			if ecd.KindOf(id) == k {
				of = append(of, id)
			}
		}
		_, rows := readAll(t, fmt.Sprintf("Rows(%v)", k), func(f func(at uint64, src ecd.RowSource) error) error {
			return rowsAt(s, k, of, f)
		})
		all = append(all, rows)
	}
	return all
}

// sameKindRows fails the test unless a and b hold the same rows of each kind.
func sameKindRows(t *testing.T, what string, a, b [][]storedRow) {
	t.Helper()
	for i := range a {
		if !sameRows(a[i], b[i]) {
			t.Errorf("%s: the rows of kind %d differ: %d rows and %d rows", what, i, len(a[i]), len(b[i]))
		}
	}
}

// TestRebuild holds sqlite.Rebuild: a store of version 2 carried to version 3, a failed or panicking replay that
// leaves nothing, the destination's lock taken first, a store of version 3 rebuilt into a new lineage, and replays
// between SQLite and mem that answer the same logs and rows.
func TestRebuild(t *testing.T) {
	// Row R30-05: testdata/v2.sql, read through OpenReader, which answers no identity, and one view's Log, rebuilds
	// into a store of version 3: Open succeeds, its Log equals the source's with the commit times, its store id is a
	// new one, and its one row of ecd_history names its lineage, no parent (NULL), fork 2 and cause rebuild. The file
	// of version 2 is not written. Violating case: Open of the source itself is refused (row R28-09).
	t.Run("R30-05", func(t *testing.T) {
		old := v2Store(t)
		before := files(t, old)
		r := openReader(t, old)
		from, ok := r.Identity()
		if ok || from != (store.Identity{}) {
			t.Fatalf("Identity of a reader of a store of version 2: %v, %v; want the zero Identity and false", from, ok)
		}
		want, _ := v2Log(t)
		sameTimedLog(t, "the log of the store of version 2", timedLog(t, r), want)

		path := filepath.Join(t.TempDir(), "rebuilt.db")
		start := time.Now().UnixMilli()
		if seq := rebuildOf(t, path, storeCatalog(), r, from); seq != 2 {
			t.Errorf("Rebuild of the store of version 2: seq %d; want 2", seq)
		}
		end := time.Now().UnixMilli()
		s := openStore(t, path)
		sameTimedLog(t, "the rebuilt log", timedLog(t, s), want)
		id := s.Identity()
		if id.StoreID == ([16]byte{}) || id.Lineage == ([16]byte{}) {
			t.Errorf("the rebuilt store's identity %v has a zero half; want a new store id and lineage", id)
		}
		oneRebuildRow(t, path, id.Lineage, nil, 2, start, end)
		if after := files(t, old); !bytes.Equal(after, before) {
			t.Errorf("the rebuild changed the file of version 2")
		}
		if v, err := sqlite.Open(bg, old); !errors.Is(err, sqlite.ErrSchema) {
			if err == nil {
				v.Close()
			}
			t.Errorf("Open of the store of version 2 after its rebuild: %v; want an error that matches ErrSchema", err)
		}
	})

	// Row R30-06: a source that fails at seq 2, and one that panics at seq 2, after it yielded the deeds of seq 1, leave
	// nothing at the path, nor at "<path>.rebuild" and its -wal and -shm files, and nothing is at the path while the
	// replay runs; a leftover "<path>.rebuild" and -wal, planted as a killed Rebuild leaves them, is cleared under the
	// lock, and the next Rebuild succeeds. Violating case: the same source with no stop rebuilds the store whole.
	t.Run("R30-06", func(t *testing.T) {
		_, src := newStore(t)
		m := &countMinter{}
		a, b := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
		commitWant(t, src, "seq 1", deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 0)))),
			[]ecd.Outcome{ecd.Committed}, 1)
		commitWant(t, src, "seq 2", deedsOf(t, m, ops(spawnOp(b), setOp(b, cidTwo, val(2, 0, 0))),
			ops(setOp(a, cidMark, nil))), []ecd.Outcome{ecd.Committed, ecd.Committed}, 2)
		l := timedLog(t, src)

		path := filepath.Join(t.TempDir(), "rebuilt.db")
		var during []string
		look := func() {
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				during = append(during, fmt.Sprintf("Lstat(%s): %v", path, err))
			}
		}
		errSource := errors.New("the source fails at seq 2")
		seq, p, err := rebuildCaught(path, storeCatalog(), listSource(l, 2, look, errSource), store.Identity{})
		if err == nil || p != nil || seq != 0 {
			t.Errorf("Rebuild of a source that fails at seq 2: seq %d, panic %v, %v; want 0 and an error", seq, p, err)
		}
		nothingAt(t, "after a source that failed", path)
		seq, p, err = rebuildCaught(path, storeCatalog(), listSource(l, 2, look, nil), store.Identity{})
		if (p == nil && err == nil) || seq != 0 {
			t.Errorf("Rebuild of a source that panics at seq 2: seq %d, panic %v, %v; want 0 and the panic or an error",
				seq, p, err)
		}
		nothingAt(t, "after a source that panicked", path)
		if len(during) > 0 {
			t.Errorf("while the replay ran, something was at the path: %v", during)
		}

		for _, f := range []string{path + ".rebuild", path + ".rebuild-wal"} {
			if err := os.WriteFile(f, []byte("left by a killed rebuild"), 0o644); err != nil {
				t.Fatalf("WriteFile(%s): %v", f, err)
			}
		}
		seq, p, err = rebuildCaught(path, storeCatalog(), listSource(l, 0, nil, nil), store.Identity{})
		if err != nil || p != nil || seq != 2 {
			t.Fatalf("Rebuild over a leftover temporary file: seq %d, panic %v, %v; want 2", seq, p, err)
		}
		for _, f := range []string{path + ".rebuild", path + ".rebuild-wal", path + ".rebuild-shm"} {
			if _, err := os.Lstat(f); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("after the Rebuild, Lstat(%s): %v; want no file", f, err)
			}
		}
		sameTimedLog(t, "the log rebuilt after the failures", timedLog(t, openStore(t, path)), l)
	})

	// Row R30-07: while an owner holds a store at the path, Rebuild answers an error that matches store.ErrHeld, not
	// store.ErrExist, and changes no file; after the owner's Close it answers one that matches store.ErrExist, not
	// store.ErrHeld. Violating case: a path where nothing is rebuilds.
	t.Run("R30-07", func(t *testing.T) {
		path, s := newStore(t)
		before := files(t, path)
		empty := listSource(nil, 0, nil, nil)
		_, p, err := rebuildCaught(path, storeCatalog(), empty, store.Identity{})
		if p != nil || !errors.Is(err, store.ErrHeld) || errors.Is(err, store.ErrExist) {
			t.Errorf("Rebuild while an owner holds the path: panic %v, %v; want an error that matches ErrHeld only", p,
				err)
		}
		if after := files(t, path); !bytes.Equal(after, before) {
			t.Errorf("the refused Rebuild changed the store file")
		}
		closeStore(t, s)
		_, p, err = rebuildCaught(path, storeCatalog(), empty, store.Identity{})
		if p != nil || !errors.Is(err, store.ErrExist) || errors.Is(err, store.ErrHeld) {
			t.Errorf("Rebuild of a path where a store is: panic %v, %v; want an error that matches ErrExist only", p,
				err)
		}
		if _, err := os.Lstat(path + ".rebuild"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after the refused Rebuild, Lstat(%s.rebuild): %v; want no file", path, err)
		}
		free := filepath.Join(t.TempDir(), "free.db")
		seq, p, err := rebuildCaught(free, storeCatalog(), empty, store.Identity{})
		if err != nil || p != nil || seq != 0 {
			t.Errorf("Rebuild of an empty source at a free path: seq %d, panic %v, %v; want 0 and no error", seq, p,
				err)
		}
		closeStore(t, openStore(t, free))
	})

	// Row R30-08: a store of version 3, read through OpenReader, whose Identity answers the owner's, rebuilds into a
	// store with the same store id and a new lineage, whose one row of ecd_history names the source's lineage as
	// parent, its last seq as fork and cause rebuild, and whose Log equals the source's with the commit times.
	// Violating cases: a from with one half zero is refused and makes no file; the source's own history keeps its
	// create row.
	t.Run("R30-08", func(t *testing.T) {
		srcPath, src := newStore(t)
		m := &countMinter{}
		a := m.must(t, kindOther.Kind)
		commitWant(t, src, "seq 1", deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(3, 0, 0)))),
			[]ecd.Outcome{ecd.Committed}, 1)
		commitWant(t, src, "seq 2", deedsOf(t, m, ops(unsetOp(a, cidOne), setOp(a, cidTwo, val(3, 1, 0)))),
			[]ecd.Outcome{ecd.Committed}, 2)
		r := openReader(t, srcPath)
		from, ok := r.Identity()
		if !ok || from != src.Identity() {
			t.Fatalf("Identity of a reader of a store of version 3: %v, %v; want the owner's %v and true", from, ok,
				src.Identity())
		}

		half := filepath.Join(t.TempDir(), "half.db")
		for _, id := range []store.Identity{{StoreID: from.StoreID}, {Lineage: from.Lineage}} {
			_, p, err := rebuildCaught(half, storeCatalog(), listSource(nil, 0, nil, nil), id)
			if err == nil || p != nil {
				t.Errorf("Rebuild with the identity %v: panic %v, %v; want an error", id, p, err)
			}
			nothingAt(t, "after a from with one half zero", half)
		}

		path := filepath.Join(t.TempDir(), "rebuilt.db")
		start := time.Now().UnixMilli()
		if seq := rebuildOf(t, path, storeCatalog(), r, from); seq != 2 {
			t.Errorf("Rebuild of the store of version 3: seq %d; want 2", seq)
		}
		end := time.Now().UnixMilli()
		d := openStore(t, path)
		id := d.Identity()
		if id.StoreID != from.StoreID || id.Lineage == from.Lineage || id.Lineage == ([16]byte{}) {
			t.Errorf("the rebuilt store's identity %v; want the store id of %v and a new lineage", id, from)
		}
		oneRebuildRow(t, path, id.Lineage, from.Lineage[:], 2, start, end)
		sameTimedLog(t, "the rebuilt log", timedLog(t, d), timedLog(t, src))
		if h := historyOf(t, srcPath); len(h) != 1 || h[0].cause != "create" {
			t.Errorf("the source's history after its rebuild: %d rows; want its create row", len(h))
		}
	})

	// Row R30-09s: a seeded history of SQLite rebuilt into mem.New with store.Rebuild answers the same Log, with the
	// commit times, and the same rows of every entity the history minted; that store of mem rebuilt into SQLite with
	// sqlite.Rebuild answers the same again and keeps mem's store id. The history is not empty and leaves rows to
	// compare.
	t.Run("R30-09s", func(t *testing.T) {
		_, s := newStore(t)
		h := runHistory(t, engineCases[0], s, 7)
		want := timedLog(t, s)
		if len(want) == 0 {
			t.Fatalf("the seeded history committed no deed")
		}
		ids := allIDs(h.minter)
		for _, id := range h.minter.minted {
			if ecd.KindOf(id) == kindTouch {
				ids = append(ids, id)
			}
		}
		rows := kindRows(t, s, ids)
		if n := len(rows[0]) + len(rows[1]) + len(rows[2]); n == 0 {
			t.Fatalf("the seeded history left no row of %d entities", len(ids))
		}

		m := mem.New(h.cat)
		t.Cleanup(func() { m.Close() })
		err := s.View(bg, func(v *ecd.View) error {
			seq, err := store.Rebuild(bg, v.Log, m, nil)
			if err == nil && seq != v.Seq() {
				err = fmt.Errorf("store.Rebuild into mem: seq %d; want the view's %d", seq, v.Seq())
			}
			return err
		})
		if err != nil {
			t.Fatalf("store.Rebuild into mem: %v", err)
		}
		sameTimedLog(t, "SQLite to mem", timedLog(t, m), want)
		sameKindRows(t, "SQLite to mem", kindRows(t, m, ids), rows)

		path := filepath.Join(t.TempDir(), "from-mem.db")
		if seq := rebuildOf(t, path, h.cat, m, m.Identity()); seq != want[len(want)-1].seq {
			t.Errorf("Rebuild from mem: seq %d; want %d", seq, want[len(want)-1].seq)
		}
		d := openStore(t, path)
		sameTimedLog(t, "mem to SQLite", timedLog(t, d), want)
		sameKindRows(t, "mem to SQLite", kindRows(t, d, ids), rows)
		if d.Identity().StoreID != m.Identity().StoreID {
			t.Errorf("the store rebuilt from mem: store id %v; want mem's %v", d.Identity(), m.Identity())
		}
	})
}
