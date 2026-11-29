// Command fixture writes the ECR store copy that ecr-lake's door attaches read-only (decision 3 of ecr_lake.rung.1):
// OUT_DIR/store.db, an owner store made and committed through ECR's go/sqlite, closed, then switched to journal_mode
// DELETE through modernc.org/sqlite, and OUT_DIR/store.manifest.json, its facts read back from the file. It imports
// ECR and never DuckDB.
//
// Usage: go run . OUT_DIR
//
// Every run writes the same deeds at the same times. What differs between runs is what ECR's Create draws or stamps:
// the store id and the lineage, from crypto/rand, and the time of ecd_history's create row, from the clock; so the
// file's sha256 differs too.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"
)

// The entities and the deeds are of system app and kind ech, live in ecd-id's registry: "mx-echo app, and every
// entity it holds, told apart by components". Deeds and entities share the kind, as the beacon's do.
var (
	sysApp  = eid.MustCode("app")
	kindEch = eid.MustCode("ech")
)

// The catalog's components: one and two hold 8 bytes, mark is a tag.
const (
	cidOne  ecd.CID = 1
	cidTwo  ecd.CID = 2
	cidMark ecd.CID = 3
)

// The names of the copy and its manifest in OUT_DIR.
const (
	storeFile    = "store.db"
	manifestFile = "store.manifest.json"
)

// entities is the number of entities the history spawns.
const entities = 24

// base is the first of the six UTC hours in which the history commits.
var base = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

// catalog is the catalog of go/sqlite's tests, its components only: the store keeps no kind and no query.
func catalog() *ecd.Catalog {
	return &ecd.Catalog{Components: []ecd.ComponentDef{
		{CID: cidOne, Name: "one", Form: ecd.Component, Size: 8},
		{CID: cidTwo, Name: "two", Form: ecd.Component, Size: 8},
		{CID: cidMark, Name: "mark", Form: ecd.Tag},
	}}
}

// minter mints eids as go/sqlite's tests' countMinter does, of system app: writer 1, a time that starts at base and
// advances by 1 ms every 1,000 mints, and a count from 0 to 999 within each millisecond.
type minter struct{ calls int }

func (m *minter) Mint(kind eid.Code) (eid.ID, error) {
	ms := uint64(base.UnixMilli()) + uint64(m.calls/1000)
	n := uint32(m.calls % 1000)
	m.calls++
	return eid.FromParts(sysApp, kind, ms, 1, n)
}

// val is the 8-byte value of entity e in commit c.
func val(e, c int) []byte {
	b := make([]byte, 0, 8)
	b = binary.BigEndian.AppendUint16(b, uint16(e))
	b = binary.BigEndian.AppendUint16(b, uint16(c))
	return append(b, 0, 0, 0x5a, 0xa5)
}

// commit is one transaction of the history: its seq, its commit time in Unix milliseconds and the ops of its deeds,
// one list per deed.
type commit struct {
	seq uint64
	ms  int64
	ops [][]ecd.Op
}

// history is the twelve commits over the entities ids, two in each of six hours, at minutes 10 and 40 with a
// millisecond part. Commits 1 to 8 spawn three entities each, one deed per entity, with component one, component two
// on every even entity and the tag mark on every third; commits 9 and 10 set component one again on entities 0 to 5;
// commit 11 unsets component two on entities 2 and 4; commit 12 destroys entities 22 and 23. That is 34 deeds, 22
// entities live and 2 gone at seq 12.
func history(ids []eid.ID) []commit {
	cs := make([]commit, 12)
	for i := range cs {
		at := base.Add(time.Duration(i/2)*time.Hour + time.Duration(10+30*(i%2))*time.Minute)
		cs[i] = commit{seq: uint64(i + 1), ms: at.UnixMilli() + int64(100+i)}
	}
	for e, id := range ids {
		ops := []ecd.Op{
			{Code: ecd.OpSpawn, Entity: id},
			{Code: ecd.OpSet, Entity: id, CID: cidOne, Value: val(e, 0)},
		}
		if e%2 == 0 {
			ops = append(ops, ecd.Op{Code: ecd.OpSet, Entity: id, CID: cidTwo, Value: val(e, 0)})
		}
		if e%3 == 0 {
			ops = append(ops, ecd.Op{Code: ecd.OpSet, Entity: id, CID: cidMark})
		}
		cs[e/3].ops = append(cs[e/3].ops, ops)
	}
	for e := range 6 {
		c := 8 + e/3
		cs[c].ops = append(cs[c].ops, []ecd.Op{{Code: ecd.OpSet, Entity: ids[e], CID: cidOne, Value: val(e, c+1)}})
	}
	for _, e := range []int{2, 4} {
		cs[10].ops = append(cs[10].ops, []ecd.Op{{Code: ecd.OpUnset, Entity: ids[e], CID: cidTwo}})
	}
	for _, e := range []int{22, 23} {
		cs[11].ops = append(cs[11].ops, []ecd.Op{{Code: ecd.OpDestroy, Entity: ids[e]}})
	}
	return cs
}

