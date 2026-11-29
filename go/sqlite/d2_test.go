package sqlite_test

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fiberfx/ecd-runtime/go/ecd"
	"github.com/fiberfx/ecd-runtime/go/sqlite"
	"github.com/fiberfx/ecd-runtime/go/store"
)

// The D2 tests measure three targets of D2 (RUL-0439 item 6) that no other row measures: a kill of the owner process
// after N acknowledged commits loses none (D2a), a kill leaves no part of a seq (D2b), and a medium cut inside the last
// commit reloads whole seqs only (D2f). Power loss is not measured. Each of their transactions holds d2Per deeds.
const (
	d2Child  = "ECDRT_D2_CHILD" // the environment variable that makes TestD2Child a child process: "MODE PATH"
	d2Per    = 5                // the deeds of each transaction
	d2Acked  = 20               // the commits that the child of mode acks acknowledges before it waits to be killed
	d2Rounds = 3                // the kills of TestD2KillMidCommit, each of a new store
	d2Cut    = 10               // the commits of TestD2CutWAL
)

// d2Txn returns the deeds of transaction i of the D2 tests, minted by m in order: d2Per deeds, deed j spawning a new
// entity of kind aaa and setting its component 1 to val(i, j, 0). When body is not nil, deed 0 also sets the body 9 of
// its entity to body, which needs bodyCatalog.
func d2Txn(t testing.TB, m *countMinter, i int, body []byte) []ecd.Deed {
	t.Helper()
	lists := make([][]ecd.Op, d2Per)
	for j := range lists {
		e := m.must(t, kindAll.Kind)
		lists[j] = ops(spawnOp(e), setOp(e, cidOne, val(i, j, 0)))
	}
	if body != nil {
		lists[0] = append(lists[0], setOp(lists[0][0].Entity, cidText, body))
	}
	return deedsOf(t, m, lists...)
}

// TestD2Child is the child process of TestD2KillAcked and TestD2KillMidCommit, and skips unless d2Child names its
// mode and the path of a store to create. It creates the store of storeCatalog at the path and commits the
// transactions of d2Txn 1, 2, and so on, printing "ack SEQ" once Commit has returned no error and the outcome
// Committed for every deed. Mode acks stops after d2Acked commits, prints "done" and waits to be killed; mode loop
// commits until it is killed, for a minute at most. An error is printed after "error" and ends the child.
func TestD2Child(t *testing.T) {
	mode, path, ok := strings.Cut(os.Getenv(d2Child), " ")
	if !ok {
		t.Skip("the child process of the D2 kill tests")
	}
	s, err := sqlite.Create(bg, path, storeCatalog())
	if err != nil {
		fmt.Println("error", err)
		return
	}
	m := &countMinter{}
	end := time.Now().Add(time.Minute)
	for i := 1; (mode == "acks" && i <= d2Acked) || (mode == "loop" && time.Now().Before(end)); i++ {
		deeds := d2Txn(t, m, i, nil)
		out := make([]ecd.Outcome, len(deeds))
		seq, err := s.Commit(bg, deeds, out)
		if err != nil || slices.ContainsFunc(out, func(o ecd.Outcome) bool { return o != ecd.Committed }) {
			fmt.Println("error", seq, out, err)
			return
		}
		fmt.Println("ack", seq)
	}
	fmt.Println("done")
	time.Sleep(time.Minute) // until the parent kills the process
}

