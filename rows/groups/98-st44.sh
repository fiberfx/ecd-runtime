# Group st44 of Entity Component Runtime: rung 24, car S (epic 10). The owner store's lifecycle and reads in go/sqlite.
# Story 44: one owner per store, an exclusive flock on "<path>.lock" that Open and Create take and that a second owner
# answers with ErrHeld (contract row L18), released on Close, on exit and on SIGKILL; Create refuses a stale -wal or
# -shm with ErrExist; an unwritable lock file is a bad input. Story 45: sqlite.OpenReader, a reader-only open beside
# the owner, its reads at one seq, no write, and ecr.OpenReader. The store parts of story 47: a nested read answers
# ErrNested at once (A1), Store.LogTime returns each deed's commit time (A3) and Store.CommitAt refuses any seq but
# the expected one (A7). The number 98 is above every group file present.
# Sourced by the rows harness from /w; the harness supplies say, sel, offline, head_of, count, why_of, go_row and
# HAVE_GO.
#
#   LK-01   TestLockHeld (go/sqlite): while a store is held, a second Open in this process and in a child process
#           answers ErrHeld naming the store, the file and its -wal are unchanged, the first store's next Commit
#           commits at the next seq; Create of a missing path whose lock is held answers ErrHeld and makes no file
#           (story 44, A1)
#   LK-01p  plant: the lock is a shared flock, which a second owner shares (sqlite/lock_unix.go; TestLockHeld)
#   LK-01q  plant: Open goes on when the lock is refused, without it (sqlite/store.go; TestLockHeld)
#   LK-02   TestLockRelease (go/sqlite): after Close, after a child's exit without Close and after its SIGKILL, a new
#           Open succeeds and hydrates, with no file removed; Open through a symlink and through the real path is one
#           lock (story 44, D1)
#   LK-02p  plant: Close leaves the lock file open, so the lock stays held (sqlite/store.go; TestLockRelease)
#   LK-03   TestCreateStale (go/sqlite): Create of a path with no file but a -wal, or a -shm, answers ErrExist naming
#           it, and the file keeps its bytes and stays alone (story 44, A2)
#   LK-03p  plant: Create looks at the path alone (sqlite/store.go; TestCreateStale)
#   LK-04   TestLockUnwritable (go/sqlite): a lock file that is a folder, or read-only, makes Open answer an error that
#           names it and its cause, not ErrHeld, and opens no connection: no -wal or -shm appears (story 44, bad input)
#   LK-04p  plant: a lock file that cannot be opened answers ErrHeld (sqlite/lock_unix.go; TestLockUnwritable)
#   LK-04q  plant: the LK-01q plant, seen by an unwritable lock file (sqlite/store.go; TestLockUnwritable)
#   LK-05   TestOpenHeld (go/ecr): a second ecr.Open of a Host's store answers ErrHeld naming it, the Host's next Flush
#           commits, and after its Close the second Open serves the store; ErrHeld, ErrNested, ErrSeq and Reader are
#           those of go/sqlite (story 44, A1, through the facade)
#   LK-05p  plant: the LK-01p plant, seen through the facade (sqlite/lock_unix.go; TestOpenHeld)
#   RD-01   TestReaderBeside (go/sqlite): OpenReader opens a held store, its Rows, Scan, Log, LogTime and Body read the
#           owner's seq, the owner's next Commit commits and the reader reads the new seq; with no owner it still
#           reads and a new owner opens beside it (story 45, A1)
#   RD-01p  plant: OpenReader takes the owner's lock (sqlite/reader.go; TestReaderBeside)
#   RD-02   TestReaderOneSeq (go/sqlite): while the owner commits from inside a read of the reader, Rows, Scan and Log
#           yield only rows and deeds of the seq they began at, and the next read yields the commit (story 45, A2)
#   RD-02p  plant: Scan ends its read transaction before it reads (sqlite/scan.go; TestReaderOneSeq)
#   RD-02q  plant: Scan passes a seq one above that of its rows (sqlite/scan.go; TestReaderOneSeq)
#   RD-03   TestReaderNoWrite (go/sqlite): *Reader has exactly Body, Close, Log, LogTime, Rows and Scan; its connection
#           reads back query_only 1, busy_timeout 2000 and wal; an INSERT, a CREATE TABLE and a user_version change
#           through it are refused and the owner's store is unchanged (story 45, A3)
#   RD-03p  plant: the reader opens a writable connection with no setting (sqlite/reader.go; TestReaderNoWrite)
#   RD-04   TestReaderBad (go/sqlite): a missing path is an error and makes no file, lock file included; a file of user
#           version 0, a store of user version 1 and a rollback-journal file answer ErrSchema and keep their bytes, the
#           store of user version 1 not migrated (story 45, bad input)
#   RD-04p  plant: OpenReader skips the check of the user version and the journal (sqlite/reader.go; TestReaderBad)
#   RD-04q  plant: OpenReader makes the file at a missing path (sqlite/reader.go; TestReaderBad)
#   RD-05   TestOpenReader (go/ecr): ecr.OpenReader beside a Host reads what it flushed, at its seq, and the next flush;
#           a missing path makes no file and an empty file matches ErrSchema (story 45, through the facade)
#   RD-05p  plant: ecr.OpenReader answers ErrHeld (ecr/reader.go; TestOpenReader)
#   NG-01   TestNested (go/sqlite): on the store and on a reader, Rows, Scan, Log, LogTime and Body, and the store's
#           Hydrate, from the callback of Rows, Scan, Log or LogTime answer ErrNested at once naming the call; a Commit
#           from each callback commits; the same reads after the outer read succeed (story 47, A1)
#   NG-01p  plant: the guard lets every read through, so a nested read waits for the connection forever
#           (sqlite/store.go; TestNested)
#   NG-01q  plant: the guard is never released, so every read after the first answers ErrNested (sqlite/store.go;
#           TestNested)
#   LT-01   TestLogTime (go/sqlite): LogTime yields what Log yields, each deed with the Unix milliseconds of its commit,
#           between the clock before and after it and shared within a transaction (story 47, A3)
#   LT-01p  plant: LogTime passes 0 for every time (sqlite/read.go; TestLogTime)
#   CA-01   TestCommitAt (go/sqlite): CommitAt commits at the store's seq plus one and refuses 0, a lower and a higher
#           seq with ErrSeq naming both, committing nothing; a replay of Log through CommitAt keeps eids and seqs and
#           one that misses a seq stops there, where Commit shifts the later deeds (story 47, A7)
#   CA-01p  plant: the seq check accepts any seq (sqlite/commit.go; TestCommitAt)
#   CA-01q  plant: CommitAt commits as Commit does, with no expectation (sqlite/commit.go; TestCommitAt)
#
# The rows load the driver and its modules from the module inputs, as the rows of group sq40 do.
#
# st44_plant id expect mod pkg test file sedexpr: copies /w/go to a temporary directory, applies the one-line sed to
# go/<file> there and runs only the named test of package pkg in module directory go/<mod> of the copy. The copy is
# the whole of /w/go, since go/sqlite and go/ecr replace the main module, and go/ecr go/sqlite, by directories of the
# copy. KILLED: the test failed, and the observed text names its first failing line. SURVIVED: it passed. CNM: the
# sed did not change exactly one line, the file or a module was missing, the test panicked, or the test did not run,
# which includes a mutant that does not compile.
st44_plant() {
  st44_id=$1 st44_ex=$2 st44_mod=$3 st44_pkg=$4 st44_test=$5 st44_file=$6 st44_sed=$7
  sel "$st44_id" st44 || return 0
  if [ $HAVE_GO -eq 0 ]; then say "$st44_id" "$st44_ex" "go not on PATH" CNM; return 0; fi
  st44_pd=$(mktemp -d /tmp/rows/plant.XXXXXX)
  cp -a /w/go "$st44_pd/go"
  st44_f=$st44_pd/go/$st44_file
  if [ ! -f "$st44_f" ]; then
    say "$st44_id" "$st44_ex" "go/$st44_file is absent" CNM
    rm -rf "$st44_pd"
    return 0
  fi
  cp "$st44_f" "$st44_pd/orig.go"
  sed -i "$st44_sed" "$st44_f"
  st44_n=$(diff "$st44_pd/orig.go" "$st44_f" | grep -c '^>')
  if [ "$st44_n" -ne 1 ]; then
    say "$st44_id" "$st44_ex" "the sed changed $st44_n lines of go/$st44_file, want 1" CNM
  else
    st44_log=/tmp/rows/$st44_id.log
    (cd "$st44_pd/go/$st44_mod" && go test -count=1 -v -timeout 600s -run "^$st44_test\$" "$st44_pkg" >"$st44_log" 2>&1)
    st44_rc=$?
    if offline "$st44_log"; then say "$st44_id" "$st44_ex" "module not found" CNM
    elif grep -q '^panic:' "$st44_log"; then
      say "$st44_id" "$st44_ex" "rc=$st44_rc, $st44_test panicked: $(why_of "$st44_log")" CNM
    elif grep -q "^--- FAIL: $st44_test " "$st44_log"; then
      say "$st44_id" "$st44_ex" "rc=$st44_rc, $st44_test FAIL: $(why_of "$st44_log")" KILLED
    elif [ $st44_rc -eq 0 ] && grep -q "^--- PASS: $st44_test " "$st44_log"; then
      say "$st44_id" "$st44_ex" "rc=0, $st44_test PASS" SURVIVED
    else say "$st44_id" "$st44_ex" "rc=$st44_rc, the test did not run" CNM; head_of "$st44_log" 8; fi
  fi
  rm -rf "$st44_pd"
}

