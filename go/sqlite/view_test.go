package sqlite_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// bg is the context of the tests' calls that no test cancels.
var bg = context.Background()

// rowsAt reads Rows inside one view of s and passes f the view's seq: the old callback form of Rows, on a View.
func rowsAt(s store.Viewer, k ecd.Kind, ids []eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	return s.View(bg, func(v *ecd.View) error {
		return v.Rows(k, ids, func(src ecd.RowSource) error { return f(v.Seq(), src) })
	})
}

// scanAt reads Scan inside one view of s and passes f the view's seq.
func scanAt(s store.Viewer, k ecd.Kind, c ecd.CID, after eid.ID, f func(at uint64, src ecd.RowSource) error) error {
	return s.View(bg, func(v *ecd.View) error {
		return v.Scan(k, c, after, func(src ecd.RowSource) error { return f(v.Seq(), src) })
	})
}

// logAt reads Log inside one view of s, with no commit time: the old form of Log.
func logAt(s store.Viewer, after uint64, f func(seq uint64, d ecd.Deed) error) error {
	return s.View(bg, func(v *ecd.View) error {
		return v.Log(after, func(seq uint64, _ int64, d ecd.Deed) error { return f(seq, d) })
	})
}

// logTime reads Log inside one view of s, with each deed's commit time.
func logTime(s store.Viewer, after uint64, f func(seq uint64, ms int64, d ecd.Deed) error) error {
	return s.View(bg, func(v *ecd.View) error { return v.Log(after, f) })
}

// bodyAt reads Body inside one view of s and returns the view's seq with what Body returns.
func bodyAt(s store.Viewer, id eid.ID, c ecd.CID, dst []byte) (at uint64, b []byte, ok bool, err error) {
	err = s.View(bg, func(v *ecd.View) error {
		var err error
		at = v.Seq()
		b, ok, err = v.Body(id, c, dst)
		return err
	})
	return at, b, ok, err
}

