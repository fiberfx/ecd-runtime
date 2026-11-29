package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

var bg = context.Background()

// journalMode reads the journal mode of the SQLite file at path through a read-only connection.
func journalMode(t *testing.T, path string) string {
	t.Helper()
	db, err := openFile(path, "ro")
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRowContext(bg, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	return mode
}

// sha reads the file's sha256, which must succeed.
func sha(t *testing.T, path string) string {
	t.Helper()
	h, err := fileSHA256(path)
	if err != nil {
		t.Fatalf("sha256 of %s: %v", path, err)
	}
	return h
}

// TestJournalChange holds decision 3's turn: before the journal change ECR's OpenReader reads the store at the seq
// the manifest then names; after it the file's journal mode is delete, and ECR's Open refuses the file with ErrSchema
// and leaves it as it was.
func TestJournalChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), storeFile)
	if _, err := write(bg, path); err != nil {
		t.Fatalf("write: %v", err)
	}
	if mode := journalMode(t, path); mode != "wal" {
		t.Fatalf("journal_mode before the change: %q, want wal", mode)
	}
	before, err := readBack(bg, path)
	if err != nil {
		t.Fatalf("OpenReader before the change: %v", err)
	}
	if err := deleteJournal(bg, path); err != nil {
		t.Fatalf("deleteJournal: %v", err)
	}
	m, err := manifest(bg, path)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if before.seq != m.Seq || before.deeds != m.Deeds {
		t.Fatalf("OpenReader read seq %d and %d deeds; the manifest names %d and %d", before.seq, before.deeds,
			m.Seq, m.Deeds)
	}
	if m.Seq != 12 || m.Deeds != 34 || m.Live != 22 || m.Gone != 2 ||
		!slices.Equal(m.Components, []string{"one", "two", "mark"}) {
		t.Fatalf("manifest %+v: want seq 12, 34 deeds, 22 live, 2 gone, components one, two, mark", m)
	}

	if mode := journalMode(t, path); mode != "delete" {
		t.Fatalf("journal_mode after the change: %q, want delete", mode)
	}
	s, err := sqlite.Open(bg, path)
	if err == nil {
		s.Close()
		t.Fatal("sqlite.Open opened the copy as an owner")
	}
	if !errors.Is(err, sqlite.ErrSchema) {
		t.Fatalf("sqlite.Open: %v, want an error that matches sqlite.ErrSchema", err)
	}
	if got := sha(t, path); got != m.SHA256 {
		t.Fatalf("the file's sha256 is %s after Open's refusal; the manifest names %s", got, m.SHA256)
	}
}

// TestRun holds the command's output: dir holds store.db and store.manifest.json only, the manifest's sha256 is the
// file's, a second run differs only in what Create draws (store, lineage, so sha256), and a run over an existing
// store is refused with store.ErrExist.
func TestRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	m, err := run(bg, dir)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{storeFile, manifestFile}) {
		t.Fatalf("dir holds %v, want %s and %s", names, storeFile, manifestFile)
	}
	b, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk Manifest
	if err := json.Unmarshal(b, &onDisk); err != nil {
		t.Fatalf("the manifest file: %v", err)
	}
	if !reflect.DeepEqual(onDisk, m) {
		t.Fatalf("the manifest file %+v is not run's %+v", onDisk, m)
	}
	if got := sha(t, filepath.Join(dir, storeFile)); got != onDisk.SHA256 {
		t.Fatalf("store.db's sha256 is %s; the manifest names %s", got, onDisk.SHA256)
	}

	again, err := run(bg, filepath.Join(t.TempDir(), "again"))
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if again.Store == m.Store || again.Lineage == m.Lineage {
		t.Fatalf("two runs drew store %s and lineage %s alike", m.Store, m.Lineage)
	}
	again.Store, again.Lineage, again.SHA256 = m.Store, m.Lineage, m.SHA256
	if !reflect.DeepEqual(again, m) {
		t.Fatalf("the second run's manifest %+v differs from the first's %+v beyond store, lineage and sha256",
			again, m)
	}

	if _, err := run(bg, dir); !errors.Is(err, store.ErrExist) {
		t.Fatalf("a run over an existing store: %v, want an error that matches store.ErrExist", err)
	}
	if got := sha(t, filepath.Join(dir, storeFile)); got != onDisk.SHA256 {
		t.Fatalf("the refused run changed store.db: sha256 %s, was %s", got, onDisk.SHA256)
	}
}