# The flock of the lock, the lock taken in Open (the address limits it to Open, as Create takes it on the same line)
# and the check of the reader, one line each.
st44_flock='s/syscall\.LOCK_EX|syscall\.LOCK_NB/syscall.LOCK_SH|syscall.LOCK_NB/'
st44_nolock='/^func Open(/,/^}/s/^\(\t*\)l, err := lockFile(lockPath(abs))$/\1l, _ := lockFile(lockPath(abs))/'

go_row LK-01 st44 "TestLockHeld rc=0" /w/go/sqlite test -run '^(TestLockHeld|TestLockChild)$' .
st44_plant LK-01p "TestLockHeld fails on the plant" sqlite . TestLockHeld sqlite/lock_unix.go "$st44_flock"
st44_plant LK-01q "TestLockHeld fails on the plant" sqlite . TestLockHeld sqlite/store.go "$st44_nolock"
go_row LK-02 st44 "TestLockRelease rc=0" /w/go/sqlite test -run '^(TestLockRelease|TestLockChild)$' .
st44_plant LK-02p "TestLockRelease fails on the plant" sqlite . TestLockRelease sqlite/store.go \
  's/^\(\t*\)err = errors\.Join(err, s\.lock\.Close())$/\1err = errors.Join(err, nil)/'