// TestView holds the reads of a view of the store and of a reader: one transaction at one seq, a read inside another
// read's callback, the nesting guard and the callback's error unchanged.
func TestView(t *testing.T) {
	t.Run("V26-01", func(t *testing.T) {
		// Rows, Scan, Log and Body in one view answer at v.Seq() with the values committed before it, while the owner
		// commits between them a new value of E's component, a new entity F and a destroy of G. Violating case: a view
		// begun after that commit answers the new values at the next seq.
		for _, viewer := range []string{"store", "reader"} {
			t.Run(viewer, func(t *testing.T) {
				path, s := newStore(t)
				m := &countMinter{}
				e, g := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
				commitWant(t, s, "spawn E and G", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1))),
					ops(spawnOp(g), setOp(g, cidOne, val(1, 0, 2)))), []ecd.Outcome{ecd.Committed, ecd.Committed}, 1)
				var v0 store.Viewer = s
				if viewer == "reader" {
					v0 = openReader(t, path)
				}
				f := m.must(t, kindAll.Kind)
				late := deedsOf(t, m, ops(setOp(e, cidOne, val(9, 0, 1))), ops(spawnOp(f), setOp(f, cidOne, val(9, 0, 2))),
					ops(destroyOp(g)))
				old := []storedRow{{e, cidOne, val(1, 0, 1)}, {g, cidOne, val(1, 0, 2)}}
				err := v0.View(bg, func(v *ecd.View) error {
					if v.Seq() != 1 {
						return fmt.Errorf("Seq %d; want 1", v.Seq())
					}
					commitWant(t, s, "the commit inside the view", late,
						[]ecd.Outcome{ecd.Committed, ecd.Committed, ecd.Committed}, 2)
					var rows, scan []storedRow
					if err := v.Rows(kindAll, []eid.ID{e, f, g}, func(src ecd.RowSource) (err error) {
						rows, err = collect(src)
						return err
					}); err != nil {
						return fmt.Errorf("Rows: %w", err)
					}
					if !sameRows(rows, old) {
						return fmt.Errorf("Rows after the commit: %v; want %v", rows, old)
					}
					if err := v.Scan(kindAll, cidOne, eid.ID{}, func(src ecd.RowSource) (err error) {
						scan, err = collect(src)
						return err
					}); err != nil {
						return fmt.Errorf("Scan: %w", err)
					}
					if !sameRows(scan, old) {
						return fmt.Errorf("Scan after the commit: %v; want %v", scan, old)
					}
					var seqs []uint64
					if err := v.Log(0, func(seq uint64, _ int64, _ ecd.Deed) error {
						seqs = append(seqs, seq)
						return nil
					}); err != nil {
						return fmt.Errorf("Log: %w", err)
					}
					if !slices.Equal(seqs, []uint64{1, 1}) {
						return fmt.Errorf("Log(0) after the commit yields seqs %v; want [1 1]", seqs)
					}
					b, ok, err := v.Body(e, cidOne, nil)
					if err != nil || !ok || !bytes.Equal(b, val(1, 0, 1)) {
						return fmt.Errorf("Body(E) after the commit: %x, %v, %v; want %x, true", b, ok, err, val(1, 0, 1))
					}
					if v.Seq() != 1 {
						return fmt.Errorf("Seq after the commit %d; want 1", v.Seq())
					}
					return nil
				})
				if err != nil {
					t.Fatalf("View: %v", err)
				}
				at, b, ok, err := bodyAt(v0, e, cidOne, nil)
				if err != nil || at != 2 || !ok || !bytes.Equal(b, val(9, 0, 1)) {
					t.Errorf("Body(E) in a later view: seq %d, %x, %v, %v; want seq 2, %x", at, b, ok, err, val(9, 0, 1))
				}
			})
		}
	})

	t.Run("nested-read", func(t *testing.T) {
		// A Body inside a Scan's callback and a Rows inside a Log's callback read the same transaction: they answer the
		// values at the view's seq, with no error, while a commit lands from the Scan's callback.
		_, s := newStore(t)
		m := &countMinter{}
		e := m.must(t, kindAll.Kind)
		commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
			[]ecd.Outcome{ecd.Committed}, 1)
		late := deedsOf(t, m, ops(setOp(e, cidOne, val(9, 0, 1))))
		err := within(t, "reads nested in one view", func() error {
			return s.View(bg, func(v *ecd.View) error {
				if err := v.Scan(kindAll, cidOne, eid.ID{}, func(src ecd.RowSource) error {
					out := make([]ecd.Outcome, 1)
					if seq, err := s.Commit(bg, late, out); err != nil || seq != 2 || out[0] != ecd.Committed {
						return fmt.Errorf("a commit inside the scan: seq %d, %v, %v; want 2, committed", seq, out[0], err)
					}
					var r ecd.Row
					if ok, err := src.Next(&r); err != nil || !ok {
						return fmt.Errorf("the scan's first row: %v, %v", ok, err)
					}
					b, ok, err := v.Body(r.Entity, cidOne, nil)
					if err != nil || !ok || !bytes.Equal(b, val(1, 0, 1)) {
						return fmt.Errorf("Body inside Scan: %x, %v, %v; want %x", b, ok, err, val(1, 0, 1))
					}
					return nil
				}); err != nil {
					return err
				}
				return v.Log(0, func(uint64, int64, ecd.Deed) error {
					return v.Rows(kindAll, []eid.ID{e}, func(src ecd.RowSource) error {
						rows, err := collect(src)
						if err == nil && !sameRows(rows, []storedRow{{e, cidOne, val(1, 0, 1)}}) {
							err = fmt.Errorf("Rows inside Log: %v; want the value at seq 1", rows)
						}
						return err
					})
				})
			})
		})
		if err != nil {
			t.Fatalf("a read inside another read's callback: %v; want nil", err)
		}
	})

	t.Run("V26-10", func(t *testing.T) {
		// A View or a Hydrate made inside a view's callback, or inside the callback of a read of the view, answers at
		// once an error that matches ErrNested, on the store and on a reader; a Commit inside commits. Violating cases:
		// after the view returns the same calls succeed, and a view of another store inside the callback succeeds.
		path, s := newStore(t)
		m := &countMinter{}
		e := m.must(t, kindAll.Kind)
		commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
			[]ecd.Outcome{ecd.Committed}, 1)
		en := openEngine(t, engineCases[0], storeCatalog())
		r := openReader(t, path)
		_, other := newStore(t)
		// Each inner call takes a ctx with a deadline of its own, so a guard that admits it fails the row, with the
		// wait for the one reader connection cut at 2 s, rather than hangs it.
		bounded := func(f func(ctx context.Context) error) func() error {
			return func() error {
				ctx, cancel := context.WithTimeout(bg, 2*time.Second)
				defer cancel()
				return f(ctx)
			}
		}
		nothing := func(*ecd.View) error { return nil }
		type inner struct {
			name string
			run  func() error
		}
		for _, o := range []struct {
			name  string
			outer store.Viewer
			inner []inner
		}{
			{"store", s, []inner{
				{"View", bounded(func(ctx context.Context) error { return s.View(ctx, nothing) })},
				{"Hydrate", bounded(func(ctx context.Context) error {
					_, err := s.Hydrate(ctx, en, &ecd.Catalog{})
					return err
				})},
			}},
			{"reader", r, []inner{{"View", bounded(func(ctx context.Context) error { return r.View(ctx, nothing) })}}},
		} {
			for _, in := range o.inner {
				wrap := map[string]func(v *ecd.View) error{
					"the view": func(*ecd.View) error {
						return in.run()
					},
					"Rows": func(v *ecd.View) error {
						return v.Rows(kindAll, []eid.ID{e}, func(ecd.RowSource) error { return in.run() })
					},
					"Scan": func(v *ecd.View) error {
						return v.Scan(kindAll, cidOne, eid.ID{}, func(ecd.RowSource) error { return in.run() })
					},
					"Log": func(v *ecd.View) error {
						return v.Log(0, func(uint64, int64, ecd.Deed) error { return in.run() })
					},
				}
				for where, f := range wrap {
					what := fmt.Sprintf("%s: %s inside %s", o.name, in.name, where)
					err := within(t, what, func() error { return o.outer.View(bg, f) })
					if !errors.Is(err, store.ErrNested) {
						t.Errorf("%s: %v; want an error that matches store.ErrNested", what, err)
					}
				}
				if err := in.run(); err != nil {
					t.Errorf("%s: %s after the view: %v; want nil", o.name, in.name, err)
				}
			}
			if err := within(t, o.name+": a view of another store inside", func() error {
				return o.outer.View(bg, func(*ecd.View) error { return other.View(bg, nothing) })
			}); err != nil {
				t.Errorf("%s: a view of another store inside the view: %v; want nil", o.name, err)
			}
		}
	})

	t.Run("V26-13", func(t *testing.T) {
		// A sentinel returned from the callback of View, and from the callbacks of v.Log, v.Scan and v.Rows that the
		// view's callback returns, comes back from View as itself, ==, never wrapped, on the store and on a reader.
		path, s := newStore(t)
		m := &countMinter{}
		e := m.must(t, kindAll.Kind)
		commitWant(t, s, "spawn E", deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1)))),
			[]ecd.Outcome{ecd.Committed}, 1)
		stop := errors.New("stop")
		for _, viewer := range []store.Viewer{s, openReader(t, path)} {
			for name, f := range map[string]func(v *ecd.View) error{
				"View": func(*ecd.View) error { return stop },
				"Log":  func(v *ecd.View) error { return v.Log(0, func(uint64, int64, ecd.Deed) error { return stop }) },
				"Scan": func(v *ecd.View) error {
					return v.Scan(kindAll, cidOne, eid.ID{}, func(ecd.RowSource) error { return stop })
				},
				"Rows": func(v *ecd.View) error {
					return v.Rows(kindAll, []eid.ID{e}, func(ecd.RowSource) error { return stop })
				},
			} {
				if err := viewer.View(bg, f); err != stop {
					t.Errorf("%T: the sentinel of %s's callback came back as %v; want the sentinel itself", viewer, name, err)
				}
			}
		}
	})
}

