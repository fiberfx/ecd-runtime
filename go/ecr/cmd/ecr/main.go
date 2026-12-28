// Command ecr is the command of Entity Component Runtime for an agent or a developer. Its one subcommand reads an
// owner store beside its owner:
//
//	ecr inspect <eid> --store <path> --catalog <file> [--json] [--body]
//	ecr inspect --span <span id>|- --store <path> --catalog <file> [--json]
//
// inspect finds the entity or the deed of the eid, as package inspect does: for an entity, its owner, its state and
// its history; for a deed, its seq, commit time, trace id, span id and the entities its ops touched. It opens the store
// to read only and takes no lock. Without --json it prints three sections, find, state and diagnose; with --json one
// JSON object whose "is" is "entity" or "deed". --body adds a body's bytes to its size and digest. Flags may come
// before or after the eid.
//
// With --span inspect goes the other way: it finds the deeds that carry the span id, which under Fibervisor are those
// of one call, and lists the span ids that no deed carries. --span - reads the span ids from stdin, one a line, so that
// the calls of a whole flow are piped in.
//
// Exit 0: found, printed to stdout. Exit 1: not found, neither an entity nor a deed at the store's seq, or no deed of
// any of the span ids. Exit 2: a usage error, an eid or a span id that does not parse, no span id on stdin, a catalog
// that cannot be read or is refused, or an eid whose system or kind the catalog does not declare. Exit 3: the store
// cannot be opened or read, a store path that does not exist among them; no file is made. Every message other than the
// answer goes to stderr.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"code.jonnify.com/ecd-runtime/ecr/inspect"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

const usage = `usage: ecr inspect <eid> --store <path> --catalog <file> [--json] [--body]
       ecr inspect --span <span id>|- --store <path> --catalog <file> [--json]`

// run is the command: it returns the exit code, writes the answer to stdout and every other message to stderr. It reads
// stdin for --span - alone.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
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
	span := fs.String("span", "", "a span id, or - for one a line on stdin: find the deeds that carry it")
	pos, err := parse(fs, args[1:])
	if err != nil {
		return 2
	}
	bySpan := *span != ""
	if bySpan && (len(pos) != 0 || *body) || !bySpan && len(pos) != 1 || *store == "" || *catalog == "" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	o := inspect.Options{Store: *store, Catalog: *catalog, Body: *body}
	var rep any
	if bySpan {
		rep, err = spans(*span, stdin, o)
	} else {
		rep, err = inspect.Inspect(pos[0], o)
	}
	if err != nil {
		fmt.Fprintf(stderr, "ecr: %v\n", err)
		return inspect.ExitCode(err)
	}
	write := writeText
	if *asJSON {
		write = writeJSON
	}
	if err := write(stdout, rep); err != nil {
		fmt.Fprintf(stderr, "ecr: %v\n", err)
		return 3
	}
	return 0
}

// spans is inspect.InspectSpans of the span id text, or of the lines of stdin when text is "-".
func spans(text string, stdin io.Reader, o inspect.Options) (*inspect.SpanReport, error) {
	ids := []string{text}
	if text == "-" {
		ids = nil
		s := bufio.NewScanner(stdin)
		for s.Scan() {
			ids = append(ids, s.Text())
		}
		if err := s.Err(); err != nil {
			return nil, fmt.Errorf("%w: stdin: %w", inspect.ErrSpan, err)
		}
	}
	return inspect.InspectSpans(ids, o)
}

// writeJSON writes rep as one indented JSON object and a newline.
func writeJSON(w io.Writer, rep any) error {
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// writeText writes rep, a *inspect.Report or a *inspect.SpanReport, as its sections.
func writeText(w io.Writer, rep any) error {
	if r, ok := rep.(*inspect.SpanReport); ok {
		return inspect.WriteSpansText(w, r)
	}
	return inspect.WriteText(w, rep.(*inspect.Report))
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