go_row LK-03 st44 "TestCreateStale rc=0" /w/go/sqlite test -run '^TestCreateStale$' .
st44_plant LK-03p "TestCreateStale fails on the plant" sqlite . TestCreateStale sqlite/store.go \
  's/range \[\]string{path, path + "-wal", path + "-shm"}/range []string{path}/'
go_row LK-04 st44 "TestLockUnwritable rc=0" /w/go/sqlite test -run '^TestLockUnwritable$' .
st44_plant LK-04p "TestLockUnwritable fails on the plant" sqlite . TestLockUnwritable sqlite/lock_unix.go \
  's/^\(\t*\)return nil, err \/\/ names the lock file and the cause$/\1return nil, ErrHeld/'
st44_plant LK-04q "TestLockUnwritable fails on the plant" sqlite . TestLockUnwritable sqlite/store.go "$st44_nolock"
go_row LK-05 st44 "TestOpenHeld rc=0" /w/go/ecr test -run '^TestOpenHeld$' .
st44_plant LK-05p "TestOpenHeld fails on the plant" ecr . TestOpenHeld sqlite/lock_unix.go "$st44_flock"

go_row RD-01 st44 "TestReaderBeside rc=0" /w/go/sqlite test -run '^TestReaderBeside$' .
st44_plant RD-01p "TestReaderBeside fails on the plant" sqlite . TestReaderBeside sqlite/reader.go \
  's/^\(\t*\)if _, err := os\.Stat(abs); err != nil {$/\1if _, err := lockFile(lockPath(abs)); err != nil \&\& os.ErrNotExist != nil {/'
