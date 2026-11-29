// Command ecr-lake is ecr-lake's door as a process: `serve` answers over an ECR store copy behind bearer tokens, and
// `install-extensions DIR` installs DuckDB's sqlite extension into DIR at image build (rung 1, car I).
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/fiberfx/ecd-runtime/lake/lake"
)

const usage = `usage:
  ecr-lake serve                    answer on LAKE_HOST:PORT (all interfaces and 8080 by default; LAKE_HOST=127.0.0.1
                                    for loopback only) over LAKE_STORE behind LAKE_ACCESS or LAKE_ACCESS_FILE;
                                    with neither set it admits no token, so views and sql answer 401
  ecr-lake install-extensions DIR   install DuckDB's sqlite extension into DIR (needs the network)`

// The image's paths (rung 1, decision 5), the defaults of LAKE_STORE and LAKE_EXTENSIONS.
const (
	defaultStore      = "/srv/lake/store.db"
	defaultExtensions = "/srv/lake/extensions"
)

// storeVersion is the user_version of an ECR SQLite store this door reads (go/sqlite v0.11.0's schema).
const storeVersion = 3

// errStart is a bad start: a missing or malformed setting, named in its text; serve exits 2 on it.
type errStart struct{ msg string }

func (e errStart) Error() string { return e.msg }

func startf(format string, a ...any) error { return errStart{fmt.Sprintf(format, a...)} }

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	log.SetPrefix("ecr-lake: ")
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		if len(os.Args) != 2 {
			fmt.Fprintln(os.Stderr, usage)
			os.Exit(2)
		}
		if err := serve(); err != nil {
			log.Print(err)
			if errors.As(err, new(errStart)) {
				os.Exit(2)
			}
			os.Exit(1)
		}
	case "install-extensions":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, usage)
			os.Exit(2)
		}
		if err := lake.InstallExtensions(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		log.Printf("sqlite installed and loaded from %s", os.Args[2])
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
}

// serve reads its settings, opens the engine, answers until SIGTERM or SIGINT, then drains for up to 10 s.
func serve() error {
	port := env("PORT", "8080")
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return startf("PORT %q is not a port", port)
	}
	addr := net.JoinHostPort(env("LAKE_HOST", ""), port) // an empty LAKE_HOST listens on every interface
	store := env("LAKE_STORE", defaultStore)
	if err := checkStore(store); err != nil {
		return err
	}
	access, err := readAccess()
	if err != nil {
		return err
	}
	duck, err := lake.Open(store, env("LAKE_EXTENSIONS", defaultExtensions))
	if err != nil {
		return err
	}
	defer duck.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	srv := &http.Server{
		Handler:           lake.NewHandler(duck, access),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return startf("LAKE_HOST and PORT %s: %v", addr, err)
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Printf("serving %s on %s", store, ln.Addr())

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	log.Print("stopping: draining for up to 10s")
	drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// checkStore refuses a LAKE_STORE that is not a regular file holding a SQLite database of user_version 3, naming the
// path; the header's bytes 60-63 hold user_version, big-endian.
func checkStore(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return startf("LAKE_STORE %s: %v", path, err)
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return startf("LAKE_STORE %s: not a regular file", path)
	}
	head := make([]byte, 100)
	if _, err := io.ReadFull(f, head); err != nil {
		return startf("LAKE_STORE %s: not a SQLite database: %v", path, err)
	}
	if !bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
		return startf("LAKE_STORE %s: not a SQLite database", path)
	}
	if v := binary.BigEndian.Uint32(head[60:64]); v != storeVersion {
		return startf("LAKE_STORE %s: user_version %d, not an ECR store of version %d", path, v, storeVersion)
	}
	return nil
}

// readAccess parses the access table from LAKE_ACCESS (its text) or LAKE_ACCESS_FILE (its path), at most one of them
// set. With neither set it answers a nil table, which admits no token: the door starts and answers health and its
// documents, and views and sql answer 401 until a table is set. A table set but malformed is still a bad start.
func readAccess() (*lake.Access, error) {
	text, inline := os.LookupEnv("LAKE_ACCESS")
	file, inFile := os.LookupEnv("LAKE_ACCESS_FILE")
	name := "LAKE_ACCESS"
	switch {
	case inline && inFile:
		return nil, startf("LAKE_ACCESS and LAKE_ACCESS_FILE are both set; set one")
	case inFile:
		name = "LAKE_ACCESS_FILE " + file
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, startf("%s: %v", name, err)
		}
		text = string(b)
	case !inline:
		log.Print("lake: no access table: views and sql answer 401")
		return nil, nil
	}
	a, err := lake.ParseAccess(text)
	if err != nil {
		return nil, startf("%s: %v", name, err)
	}
	return a, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
