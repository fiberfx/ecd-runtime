package ecr_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
	"github.com/fiberfx/ecd-runtime/go/engine/jacquard"
)

// ctxProbe counts the engines that its build, an Engine func of Options, made and the Closes of those engines;
// onHydrate, when it is not nil, runs before each Hydrate of such an engine.
type ctxProbe struct {
	builds, closes int
	onHydrate      func()
}

// build builds Jacquard inside a ctxEngine of p.
func (p *ctxProbe) build(c *ecr.Catalog) (ecr.Engine, error) {
	e, err := jacquard.New(c)
	if err != nil {
		return nil, err
	}
	p.builds++
	return &ctxEngine{Engine: e, p: p}, nil
}

// ctxEngine is an engine whose Hydrate first runs the hook of its probe and whose Close the probe counts. Its other
// calls are those of the engine it holds.
type ctxEngine struct {
	ecr.Engine
	p *ctxProbe
}

func (e *ctxEngine) Hydrate(k ecr.Kind, at uint64, src ecr.RowSource) error {
	if e.p.onHydrate != nil {
		e.p.onHydrate()
	}
	return e.Engine.Hydrate(k, at, src)
}

func (e *ctxEngine) Close() error {
	e.p.closes++
	return e.Engine.Close()
}

// TestOpenContext holds row V26-11: the ctx of Open bounds the open, and an Open that a done ctx fails closes the
// engine it built and leaves the store, which the caller opened, open and the caller's (rung 29). Good case: after
// each refusal the store answers a View, and an Open with a live ctx then succeeds, over the same store or, once the
// caller has closed it, over the same path opened again. Violating cases: a ctx cancelled before Open is refused with
// an error that matches context.Canceled before the engine is built; a ctx cancelled while Open hydrates the All kind
// fails Open with an error that matches context.Canceled, and Open closes the engine it built.
func TestOpenContext(t *testing.T) {
	t.Run("V26-11", func(t *testing.T) {
		t.Run("cancelled before Open", func(t *testing.T) {
			s, _ := tempStore(t)
			o := optionsOver(s, &countMinter{})
			var p ctxProbe
			o.Engine = p.build
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			h, err := ecr.Open(ctx, o)
			if !errors.Is(err, context.Canceled) || h != nil {
				t.Fatalf("Open with a cancelled ctx: %v, %v; want no Host and an error that matches context.Canceled",
					h, err)
			}
			if p.builds != 0 {
				t.Errorf("Open with a cancelled ctx built %d engines; want 0: a done ctx is refused first", p.builds)
			}
			if err := viewErr(s); err != nil {
				t.Fatalf("View after the refused Open: %v; want the store still open, the caller's", err)
			}
			h, err = ecr.Open(context.Background(), o)
			if err != nil {
				t.Fatalf("Open of the same store with a live ctx after the refusal: %v", err)
			}
			if err := h.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		})
		t.Run("cancelled while Open hydrates", func(t *testing.T) {
			s, path := tempStore(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := ctxProbe{onHydrate: cancel} // the All kind aaa hydrates, then the next Store.Hydrate sees the cancel
			o := optionsOver(s, &countMinter{})
			o.Engine = p.build
			h, err := ecr.Open(ctx, o)
			if !errors.Is(err, context.Canceled) || h != nil {
				t.Fatalf("Open cancelled while it hydrates: %v, %v; want no Host and an error that matches "+
					"context.Canceled", h, err)
			}
			if p.builds != 1 || p.closes != 1 {
				t.Errorf("Open cancelled while it hydrates: %d engines built, %d Closes; want 1 and 1", p.builds,
					p.closes)
			}
			if err := viewErr(s); err != nil {
				t.Fatalf("View after the failed Open: %v; want the store still open, the caller's", err)
			}
			if err := s.Close(); err != nil {
				t.Fatalf("the caller's Close of the store: %v", err)
			}
			s, err = ecr.OpenStore(context.Background(), path)
			if err != nil {
				t.Fatalf("OpenStore after the caller's Close: %v; want the lock free", err)
			}
			t.Cleanup(func() { s.Close() })
			h, err = ecr.Open(context.Background(), optionsOver(s, &countMinter{}))
			if err != nil {
				t.Fatalf("Open with a live ctx after the refusal: %v", err)
			}
			if err := h.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		})
	})
}
