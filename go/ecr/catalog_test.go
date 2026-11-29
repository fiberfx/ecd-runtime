package ecr_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
	"github.com/fiberfx/ecd-runtime/go/store"
	"github.com/fiberfx/ecd-runtime/go/store/mem"
)

// cidFour is the component that changedCatalog adds.
const cidFour ecr.CID = 4

// changedCatalog is hostCatalog with each change of its components that Open refuses: component 1 "one" resized from
// 8 to 16 bytes, component 2 "two" an Edge instead of a Component, the tag 3 "mark" dropped and a component 4 "four"
// added. Its kinds are those of hostCatalog, and it has no query.
func changedCatalog() *ecr.Catalog {
	cat := hostCatalog()
	cat.Components = []ecr.ComponentDef{
		{CID: cidOne, Name: "one", Form: ecr.Component, Size: 16},
		{CID: cidTwo, Name: "two", Form: ecr.Edge, Size: 8},
		{CID: cidFour, Name: "four", Form: ecr.Component, Size: 8},
	}
	cat.Queries = nil
	return cat
}

// changes are the phrases that the refusal of changedCatalog over a store of hostCatalog names, one for each changed
// component, in CID order.
var changes = []string{
	`component 1 "one" resized 8 to 16`,
	`component 2 "two" reformed component to edge`,
	`component 3 "mark" dropped`,
	`component 4 "four" added`,
}

// residencyCatalog is hostCatalog with the residencies of its kinds aaa and bbb exchanged: aaa is Touched and bbb All.
func residencyCatalog() *ecr.Catalog {
	cat := hostCatalog()
	cat.Kinds[0].Residency = ecr.Touched
	cat.Kinds[1].Residency = ecr.All
	return cat
}

// countingEngine returns an Engine func that builds Jacquard and counts its calls in *n.
func countingEngine(n *int) func(*ecr.Catalog) (ecr.Engine, error) {
	return func(c *ecr.Catalog) (ecr.Engine, error) {
		*n++
		return jacquard.New(c)
	}
}

// refusedCatalog opens a Host over s, a store of hostCatalog, with changedCatalog, and fails the test unless Open
// answers no Host and an error that is wrapped with "ecr: open: ", matches ErrCatalog, is a *CatalogError of one
// Difference for each change and names each changed component, and unless the Engine func was never called.
func refusedCatalog(t *testing.T, s store.Store) {
	t.Helper()
	built := 0
	h, err := ecr.Open(bg, ecr.Options{Store: s, Catalog: changedCatalog(), Minter: &countMinter{}, DeedKind: deedKind,
		Engine: countingEngine(&built)})
	if err == nil {
		h.Close()
		t.Fatal("Open with a changed catalog: a Host and no error; want an error that matches ErrCatalog")
	}
	if h != nil {
		t.Errorf("Open with a changed catalog answered a Host with its error %v; want none", err)
	}
	if !errors.Is(err, ecr.ErrCatalog) {
		t.Errorf("Open with a changed catalog: %v; want an error that matches ErrCatalog", err)
	}
	var ce *ecr.CatalogError
	if !errors.As(err, &ce) {
		t.Errorf("Open with a changed catalog: %v; want a *CatalogError", err)
	} else if len(ce.Diffs) != len(changes) {
		t.Errorf("the CatalogError holds %d differences, %v; want %d, one for each change", len(ce.Diffs), ce.Diffs,
			len(changes))
	}
	if !strings.HasPrefix(err.Error(), "ecr: open: ") {
		t.Errorf("the refusal %q is not wrapped with \"ecr: open: \"", err)
	}
	for _, c := range changes {
		if !strings.Contains(err.Error(), c) {
			t.Errorf("the refusal %q does not name the change %q", err, c)
		}
	}
	if built != 0 {
		t.Errorf("Open with a changed catalog called the Engine func %d times; want none: it compares first", built)
	}
}

