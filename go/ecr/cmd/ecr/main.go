// Command ecr is the command of Entity Component Runtime for an agent or a developer. Its one subcommand reads an
// owner store beside its owner:
//
//	ecr inspect <eid> --store <path> --catalog <file> [--json] [--body]
//
// inspect finds the entity or the deed of the eid, as package inspect does: for an entity, its owner, its state and
// its history; for a deed, its seq, commit time, trace id, span id and the entities its ops touched. It opens the store
// to read only and takes no lock. Without --json it prints three sections, find, state and diagnose; with --json one
// JSON object whose "is" is "entity" or "deed". --body adds a body's bytes to its size and digest. Flags may come
// before or after the eid.
//
// Exit 0: found, printed to stdout. Exit 1: not found, neither an entity nor a deed at the store's seq. Exit 2: a usage
// error, an eid that does not parse, a catalog that cannot be read or is refused, or an eid whose system or kind the
// catalog does not declare. Exit 3: the store cannot be opened or read, a store path that does not exist among them;
// no file is made. Every message other than the answer goes to stderr.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/fiberfx/ecd-runtime/go/ecr/inspect"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

const usage = "usage: ecr inspect <eid> --store <path> --catalog <file> [--json] [--body]"

// run is the command: it returns the exit code, writes the answer to stdout and every other message to stderr.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "inspect" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet("ecr inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	store := fs.String("store", "", "the path of the owner store")
	catalog := fs.String("catalog", "", "the path of the catalog file")
	asJSON := fs.Bool("json", false, "print one JSON object")
	body := fs.Bool("body", false, "print a body's bytes as well as its size and digest")
	pos, err := parse(fs, args[1:])
	if err != nil {
		return 2
	}
	if len(pos) != 1 || *store == "" || *catalog == "" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	rep, err := inspect.Inspect(pos[0], inspect.Options{Store: *store, Catalog: *catalog, Body: *body})
	if err != nil {
		fmt.Fprintf(stderr, "ecr: %v\n", err)
		return inspect.ExitCode(err)
	}
	if *asJSON {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "ecr: %v\n", err)
			return 3
		}
		b = append(b, '\n')
		if _, err := stdout.Write(b); err != nil {
			fmt.Fprintf(stderr, "ecr: %v\n", err)
			return 3
		}
		return 0
	}
	if err := inspect.WriteText(stdout, rep); err != nil {
		fmt.Fprintf(stderr, "ecr: %v\n", err)
		return 3
	}
	return 0
}

// parse parses the flags of fs in args, which may come before and after the positional arguments, and returns the
// positional arguments in order.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}