// d2Start starts the test binary as TestD2Child in mode on a new store at path, and returns the command and the lines
// of its output, in order, on a channel that closes at the end of the output; a goroutine reads the output as it comes,
// so the child never waits to write. The child is killed at the end of the test.
func d2Start(t *testing.T, mode, path string) (*exec.Cmd, <-chan string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestD2Child$", "-test.count=1")
	cmd.Env = append(os.Environ(), d2Child+"="+mode+" "+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("child %s: %v", mode, err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("child %s: start: %v", mode, err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	lines := make(chan string, 1<<16)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return cmd, lines
}

// d2Ack answers the seq of a line "ack SEQ" of the child, and false for any other line.
func d2Ack(l string) (uint64, bool) {
	n, ok := strings.CutPrefix(l, "ack ")
	if !ok {
		return 0, false
	}
	seq, err := strconv.ParseUint(n, 10, 64)
	return seq, err == nil
}

// d2Next reads the child's next line, within a minute, which must be "ack SEQ", and returns the seq.
func d2Next(t *testing.T, lines <-chan string) uint64 {
	t.Helper()
	select {
	case l, open := <-lines:
		seq, ok := d2Ack(l)
		if !open || !ok {
			t.Fatalf("the child said %q (its output open: %v); want an ack", l, open)
		}
		return seq
	case <-time.After(time.Minute):
		t.Fatalf("the child said nothing for a minute; want an ack")
	}
	return 0
}

// d2Kill kills the child (SIGKILL on unix), reads the rest of its output and waits for it to end, and returns the last
// seq that the rest acknowledged, 0 when it holds no ack. A line "error" in the rest, and a child that ended by
// itself before the kill, fail the test.
func d2Kill(t *testing.T, cmd *exec.Cmd, lines <-chan string) uint64 {
	t.Helper()
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("SIGKILL: %v", err)
	}
	var last uint64
	for l := range lines {
		if seq, ok := d2Ack(l); ok {
			last = seq
		} else if strings.HasPrefix(l, "error") {
			t.Errorf("the child: %s", l)
		}
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("the child exited by itself, before the kill")
	}
	return last
}

// d2Whole reads the log of s from seq 0 in one view and fails the test unless it holds the seqs 1 to k, where k is the
// view's seq, each with per deeds, the deeds that gen answers for the seq, in order and byte for byte. gen is called
// once per seq, in seq order. It returns k.
func d2Whole(t *testing.T, what string, s store.Viewer, per int, gen func(seq int) []ecd.Deed) uint64 {
	t.Helper()
	var k uint64
	var l []logged
	err := s.View(bg, func(v *ecd.View) error {
		k = v.Seq()
		return v.Log(0, func(seq uint64, _ int64, d ecd.Deed) error {
			l = append(l, logged{seq: seq, deed: copyDeeds([]ecd.Deed{d})[0]})
			return nil
		})
	})
	if err != nil {
		t.Fatalf("%s: Log(0): %v", what, err)
	}
	counts := make(map[uint64]int)
	for _, x := range l {
		counts[x.seq]++
	}
	if uint64(len(counts)) != k {
		t.Fatalf("%s: the log holds %d seqs; want %d, the store's seq, contiguous from 1", what, len(counts), k)
	}
	var want []logged
	for seq := uint64(1); seq <= k; seq++ {
		if n := counts[seq]; n != per {
			t.Fatalf("%s: seq %d holds %d deeds; want %d: a part of a seq", what, seq, n, per)
		}
		for _, d := range gen(int(seq)) {
			want = append(want, logged{seq: seq, deed: d})
		}
	}
	sameLog(t, what, l, want)
	return k
}

// TestD2KillAcked holds D2a of RUL-0439 item 6 (row R35-K1): a SIGKILL of the owner process after d2Acked
// acknowledged commits loses none of them. A child creates the store and acknowledges each commit once Commit has
// returned; when it has acknowledged the seqs 1 to d2Acked, in order, it is killed with the store open and its commits
// in the -wal, and sqlite.Open of the store answers whole seqs, each with its deeds byte for byte, up to a seq at or
// above the last acknowledged one. Violating case: a lost acknowledged seq, a seq with a deed missing or another's
// deed, fails it.
func TestD2KillAcked(t *testing.T) {
	t.Run("R35-K1", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("not applicable: SIGKILL")
		}
		path := filepath.Join(t.TempDir(), "owner.db")
		cmd, lines := d2Start(t, "acks", path)
		var acked uint64
		for acked < d2Acked {
			seq := d2Next(t, lines)
			if seq != acked+1 {
				t.Fatalf("the child acknowledged seq %d after seq %d; want %d", seq, acked, acked+1)
			}
			acked = seq
		}
		d2Kill(t, cmd, lines)
		s := openStore(t, path)
		m := &countMinter{}
		k := d2Whole(t, "after the kill", s, d2Per, func(i int) []ecd.Deed { return d2Txn(t, m, i, nil) })
		if k < acked {
			t.Errorf("after the kill, the store's seq is %d; want at least %d, the last acknowledged seq", k, acked)
		}
	})
}