// write creates the owner store at path with sqlite.Create, commits the history with CommitAt, each commit at its
// seq and time, and closes the store. It answers the store's identity, and an error when a commit answers another
// seq or a deed is not committed.
func write(ctx context.Context, path string) (store.Identity, error) {
	s, err := sqlite.Create(ctx, path, catalog())
	if err != nil {
		return store.Identity{}, err
	}
	id := s.Identity()
	if err := commitHistory(ctx, s); err != nil {
		return id, errors.Join(err, s.Close())
	}
	return id, s.Close()
}

// commitHistory mints the entities, then commits the history into s.
func commitHistory(ctx context.Context, s *sqlite.Store) error {
	m := &minter{}
	ids := make([]eid.ID, entities)
	for i := range ids {
		var err error
		if ids[i], err = m.Mint(kindEch); err != nil {
			return err
		}
	}
	for _, c := range history(ids) {
		deeds := make([]ecd.Deed, len(c.ops))
		for i, ops := range c.ops {
			did, err := m.Mint(kindEch)
			if err != nil {
				return err
			}
			deeds[i] = ecd.Deed{ID: did, Ord: uint32(i), Ops: ops}
		}
		out := make([]ecd.Outcome, len(deeds))
		seq, err := s.CommitAt(ctx, c.seq, c.ms, deeds, out)
		if err != nil {
			return err
		}
		if seq != c.seq {
			return fmt.Errorf("commit at seq %d answered seq %d", c.seq, seq)
		}
		for i, o := range out {
			if o != ecd.Committed {
				return fmt.Errorf("commit at seq %d: deed %d answered %v", c.seq, i, o)
			}
		}
	}
	return nil
}

// ecrFacts is what ECR's Reader reads of the closed store: its identity, its seq and the deeds of its log.
type ecrFacts struct {
	id    store.Identity
	seq   uint64
	deeds int64
}

// readBack reads the closed owner store at path through sqlite.OpenReader, which refuses any journal mode but WAL.
func readBack(ctx context.Context, path string) (ecrFacts, error) {
	var f ecrFacts
	r, err := sqlite.OpenReader(ctx, path)
	if err != nil {
		return f, err
	}
	defer r.Close()
	id, ok := r.Identity()
	if !ok {
		return f, errors.New("the reader answers no identity")
	}
	f.id = id
	err = r.View(ctx, func(v *ecd.View) error {
		f.seq = v.Seq()
		return v.Log(0, func(uint64, int64, ecd.Deed) error {
			f.deeds++
			return nil
		})
	})
	return f, err
}

// openFile opens a pool of one connection to the SQLite file at path in mode, rw or ro, through modernc.org/sqlite,
// with no pragma of ECR's.
func openFile(path, mode string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Path: filepath.ToSlash(abs)}
	db, err := sql.Open("sqlite", "file:"+u.EscapedPath()+"?mode="+mode)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// deleteJournal sets the journal mode of the closed store at path to DELETE, on one read-write connection that no