// usable opens a Host over s with hostCatalog, the catalog that s was made for, and fails the test unless Open admits
// it, builds one engine, and a flush of one spawn commits into s and reaches the engine: the Open that refused a
// changed catalog left the store open and unchanged. The Host, and with it s, is closed when usable returns.
func usable(t *testing.T, s store.Store, m ecr.Minter) {
	t.Helper()
	built := 0
	h, err := ecr.Open(bg, ecr.Options{Store: s, Catalog: hostCatalog(), Minter: m, DeedKind: deedKind,
		Engine: countingEngine(&built)})
	if err != nil {
		t.Fatalf("Open with the store's own catalog after the refusal: %v; want the store admitted", err)
	}
	defer h.Close()
	if built != 1 {
		t.Errorf("Open with the store's own catalog called the Engine func %d times; want 1", built)
	}
	b, err := h.Register(0, "after")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	r := b.Spawn(kindAll)
	b.Set(r, cidOne, value(cidOne, 1))
	id, err := flushOK(t, h).Spawned(r)
	if err != nil {
		t.Fatalf("Spawned: %v", err)
	}
	if v, err := h.Engine().Get(id, cidOne, nil); err != nil || !bytes.Equal(v, value(cidOne, 1)) {
		t.Errorf("Engine().Get of the entity flushed after the refusal: %x, %v; want %x", v, err, value(cidOne, 1))
	}
}

// TestOpenCatalog holds rows R28-11 to R28-13 of rung 28: Open compares the catalog of Options with the record of the
// catalog that the store was created with, after its option checks and before it builds the engine, whatever the
// store.
//
//   - R28-11 (violating case): a SQLite store created with hostCatalog, reopened with OpenStore, so that the record is
//     read from the file, and opened with a catalog that adds, drops, resizes and changes the form of components: Open
//     answers an error that matches ErrCatalog and names each changed component, the Engine func is never called, and
//     the store stays open and usable: an Open with its own catalog then commits into it.
//   - R28-12 (good case): an equal catalog is admitted, and so is one that changes only a kind's Budget or only the
//     kinds' Residency; each Open builds one engine.
//   - R28-13 (violating case): the same refusal on a store of package mem, mem.New(hostCatalog()), opened with the
//     changed catalog: the comparison is of the store's record, whatever the store. The store stays usable.
func TestOpenCatalog(t *testing.T) {
	t.Run("R28-11", func(t *testing.T) {
		o := hostOptions(t, hostCatalog())
		h := mustOpen(t, o)
		b, err := h.Register(0, "before")
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		b.Set(b.Spawn(kindAll), cidOne, value(cidOne, 0))
		flushOK(t, h)
		if err := h.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		o.Create = false
		so := withStore(t, o)
		refusedCatalog(t, so.Store)
		usable(t, so.Store, &countMinter{calls: 1000})
	})

	t.Run("R28-12", func(t *testing.T) {
		o := hostOptions(t, hostCatalog())
		h := mustOpen(t, o)
		b, err := h.Register(0, "before")
		if err != nil {
			t.Fatalf("Register: %v", err)
		}
		b.Set(b.Spawn(kindAll), cidOne, value(cidOne, 0))
		flushOK(t, h)
		if err := h.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		o.Create = false
		for _, c := range []struct {
			name string
			cat  *ecr.Catalog
		}{
			{"equal", hostCatalog()},
			{"budget", budgetCatalog(kindAll, 64)},
			{"residency", residencyCatalog()},
		} {
			built := 0
			o.Catalog = c.cat
			o.Engine = countingEngine(&built)
			so := withStore(t, o)
			h, err := ecr.Open(bg, so)
			if err != nil {
				t.Errorf("Open with the %s catalog: %v; want it admitted", c.name, err)
				release(t, so)
				continue
			}
			if built != 1 {
				t.Errorf("Open with the %s catalog called the Engine func %d times; want 1", c.name, built)
			}
			if err := h.Close(); err != nil {
				t.Fatalf("Close of the Host of the %s catalog: %v", c.name, err)
			}
		}
	})

	t.Run("R28-13", func(t *testing.T) {
		s := mem.New(hostCatalog())
		t.Cleanup(func() { s.Close() })
		refusedCatalog(t, s)
		usable(t, s, &countMinter{})
	})
}