// TestCommit holds Commit's context.
func TestCommit(t *testing.T) {
	t.Run("V26-03", func(t *testing.T) {
		// Commit and CommitAt with a cancelled ctx answer every deed Unknown, commit nothing and return 0 and an error
		// that matches context.Canceled. Violating case: the same deeds with a live ctx commit at seq 1.
		_, s := newStore(t)
		m := &countMinter{}
		e, f := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
		deeds := deedsOf(t, m, ops(spawnOp(e), setOp(e, cidOne, val(1, 0, 1))), ops(spawnOp(f)))
		ctx, cancel := context.WithCancel(bg)
		cancel()
		out := []ecd.Outcome{ecd.Committed, ecd.Committed}
		if seq, err := s.Commit(ctx, deeds, out); !errors.Is(err, context.Canceled) || seq != 0 ||
			!slices.Equal(out, []ecd.Outcome{ecd.Unknown, ecd.Unknown}) {
			t.Errorf("Commit with a cancelled ctx: seq %d, outcomes %v, %v; want 0, every deed unknown, "+
				"an error that matches context.Canceled", seq, out, err)
		}
		out = []ecd.Outcome{ecd.Committed, ecd.Committed}
		if seq, err := s.CommitAt(ctx, 1, 0, deeds, out); !errors.Is(err, context.Canceled) || seq != 0 ||
			!slices.Equal(out, []ecd.Outcome{ecd.Unknown, ecd.Unknown}) {
			t.Errorf("CommitAt with a cancelled ctx: seq %d, outcomes %v, %v; want 0, every deed unknown, "+
				"an error that matches context.Canceled", seq, out, err)
		}
		if l := readLog(t, s, 0); len(l) != 0 {
			t.Errorf("Log(0) after the cancelled commits: %d deeds; want none", len(l))
		}
		if err := rowsAt(s, kindAll, []eid.ID{e, f}, func(_ uint64, src ecd.RowSource) error {
			rows, err := collect(src)
			if err == nil && len(rows) != 0 {
				err = fmt.Errorf("%d rows; want none", len(rows))
			}
			return err
		}); err != nil {
			t.Errorf("Rows after the cancelled commits: %v", err)
		}
		commitWant(t, s, "the same deeds with a live ctx", deeds, []ecd.Outcome{ecd.Committed, ecd.Committed}, 1)
	})
}

