package rt

import (
	"context"
	"errors"
	"fmt"
	"slices"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// The sentinels of the package. Every error of New and Register matches ErrConfig; a flush refused for a record's
// Ref matches ErrRef; Close of a Host answers ErrPending while a buffer holds a record, each of which Pending lists.
var (
	ErrConfig  = errors.New("rt: config refused")  // New and Register
	ErrRef     = errors.New("rt: ref refused")     // Flush: a record names no entity of its buffer
	ErrPending = errors.New("rt: records pending") // Close of a Host: a buffer holds a record that no flush has taken
)

// Committer is the owner store as the flush sees it.
type Committer interface {
	// Commit commits the deeds of one flush in one store transaction and writes one outcome per deed into out,
	// whose length equals the length of deeds. It returns the seq of the transaction, or 0 when it committed no
	// deed. It keeps neither deeds nor any Op.Value after it returns. Only a deed answered ecd.Committed reaches the
	// engine.
	//
	// ctx bounds the transaction. A ctx cancelled before the transaction commits answers an error that matches
	// ctx.Err(), commits nothing and answers every deed ecd.Unknown; once the transaction committed, Commit returns the
	// seq and nil whatever ctx says.
	Commit(ctx context.Context, deeds []ecd.Deed, out []ecd.Outcome) (seq uint64, err error)
}

// Config is what New needs: the catalog the engine was built from, the engine, the host's one Minter for its
// lease, the owner store behind Committer, and the kind of the deeds of the host's system. Every field is
// required.
type Config struct {
	Catalog   *ecd.Catalog // the catalog the engine was built from
	Engine    ecd.Engine
	Minter    ecd.Minter // the host's one Minter for its lease
	Committer Committer
	DeedKind  eid.Code // the kind of the host system's deeds
}

// Runtime holds the registered systems' buffers and flushes them into the engine through the store. It is used
// on the owner goroutine only.
type Runtime struct {
	engine    ecd.Engine
	minter    ecd.Minter
	committer Committer
	deedKind  eid.Code
	index     *index
	byName    map[string]*Buffer
	order     []string // the registered names in flush order: stage ascending, then registration order
	own       owner    // the owner check of a build with the tag ecrdebug
}

// New returns a Runtime over cfg. It refuses, with an error that matches ErrConfig and no Runtime, a nil Catalog,
// Engine, Minter or Committer, and a DeedKind that is not a kind. It reads no environment variable and builds no
// Minter.
func New(cfg Config) (*Runtime, error) {
	if cfg.Catalog == nil {
		return nil, fmt.Errorf("rt: config has no Catalog: %w", ErrConfig)
	}
	if cfg.Engine == nil {
		return nil, fmt.Errorf("rt: config has no Engine: %w", ErrConfig)
	}
	if cfg.Minter == nil {
		return nil, fmt.Errorf("rt: config has no Minter: %w", ErrConfig)
	}
	if cfg.Committer == nil {
		return nil, fmt.Errorf("rt: config has no Committer: %w", ErrConfig)
	}
	if !cfg.DeedKind.IsKind() {
		return nil, fmt.Errorf("rt: config DeedKind %v is not a kind: %w", cfg.DeedKind, ErrConfig)
	}
	return &Runtime{
		engine:    cfg.Engine,
		minter:    cfg.Minter,
		committer: cfg.Committer,
		deedKind:  cfg.DeedKind,
		index:     newIndex(cfg.Catalog),
		byName:    make(map[string]*Buffer),
	}, nil
}

// Register returns the buffer of a new system named name at stage stage. A stage is any int; stages flush in
// ascending order, and the systems of one stage flush in registration order. An empty name and a name registered
// before are refused with an error that matches ErrConfig. In a build with the tag ecrdebug, a call from a goroutine
// other than the owner, the goroutine of the first Flush, is refused with an error that matches ecd.ErrOwner; before
// the first Flush any goroutine may register.
func (r *Runtime) Register(stage int, name string) (*Buffer, error) {
	if err := r.own.check("Register"); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, fmt.Errorf("rt: system name is empty: %w", ErrConfig)
	}
	if _, ok := r.byName[name]; ok {
		return nil, fmt.Errorf("rt: system %q is registered: %w", name, ErrConfig)
	}
	b := &Buffer{name: name, stage: stage}
	r.byName[name] = b
	// A stable insert: the new name follows every name of a stage at or below its own.
	i := len(r.order)
	for i > 0 && r.byName[r.order[i-1]].stage > stage {
		i--
	}
	r.order = slices.Insert(r.order, i, name)
	return b, nil
}

// Held is one buffer that holds records that no flush has taken, as Pending lists it: the name of its system and
// its number of records.
type Held struct {
	System  string // the name of the buffer's system
	Records int    // the number of the buffer's records, at least 1
}

// Pending returns each buffer that holds a record that no flush has taken, in flush order, with the name of its system
// and its number of records, and nil when no buffer holds one; a buffer with no record is not listed. A Flush that
// commits or drops the records, or a Discard of each such buffer, takes them; a Flush refused by its context keeps
// them. Close of a Host answers an error that matches ErrPending and names each of them, and closes nothing until then.
func (r *Runtime) Pending() []Held {
	var held []Held
	for _, name := range r.order {
		if n := r.byName[name].Len(); n > 0 {
			held = append(held, Held{System: name, Records: n})
		}
	}
	return held
}
