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
)

// typedSource is the method set that the generated typed reads take (rung 24, car T); the Store and the Reader of the
// facade both have it, which this declaration checks at compile time.
type typedSource interface {
	Rows(k ecr.Kind, ids []ecr.ID, f func(at uint64, src ecr.RowSource) error) error
	Scan(k ecr.Kind, c ecr.CID, after ecr.ID, f func(at uint64, src ecr.RowSource) error) error
	Body(id ecr.ID, c ecr.CID, dst []byte) (at uint64, b []byte, ok bool, err error)
}

var _ = []typedSource{(*ecr.Store)(nil), (*ecr.Reader)(nil)}

// TestOpenHeld holds criterion A1 of story 44 through the facade: while a Host holds its store, a second ecr.Open of
// the path answers an error that begins with "ecr: open: ", names the store and matches ErrHeld, and the first Host's
// next Flush commits; ErrHeld, ErrNested, ErrSeq and Reader are those of package sqlite. Violating case: after the
// first Host's Close, the second Open opens the store at the first Host's seq.
func TestOpenHeld(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want error
	}{{"ErrHeld", ecr.ErrHeld, sqlite.ErrHeld}, {"ErrNested", ecr.ErrNested, sqlite.ErrNested},
		{"ErrSeq", ecr.ErrSeq, sqlite.ErrSeq}} {
		if c.got != c.want || !errors.Is(fmt.Errorf("wrapped: %w", c.want), c.got) {
			t.Errorf("ecr.%s is %v; want the error of package sqlite", c.name, c.got)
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
	h2, err := ecr.Open(second)
	if err == nil {
		h2.Close()
	}
	if !errors.Is(err, ecr.ErrHeld) || !strings.HasPrefix(fmt.Sprint(err), "ecr: open: ") ||
		!strings.Contains(fmt.Sprint(err), o.Path) {
		t.Fatalf("a second Open of a held store: %v; want an error that begins with \"ecr: open: \", names %s and "+
			"matches ErrHeld", err, o.Path)
	}
	buf.Set(buf.Spawn(kindAll), cidOne, []byte("bob-lace"))
	if res := flushOK(t, h); res.Seq != 2 {
		t.Errorf("the first Host's Flush after the refusal: seq %d; want 2", res.Seq)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	h2 = mustOpen(t, second)
	if at := h2.Engine.At(); at != 2 {
		t.Errorf("the second Open after the first Host's Close: engine at %d; want 2", at)
	}
}

// TestOpenReader holds story 45 through the facade: ecr.OpenReader opens the store of a Host that holds it, and its
// Rows, Scan, Log, LogTime and Body read what the Host flushed, at the Host's seq; the Host's next Flush commits and
// the reader then reads the new seq. A missing path is an error and makes no file, and a file that is not an owner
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

	r, err := ecr.OpenReader(o.Path)
	if err != nil {
		t.Fatalf("OpenReader beside the Host: %v", err)
	}
	defer r.Close()
	var src typedSource = r
	if at, v, ok, err := src.Body(aid, cidOne, nil); err != nil || !ok || at != 1 || string(v) != "ada-lace" {
		t.Errorf("reader Body(A, 1): seq %d, %q, %v, %v; want 1, ada-lace, true", at, v, ok, err)
	}
	rows := 0
	err = src.Scan(kindAll, cidOne, ecr.ID{}, func(at uint64, s ecr.RowSource) error {
		var row ecr.Row
		for {
			ok, err := s.Next(&row)
			if err != nil || !ok {
				return err
			}
			rows++
			if at != 1 || row.Entity != aid || !bytes.Equal(row.Value, []byte("ada-lace")) {
				t.Errorf("reader Scan: seq %d, row %v %q; want 1, A, ada-lace", at, row.Entity, row.Value)
			}
		}
	})
	if err != nil || rows != 1 {
		t.Errorf("reader Scan(aaa, 1): %d rows, %v; want 1", rows, err)
	}
	if err := src.Rows(kindAll, []ecr.ID{aid}, func(at uint64, s ecr.RowSource) error {
		if at != 1 {
			t.Errorf("reader Rows(A): seq %d; want 1", at)
		}
		return nil
	}); err != nil {
		t.Errorf("reader Rows(A): %v", err)
	}

	b := buf.Spawn(kindAll)
	buf.Set(b, cidOne, []byte("bob-lace"))
	res = flushOK(t, h)
	bid, _ := res.Spawned(b)
	var seqs []uint64
	var times []int64
	if err := r.LogTime(0, func(seq uint64, ms int64, d ecr.Deed) error {
		seqs, times = append(seqs, seq), append(times, ms)
		return nil
	}); err != nil || len(seqs) != 2 || seqs[1] != 2 || times[1] < startMs {
		t.Errorf("reader LogTime(0) after the Host's second Flush: seqs %v, times %v, %v; want 1 and 2", seqs, times, err)
	}
	n := 0
	if err := r.Log(1, func(uint64, ecr.Deed) error { n++; return nil }); err != nil || n != 1 {
		t.Errorf("reader Log(1): %d deeds, %v; want 1", n, err)
	}
	if at, v, ok, err := r.Body(bid, cidOne, nil); err != nil || !ok || at != 2 || string(v) != "bob-lace" {
		t.Errorf("reader Body(B, 1) after the Host's Flush: seq %d, %q, %v, %v; want 2, bob-lace, true", at, v, ok, err)
	}

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	if r, err := ecr.OpenReader(missing); err == nil {
		r.Close()
		t.Errorf("OpenReader of a missing path: no error")
	}
	absent(t, missing)
	empty := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if r, err := ecr.OpenReader(empty); !errors.Is(err, ecr.ErrSchema) {
		if err == nil {
			r.Close()
		}
		t.Errorf("OpenReader of an empty file: %v; want ErrSchema", err)
	}
}
