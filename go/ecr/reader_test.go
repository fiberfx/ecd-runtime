package ecr_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The Store and the Reader of the facade both read through a view, which this declaration checks at compile time: the
// generated typed reads take the *ecr.View that their View gives.
var _ = []store.Viewer{(*ecr.Store)(nil), (*ecr.Reader)(nil)}

// TestOpenHeld holds criterion A1 of story 44 through the facade: while a Host holds its store, a second ecr.Open of
// the path answers an error that begins with "ecr: open: ", names the store and matches ErrHeld, and the first Host's
// next Flush commits; ErrHeld, ErrNested, ErrSeq, ErrReplay, ErrClosed, ErrBusy and ErrUnconfirmed are those of
// package store and Reader is that of package sqlite. Violating case: after the first Host's Close, the second Open
// opens the store at the first Host's seq.
func TestOpenHeld(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want error
	}{{"ErrHeld", ecr.ErrHeld, store.ErrHeld}, {"ErrNested", ecr.ErrNested, store.ErrNested},
		{"ErrSeq", ecr.ErrSeq, store.ErrSeq}, {"ErrReplay", ecr.ErrReplay, store.ErrReplay},
		{"ErrClosed", ecr.ErrClosed, store.ErrClosed}, {"ErrBusy", ecr.ErrBusy, store.ErrBusy},
		{"ErrUnconfirmed", ecr.ErrUnconfirmed, store.ErrUnconfirmed}} {
		if c.got != c.want || !errors.Is(fmt.Errorf("wrapped: %w", c.want), c.got) {
			t.Errorf("ecr.%s is %v; want the error of package store", c.name, c.got)
		}
	}
	if reflect.TypeFor[ecr.Reader]() != reflect.TypeFor[sqlite.Reader]() {
		t.Errorf("ecr.Reader is not sqlite.Reader")
	}

	o := options(t)
	h := mustOpen(t, o)
	buf, err := h.Register(0, "signup")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	buf.Set(buf.Spawn(kindAll), cidOne, []byte("ada-lace"))
	flushOK(t, h)

	second := o
	second.Create, second.Minter = false, &countMinter{calls: 1000}
	s2, err := ecr.OpenStore(bg, second.Path)
	if err == nil {
		s2.Close()
	}
	if !errors.Is(err, ecr.ErrHeld) || !strings.Contains(fmt.Sprint(err), o.Path) {
		t.Fatalf("a second OpenStore of a held store: %v; want an error that names %s and matches ErrHeld", err, o.Path)
	}
	buf.Set(buf.Spawn(kindAll), cidOne, []byte("bob-lace"))
	if res := flushOK(t, h); res.Seq != 2 {
		t.Errorf("the first Host's Flush after the refusal: seq %d; want 2", res.Seq)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	h2 := mustOpen(t, second)
	if at := h2.Engine().At(); at != 2 {
		t.Errorf("the second Open after the first Host's Close: engine at %d; want 2", at)
	}
}

// TestOpenReader holds story 45 through the facade: ecr.OpenReader opens the store of a Host that holds it, and its
// Rows, Scan, Log (with the commit time) and Body in a view read what the Host flushed, at the Host's seq; the Host's
// next Flush commits and the reader's next view then reads the new seq. A missing path is an error and makes no file, and a file that is not an owner
// store matches ErrSchema. Violating case: the reader's Body of an entity before its flush answers no value.
func TestOpenReader(t *testing.T) {
	o := options(t)
	h := mustOpen(t, o)
	buf, err := h.Register(0, "signup")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	a := buf.Spawn(kindAll)
	buf.Set(a, cidOne, []byte("ada-lace"))
	res := flushOK(t, h)
	aid, _ := res.Spawned(a)

	r, err := ecr.OpenReader(bg, o.Path)
	if err != nil {
		t.Fatalf("OpenReader beside the Host: %v", err)
	}
	defer r.Close()
	err = r.View(bg, func(v *ecr.View) error {
		if b, ok, err := v.Body(aid, cidOne, nil); err != nil || !ok || v.Seq() != 1 || string(b) != "ada-lace" {
			t.Errorf("reader Body(A, 1): seq %d, %q, %v, %v; want 1, ada-lace, true", v.Seq(), b, ok, err)
		}
		rows := 0
		err := v.Scan(kindAll, cidOne, ecr.ID{}, func(s ecr.RowSource) error {
			var row ecr.Row
			for {
				ok, err := s.Next(&row)
				if err != nil || !ok {
					return err
				}
				rows++
				if v.Seq() != 1 || row.Entity != aid || !bytes.Equal(row.Value, []byte("ada-lace")) {
					t.Errorf("reader Scan: seq %d, row %v %q; want 1, A, ada-lace", v.Seq(), row.Entity, row.Value)
				}
			}
		})
		if err != nil || rows != 1 {
			t.Errorf("reader Scan(aaa, 1): %d rows, %v; want 1", rows, err)
		}
		if err := v.Rows(kindAll, []ecr.ID{aid}, func(s ecr.RowSource) error {
			if v.Seq() != 1 {
				t.Errorf("reader Rows(A): seq %d; want 1", v.Seq())
			}
			return nil
		}); err != nil {
			t.Errorf("reader Rows(A): %v", err)
		}
		return nil
	})
	if err != nil {
		t.Errorf("reader View beside the Host: %v", err)
	}

	b := buf.Spawn(kindAll)
	buf.Set(b, cidOne, []byte("bob-lace"))
	res = flushOK(t, h)
	bid, _ := res.Spawned(b)
	err = r.View(bg, func(v *ecr.View) error {
		var seqs []uint64
		var times []int64
		if err := v.Log(0, func(seq uint64, ms int64, d ecr.Deed) error {
			seqs, times = append(seqs, seq), append(times, ms)
			return nil
		}); err != nil || len(seqs) != 2 || seqs[1] != 2 || times[1] < startMs {
			t.Errorf("reader Log(0) after the Host's second Flush: seqs %v, times %v, %v; want 1 and 2", seqs, times,
				err)
		}
		n := 0
		if err := v.Log(1, func(uint64, int64, ecr.Deed) error { n++; return nil }); err != nil || n != 1 {
			t.Errorf("reader Log(1): %d deeds, %v; want 1", n, err)
		}
		if b, ok, err := v.Body(bid, cidOne, nil); err != nil || !ok || v.Seq() != 2 || string(b) != "bob-lace" {
			t.Errorf("reader Body(B, 1) after the Host's Flush: seq %d, %q, %v, %v; want 2, bob-lace, true", v.Seq(), b,
				ok, err)
		}
		return nil
	})
	if err != nil {
		t.Errorf("reader View after the Host's Flush: %v", err)
	}

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	if r, err := ecr.OpenReader(bg, missing); err == nil {
		r.Close()
		t.Errorf("OpenReader of a missing path: no error")
	}
	absent(t, missing)
	empty := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if r, err := ecr.OpenReader(bg, empty); !errors.Is(err, ecr.ErrSchema) {
		if err == nil {
			r.Close()
		}
		t.Errorf("OpenReader of an empty file: %v; want ErrSchema", err)
	}
}