// TestLog holds the commit time that a view's Log answers.
func TestLog(t *testing.T) {
	t.Run("V26-05", func(t *testing.T) {
		// Log yields each deed with the Unix milliseconds of its commit, which lies between the clock read before and
		// after that Commit and which every deed of one seq shares; Log(after) starts after the seq after. Violating
		// case: two commits 20 ms apart carry two different times.
		_, s := newStore(t)
		m := &countMinter{}
		a, b, c := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
		t0 := time.Now().UnixMilli()
		commitWant(t, s, "spawn A and B", deedsOf(t, m, ops(spawnOp(a), setOp(a, cidOne, val(1, 0, 1))),
			ops(spawnOp(b), setOp(b, cidOne, val(1, 0, 2)))), []ecd.Outcome{ecd.Committed, ecd.Committed}, 1)
		t1 := time.Now().UnixMilli()
		time.Sleep(20 * time.Millisecond)
		t2 := time.Now().UnixMilli()
		commitWant(t, s, "spawn C", deedsOf(t, m, ops(spawnOp(c), setOp(c, cidOne, val(2, 0, 1)))),
			[]ecd.Outcome{ecd.Committed}, 2)
		t3 := time.Now().UnixMilli()

		var timed []logged
		var ms []int64
		if err := logTime(s, 0, func(seq uint64, at int64, d ecd.Deed) error {
			timed = append(timed, logged{seq: seq, deed: copyDeeds([]ecd.Deed{d})[0]})
			ms = append(ms, at)
			return nil
		}); err != nil {
			t.Fatalf("Log(0): %v", err)
		}
		sameLog(t, "Log(0) with times against Log(0)", timed, readLog(t, s, 0))
		if len(ms) != 3 || ms[0] < t0 || ms[0] > t1 || ms[1] != ms[0] || ms[2] < t2 || ms[2] > t3 {
			t.Errorf("Log(0) times %v; want two equal times in [%d, %d] and one in [%d, %d]", ms, t0, t1, t2, t3)
		}
		if len(ms) == 3 && ms[2] == ms[0] {
			t.Errorf("Log(0): the commits 20 ms apart carry one time, %d", ms[0])
		}
		n := 0
		if err := logTime(s, 1, func(seq uint64, _ int64, _ ecd.Deed) error {
			n++
			if seq != 2 {
				t.Errorf("Log(1) yields seq %d; want 2 only", seq)
			}
			return nil
		}); err != nil || n != 1 {
			t.Errorf("Log(1): %d deeds, %v; want 1", n, err)
		}
	})

	t.Run("V26-12", func(t *testing.T) {
		// A deed whose stored commit time is 0, as a store written by another program may hold, is yielded with ms 0,
		// unknown. Violating case: the deed of the next seq, whose time Commit stored, is yielded with that time.
		path, s := newStore(t)
		m := &countMinter{}
		a, b := m.must(t, kindAll.Kind), m.must(t, kindAll.Kind)
		commitWant(t, s, "spawn A", deedsOf(t, m, ops(spawnOp(a))), []ecd.Outcome{ecd.Committed}, 1)
		t0 := time.Now().UnixMilli()
		commitWant(t, s, "spawn B", deedsOf(t, m, ops(spawnOp(b))), []ecd.Outcome{ecd.Committed}, 2)
		if _, err := rawDB(t, path).Exec("UPDATE deed SET at = 0 WHERE seq = 1"); err != nil {
			t.Fatalf("storing a time of 0: %v", err)
		}
		var ms []int64
		if err := logTime(s, 0, func(_ uint64, at int64, _ ecd.Deed) error {
			ms = append(ms, at)
			return nil
		}); err != nil {
			t.Fatalf("Log(0): %v", err)
		}
		if len(ms) != 2 || ms[0] != 0 || ms[1] < t0 {
			t.Errorf("Log(0) times %v; want [0 t] with t at least %d", ms, t0)
		}
	})
}

// TestOpen holds what Open refuses now that no migration is kept.
func TestOpen(t *testing.T) {
	t.Run("V26-06", func(t *testing.T) {
		// Open of a store of user version 1, whose deed table has no trace id and span id, answers an error that
		// matches ErrSchema and leaves the file at user version 1, and OpenReader refuses it too. Violating case: a
		// store that Create made opens.
		dir := t.TempDir()
		p := filepath.Join(dir, "v1.db")
		makeFile(t, p, true, schemaV1, "PRAGMA user_version = 1")
		if s, err := sqlite.Open(bg, p); !errors.Is(err, sqlite.ErrSchema) {
			if err == nil {
				s.Close()
			}
			t.Errorf("Open of a store of user version 1: %v; want an error that matches ErrSchema", err)
		}
		if r, err := sqlite.OpenReader(bg, p); !errors.Is(err, sqlite.ErrSchema) {
			if err == nil {
				r.Close()
			}
			t.Errorf("OpenReader of a store of user version 1: %v; want an error that matches ErrSchema", err)
		}
		var v int
		if err := rawDB(t, p).QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
			t.Errorf("user_version after the refused opens: %d, %v; want 1", v, err)
		}
		newStore(t)
	})
}
