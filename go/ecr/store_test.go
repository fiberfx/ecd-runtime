package ecr_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
)

// tempStore makes an owner store of the tests' catalog with CreateStore in a new temporary directory and returns it
// with its path. The store is closed when the test ends; a second Close of a store answers nil.
func tempStore(t *testing.T) (*ecr.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "owner.db")
	s, err := ecr.CreateStore(bg, path, catalog())
	if err != nil {
		t.Fatalf("CreateStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

// optionsOver returns the Options of the tests' catalog over the store s, with the Minter m and the default engine.
func optionsOver(s store.Store, m ecr.Minter) ecr.Options {
	return ecr.Options{Store: s, Catalog: catalog(), Minter: m, DeedKind: deedKind}
}

// viewErr returns the error of an empty View of s: nil while s is open, one that matches ErrClosed after its Close.
func viewErr(s store.Viewer) error {
	return s.View(bg, func(*ecr.View) error { return nil })
}

// hostStores are the stores that TestHostStores runs each body on: the store of package mem, of class D0, and SQLite's,
// from CreateStore in a temporary directory. Each is closed when the test ends.
var hostStores = []struct {
	name string
	open func(t *testing.T) store.Store
}{
	{"mem", func(t *testing.T) store.Store {
		s := mem.New(catalog())
		t.Cleanup(func() { s.Close() })
		return s
	}},
	{"sqlite", func(t *testing.T) store.Store {
		s, _ := tempStore(t)
		return s
	}},
}

// commitBefore commits into s, before any Open, one deed minted by m that spawns an entity of the All kind aaa and sets
// its component 1 to "before..", and returns the entity's eid.
func commitBefore(t *testing.T, s store.Store, m *countMinter) ecr.ID {
	t.Helper()
	x, err := m.Mint(kindAll.Kind)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	d, err := m.Mint(deedKind)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	deed := ecr.Deed{ID: d, Ops: []ecr.Op{
		{Code: ecr.OpSpawn, Entity: x},
		{Code: ecr.OpSet, Entity: x, CID: cidOne, Value: []byte("before..")},
	}}
	out := make([]ecr.Outcome, 1)
	seq, err := s.Commit(bg, []ecr.Deed{deed}, out)
	if err != nil || seq != 1 || out[0] != ecr.Committed {
		t.Fatalf("Commit before Open: seq %d, %v, %v; want seq 1, Committed and no error", seq, out[0], err)
	}
	return x
}

// failEngine is Jacquard whose Hydrate answers errHydrate, an error that is neither ErrBudget nor ErrCold, so that it
// fails Open in its hydration step.
type failEngine struct{ ecr.Engine }

var errHydrate = errors.New("the engine refuses to hydrate")

func (failEngine) Hydrate(ecr.Kind, uint64, ecr.RowSource) error { return errHydrate }

// buildFail is an Engine func that builds a failEngine.
func buildFail(c *ecr.Catalog) (ecr.Engine, error) {
	e, err := jacquard.New(c)
	if err != nil {
		return nil, err
	}
	return failEngine{e}, nil
}

// TestHostStores holds rows H29-01 to H29-04 of rung 29: Open takes any store of package store in Options.Store,
// opened and owned by the caller, and the Host owns it only once Open returns it.
//
//   - H29-01 (good case): one host body runs on the mem store and on SQLite's from CreateStore. A deed committed into
//     the store before Open is in the engine after it, so Open hydrates from Options.Store; a flush through a buffer
//     commits into that store; the store's view and the engine answer both entities; and both stores answer the same.
//   - H29-02 (violating case): a nil Options.Store is refused with an error that matches ErrConfig before an engine is
//     built.
//   - H29-03 (violating case): an Open refused before its engine is built and one that fails while it hydrates each
//     return no Host and leave the store open, so a View answers; the test closes it.
//   - H29-04: Host.Close closes the store, so a later View of it answers an error that matches ErrClosed.
func TestHostStores(t *testing.T) {
	t.Run("H29-01", func(t *testing.T) {
		got := map[string]string{}
		for _, hs := range hostStores {
			t.Run(hs.name, func(t *testing.T) {
				got[hs.name] = hostBody(t, hs.open(t))
			})
		}
		if len(got) == len(hostStores) && got["mem"] != got["sqlite"] {
			t.Errorf("the stores answer differently:\nmem:    %s\nsqlite: %s", got["mem"], got["sqlite"])
		}
	})
	t.Run("H29-02", func(t *testing.T) {
		var p ctxProbe
		o := ecr.Options{Catalog: catalog(), Minter: &countMinter{}, DeedKind: deedKind, Engine: p.build}
		h, err := ecr.Open(bg, o)
		if !errors.Is(err, ecr.ErrConfig) || h != nil {
			t.Fatalf("Open with no Store: %v, %v; want no Host and an error that matches ErrConfig", h, err)
		}
		if !strings.Contains(err.Error(), "Store") {
			t.Errorf("Open with no Store: %q does not name Store", err)
		}
		if p.builds != 0 {
			t.Errorf("Open with no Store built %d engines; want 0: the refusal comes first", p.builds)
		}
	})
	t.Run("H29-03", func(t *testing.T) {
		for _, hs := range hostStores {
			t.Run(hs.name, func(t *testing.T) {
				s := hs.open(t)
				commitBefore(t, s, &countMinter{})
				o := optionsOver(s, &countMinter{calls: 2})
				o.DeedKind = 0
				if h, err := ecr.Open(bg, o); !errors.Is(err, ecr.ErrConfig) || h != nil {
					t.Fatalf("Open with DeedKind 0: %v, %v; want no Host and an error that matches ErrConfig", h, err)
				}
				if err := viewErr(s); err != nil {
					t.Errorf("View after the refused Open: %v; want the store still open", err)
				}
				o = optionsOver(s, &countMinter{calls: 2})
				o.Engine = buildFail
				if h, err := ecr.Open(bg, o); !errors.Is(err, errHydrate) || h != nil {
					t.Fatalf("Open whose engine refuses to hydrate: %v, %v; want no Host and errHydrate", h, err)
				}
				if err := viewErr(s); err != nil {
					t.Errorf("View after the Open that failed in its hydration: %v; want the store still open", err)
				}
				if err := s.Close(); err != nil {
					t.Errorf("the caller's Close of the store: %v", err)
				}
			})
		}
	})
	t.Run("H29-04", func(t *testing.T) {
		for _, hs := range hostStores {
			t.Run(hs.name, func(t *testing.T) {
				s := hs.open(t)
				h, err := ecr.Open(bg, optionsOver(s, &countMinter{}))
				if err != nil {
					t.Fatalf("Open: %v", err)
				}
				if err := viewErr(h.Store()); err != nil {
					t.Fatalf("View of the open Host's store: %v", err)
				}
				if err := h.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
				if err := viewErr(s); !errors.Is(err, ecr.ErrClosed) {
					t.Errorf("View after Host.Close: %v; want an error that matches ErrClosed", err)
				}
			})
		}
	})
}

// hostBody is the host of H29-01 on the store s: it commits a deed before Open, opens a Host over s, spawns and sets
// one entity through a buffer, flushes, reads both entities through h.Store().View and h.Engine(), closes the Host and
// returns what it read, which is the same on every store.
func hostBody(t *testing.T, s store.Store) string {
	t.Helper()
	m := &countMinter{}
	x := commitBefore(t, s, m)
	h, err := ecr.Open(bg, optionsOver(s, m))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if c := h.Cold(); c != nil {
		t.Errorf("Cold: %v; want nil, as every All kind is Warm", c)
	}
	if v, err := h.Engine().Get(x, cidOne, nil); err != nil || string(v) != "before.." {
		t.Errorf("Engine().Get of the entity committed before Open: %q, %v; want \"before..\", hydrated from the store",
			v, err)
	}
	b, err := h.Register(0, "a")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	y := b.Spawn(kindAll)
	b.Set(y, cidOne, []byte("after..."))
	res := flushOK(t, h)
	yid, err := res.Spawned(y)
	if err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	var seq uint64
	stored := map[ecr.ID]string{}
	err = h.Store().View(bg, func(v *ecr.View) error {
		seq = v.Seq()
		return v.Rows(kindAll, []ecr.ID{x, yid}, func(src ecr.RowSource) error {
			for {
				var r ecr.Row
				ok, err := src.Next(&r)
				if err != nil || !ok {
					return err
				}
				stored[r.Entity] = string(r.Value)
			}
		})
	})
	if err != nil {
		t.Fatalf("Store().View: %v", err)
	}
	if seq != 2 || stored[x] != "before.." || stored[yid] != "after..." {
		t.Errorf("Store().View at seq %d: %v; want seq 2, x \"before..\" and y \"after...\"", seq, stored)
	}
	engine := map[ecr.ID]string{}
	for _, id := range []ecr.ID{x, yid} {
		v, err := h.Engine().Get(id, cidOne, nil)
		if err != nil {
			t.Errorf("Engine().Get(%v): %v", id, err)
		}
		engine[id] = string(v)
	}
	if engine[x] != stored[x] || engine[yid] != stored[yid] {
		t.Errorf("the engine answers %v; want the store's %v", engine, stored)
	}
	if err := h.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	return fmt.Sprintf("seq %d, %v %q, %v %q", seq, x, stored[x], yid, stored[yid])
}