go_row RD-02 st44 "TestReaderOneSeq rc=0" /w/go/sqlite test -run '^TestReaderOneSeq$' .
st44_plant RD-02p "TestReaderOneSeq fails on the plant" sqlite . TestReaderOneSeq sqlite/scan.go \
  's/^\(\t*\)defer tx\.Rollback() \/\/ the reader writes nothing$/\1tx.Rollback()/'
st44_plant RD-02q "TestReaderOneSeq fails on the plant" sqlite . TestReaderOneSeq sqlite/scan.go \
  's/^\(\t*\)return f(seq, rowSource{rows})$/\1return f(seq+1, rowSource{rows})/'
go_row RD-03 st44 "TestReaderNoWrite rc=0" /w/go/sqlite test -run '^TestReaderNoWrite$' .
st44_plant RD-03p "TestReaderNoWrite fails on the plant" sqlite . TestReaderNoWrite sqlite/reader.go \
  's/pool(dsn(abs, "ro", readerPragmas()))/pool(dsn(abs, "rw", nil))/'
go_row RD-04 st44 "TestReaderBad rc=0" /w/go/sqlite test -run '^TestReaderBad$' .
st44_plant RD-04p "TestReaderBad fails on the plant" sqlite . TestReaderBad sqlite/reader.go \
  's/^\(\t*\)if err := check(r, "open reader"); err != nil {$/\1if err := check(r, "open reader"); false \&\& err != nil {/'
st44_plant RD-04q "TestReaderBad fails on the plant" sqlite . TestReaderBad sqlite/reader.go \
  's/^\(\t*\)if _, err := os\.Stat(abs); err != nil {$/\1if _, err := os.Create(abs); err != nil {/'
go_row RD-05 st44 "TestOpenReader rc=0" /w/go/ecr test -run '^TestOpenReader$' .
st44_plant RD-05p "TestOpenReader fails on the plant" ecr . TestOpenReader ecr/reader.go \
  's/^func OpenReader(path string) (\*Reader, error) { return sqlite\.OpenReader(path) }$/func OpenReader(path string) (*Reader, error) { return nil, ErrHeld }/'

go_row NG-01 st44 "TestNested rc=0" /w/go/sqlite test -run '^TestNested$' .
st44_plant NG-01p "TestNested fails on the plant" sqlite . TestNested sqlite/store.go \
  's/^\(\t*\)if !s\.busy\.CompareAndSwap(false, true) {$/\1if !s.busy.CompareAndSwap(false, true) \&\& false {/'
st44_plant NG-01q "TestNested fails on the plant" sqlite . TestNested sqlite/store.go \
  's/^func (s \*Store) leave() { s\.busy\.Store(false) }$/func (s *Store) leave() { s.busy.Store(true) }/'
go_row LT-01 st44 "TestLogTime rc=0" /w/go/sqlite test -run '^TestLogTime$' .
st44_plant LT-01p "TestLogTime fails on the plant" sqlite . TestLogTime sqlite/read.go \
  's/^\(\t*\)if err := f(uint64(seq), at, d); err != nil {$/\1if err := f(uint64(seq), 0, d); err != nil {/'
go_row CA-01 st44 "TestCommitAt rc=0" /w/go/sqlite test -run '^TestCommitAt$' .
st44_plant CA-01p "TestCommitAt fails on the plant" sqlite . TestCommitAt sqlite/commit.go \
  's/^\(\t*\)if expect \&\& next != want {$/\1if false {/'
st44_plant CA-01q "TestCommitAt fails on the plant" sqlite . TestCommitAt sqlite/commit.go \
  's/^\(\t*\)return s\.commitIf(true, want, deeds, out)$/\1return s.commitIf(false, want, deeds, out)/'