// TestD2KillMidCommit holds D2b of RUL-0439 item 6 (row R35-K2): a SIGKILL of the owner process while it commits
// leaves no part of a seq. In each of d2Rounds rounds a child creates a store and commits without end, d2Per deeds a
// transaction, and is killed 1 to 20 ms after its first ack, most likely inside a commit, as a commit's work is nearly
// all its time; sqlite.Open of the store answers the seqs 1 to k, contiguous, each with all its d2Per deeds byte for
// byte, and k at or above the last acknowledged seq. Violating case: a seq with fewer deeds, a gap in the seqs or a
// lost acknowledged seq fails it.
func TestD2KillMidCommit(t *testing.T) {
	t.Run("R35-K2", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("not applicable: SIGKILL")
		}
		for r := range d2Rounds {
			path := filepath.Join(t.TempDir(), "owner.db")
			cmd, lines := d2Start(t, "loop", path)
			first := d2Next(t, lines)
			delay := time.Duration(1+rand.IntN(20)) * time.Millisecond
			time.Sleep(delay)
			last := max(first, d2Kill(t, cmd, lines))
			reopened := openStore(t, path)
			m := &countMinter{}
			what := fmt.Sprintf("round %d, killed %v after the first ack", r, delay)
			k := d2Whole(t, what, reopened, d2Per, func(i int) []ecd.Deed { return d2Txn(t, m, i, nil) })
			if k < last {
				t.Errorf("%s: the store's seq is %d; want at least %d, the last acknowledged seq", what, k, last)
			}
			t.Logf("%s: last ack %d, seq %d", what, last, k)
			closeStore(t, reopened)
		}
	})
}

// walCommits parses the WAL file wal: a header of 32 bytes, whose bytes 0 to 3 hold the magic 0x377f0682 or
// 0x377f0683, 8 to 11 the page size and 16 to 23 the salts, then frames of a header of 24 bytes and one page, whose
// bytes 4 to 7 hold the size of the database in pages after the commit in a commit frame and 0 in any other, and 8 to
// 15 the salts of the WAL. It returns the page size and the index of each commit frame, from frame 0, reading frames
// while they are whole and hold the header's salts; all integers are big-endian.
func walCommits(t *testing.T, wal []byte) (int, []int) {
	t.Helper()
	if len(wal) < 32 || binary.BigEndian.Uint32(wal)&^1 != 0x377f0682 {
		t.Fatalf("the -wal of %d bytes has no WAL header", len(wal))
	}
	ps := int(binary.BigEndian.Uint32(wal[8:]))
	if ps < 512 || ps > 65536 || ps&(ps-1) != 0 {
		t.Fatalf("the -wal's page size is %d; want a power of 2 from 512 to 65536", ps)
	}
	var commits []int
	for f, off := 0, 32; off+24+ps <= len(wal); f, off = f+1, off+24+ps {
		h := wal[off : off+24]
		if !bytes.Equal(h[8:16], wal[16:24]) {
			break
		}
		if binary.BigEndian.Uint32(h[4:]) != 0 {
			commits = append(commits, f)
		}
	}
	return ps, commits
}