// other holds, which checkpoints the WAL into the file. It answers an error unless the mode reads back delete and
// neither a -wal nor a -shm file is left: a read-only open of the copy then needs neither.
func deleteJournal(ctx context.Context, path string) error {
	db, err := openFile(path, "rw")
	if err != nil {
		return err
	}
	var mode string
	err = db.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode)
	if err = errors.Join(err, db.Close()); err != nil {
		return err
	}
	if mode != "delete" {
		return fmt.Errorf("journal_mode reads %q after the change, not delete", mode)
	}
	for _, f := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Lstat(f); err == nil {
			return fmt.Errorf("%s is left after the journal change", f)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Manifest is store.manifest.json: the copy's facts, read back from the file. Store and Lineage are lower hex, as
// the door's views answer BLOB ids; Components are the component names in CID order.
type Manifest struct {
	Store      string   `json:"store"`
	Lineage    string   `json:"lineage"`
	Seq        uint64   `json:"seq"`
	Deeds      int64    `json:"deeds"`
	Live       int64    `json:"live"`
	Gone       int64    `json:"gone"`
	Components []string `json:"components"`
	SHA256     string   `json:"sha256"`
}

// The statements that read the copy's facts.
const (
	sqlStore = `SELECT lower(hex(store_id)), lower(hex(lineage)) FROM _store`
	sqlCount = `SELECT coalesce(max(seq), 0), count(*) FROM deed`
	sqlLive  = `SELECT count(*) FILTER (WHERE gone IS NULL), count(*) FILTER (WHERE gone IS NOT NULL) FROM entity`
	sqlNames = `SELECT name FROM ecd_component ORDER BY cid`
)

// manifest reads the copy at path in mode ro: its journal mode, which must be delete, its identity, seq, deeds, live
// and gone entities and component names, then the file's sha256.
func manifest(ctx context.Context, path string) (Manifest, error) {
	var m Manifest
	db, err := openFile(path, "ro")
	if err != nil {
		return m, err
	}
	err = readManifest(ctx, db, &m)
	if err = errors.Join(err, db.Close()); err != nil {
		return m, err
	}
	m.SHA256, err = fileSHA256(path)
	return m, err
}

// readManifest reads the facts of the copy through db into m.
func readManifest(ctx context.Context, db *sql.DB, m *Manifest) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode != "delete" {
		return fmt.Errorf("journal_mode %q, not delete", mode)
	}
	if err := db.QueryRowContext(ctx, sqlStore).Scan(&m.Store, &m.Lineage); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, sqlCount).Scan(&m.Seq, &m.Deeds); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, sqlLive).Scan(&m.Live, &m.Gone); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, sqlNames)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		m.Components = append(m.Components, name)
	}
	return rows.Err()
}

// fileSHA256 is the lower hex sha256 of the file at path.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// run writes the copy and its manifest into dir, which it makes when absent: the store, ECR's read-back, the journal
// change, the manifest read from the copy and checked against ECR's read-back, then the manifest file. Create's lock
// file, empty and held by no one once the store is closed, is removed, so dir holds the two files only. A store
// already at dir/store.db is refused, as Create refuses it.
func run(ctx context.Context, dir string) (Manifest, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Manifest{}, err
	}
	path := filepath.Join(dir, storeFile)
	id, err := write(ctx, path)
	if err != nil {
		return Manifest{}, err
	}
	ecr, err := readBack(ctx, path)
	if err != nil {
		return Manifest{}, err
	}
	if ecr.id != id {
		return Manifest{}, errors.New("the reader's identity is not the identity Create drew")
	}
	if err := deleteJournal(ctx, path); err != nil {
		return Manifest{}, err
	}
	if err := os.Remove(path + ".lock"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, err
	}
	m, err := manifest(ctx, path)
	if err != nil {
		return m, err
	}
	switch {
	case m.Store != hex.EncodeToString(id.StoreID[:]) || m.Lineage != hex.EncodeToString(id.Lineage[:]):
		return m, fmt.Errorf("the copy's identity %s/%s is not ECR's", m.Store, m.Lineage)
	case m.Seq != ecr.seq || m.Deeds != ecr.deeds:
		return m, fmt.Errorf("the copy's seq %d and %d deeds are not ECR's %d and %d", m.Seq, m.Deeds, ecr.seq,
			ecr.deeds)
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	return m, os.WriteFile(filepath.Join(dir, manifestFile), append(b, '\n'), 0o644)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: fixture OUT_DIR")
		os.Exit(2)
	}
	m, err := run(context.Background(), os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(1)
	}
	fmt.Printf("fixture: store %s seq %d deeds %d live %d gone %d sha256 %s\n", m.Store, m.Seq, m.Deeds, m.Live,
		m.Gone, m.SHA256)
}