// d2Reload writes file and wal as a store file and its -wal in a new folder, with no -shm, opens the copy with
// sqlite.Open, which recovers the -wal, and returns the store's seq, which d2Whole checks against want.
func d2Reload(t *testing.T, file, wal []byte, want [][]ecd.Deed) uint64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "owner.db")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(path+"-wal", wal, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	s, err := sqlite.Open(bg, path)
	if err != nil {
		t.Fatalf("Open of the copy whose -wal is cut at %d bytes: %v", len(wal), err)
	}
	t.Cleanup(func() { s.Close() })
	what := fmt.Sprintf("the copy cut at %d bytes", len(wal))
	return d2Whole(t, what, s, d2Per, func(i int) []ecd.Deed {
		if i > len(want) {
			t.Fatalf("%s: seq %d; want at most %d", what, i, len(want))
		}
		return want[i-1]
	})
}

// TestD2CutWAL holds D2f of RUL-0439 item 6 (rows R35-K3 and R35-K3b): a medium cut inside the last commit reloads
// whole seqs only. The store commits d2Cut transactions, the last of which also sets a body of 28 KiB, so that it
// spans several frames of the -wal, which the default wal_autocheckpoint of 1000 pages leaves uncheckpointed. With the
// store open, its file and its -wal, not its -shm, are copied, and the copy's -wal is cut half-way through the page of
// a frame of the last commit: its commit frame (R35-K3) or its first frame (R35-K3b). sqlite.Open of the copy answers
// the seqs 1 to d2Cut-1, each whole with its deeds byte for byte: the last commit, whose commit frame is incomplete
// or absent, is not reloaded. The -wal must hold d2Cut commit frames exactly, so a commit frame padded into copies of
// itself fails it. Violating case: a seq with a deed missing, a gap in the seqs or a seq other than d2Cut-1 fails it.
func TestD2CutWAL(t *testing.T) {
	path, s := newStoreOf(t, bodyCatalog())
	m := &countMinter{}
	committed := make([]ecd.Outcome, d2Per)
	for j := range committed {
		committed[j] = ecd.Committed
	}
	want := make([][]ecd.Deed, 0, d2Cut)
	for i := 1; i <= d2Cut; i++ {
		var body []byte
		if i == d2Cut {
			body = bytes.Repeat([]byte("d2 cut. "), 3584) // 28 KiB: several pages of the store's 4 KiB
		}
		deeds := d2Txn(t, m, i, body)
		want = append(want, copyDeeds(deeds))
		commitWant(t, s, fmt.Sprintf("commit %d", i), deeds, committed, uint64(i))
	}
	wal := files(t, path+"-wal")
	if len(wal) <= 32 {
		t.Fatalf("with the store open, its -wal holds %d bytes; want its frames: a checkpoint ran", len(wal))
	}
	file := files(t, path)
	ps, commits := walCommits(t, wal)
	if len(commits) != d2Cut {
		t.Fatalf("the -wal holds %d commit frames; want %d, one per commit", len(commits), d2Cut)
	}
	last := commits[len(commits)-1]                              // the commit frame of the last commit
	first := commits[len(commits)-2] + 1                         // the first frame of the last commit
	mid := func(f int) int { return 32 + f*(24+ps) + 24 + ps/2 } // half-way through the page of frame f
	n := uint64(d2Cut)

	t.Run("R35-K3", func(t *testing.T) {
		k := d2Reload(t, file, wal[:mid(last)], want)
		t.Logf("cut at %d of %d bytes, inside frame %d, the commit frame: seq %d", mid(last), len(wal), last, k)
		if k != n-1 {
			t.Errorf("the copy cut inside the commit frame reloads the seqs 1 to %d; want 1 to %d", k, n-1)
		}
	})
	t.Run("R35-K3b", func(t *testing.T) {
		if first >= last {
			t.Fatalf("the last commit is the frames %d to %d; want several, for a cut inside an earlier one", first, last)
		}
		k := d2Reload(t, file, wal[:mid(first)], want)
		t.Logf("cut at %d of %d bytes, inside frame %d, the first of the frames %d to %d of the last commit: seq %d",
			mid(first), len(wal), first, first, last, k)
		if k+1 != n {
			t.Errorf("the copy cut inside the first frame of the last commit reloads the seqs 1 to %d; want 1 to %d",
				k, n-1)
		}
	})
}
