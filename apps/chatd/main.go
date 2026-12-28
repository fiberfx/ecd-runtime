// Command chatd is the reference server of Entity Component Runtime: the rooms and messages of chatlog, served over
// HTTP by mx-echo's service, with one owner goroutine, where each deed names the request that made it.
//
// Usage:
//
//	chatd [-addr HOST:PORT] [-sys CODE] -store PATH
//
//	POST /rooms {"name": NAME}                    make a room
//	GET  /rooms/{room}                            read a room
//	POST /rooms/{room}/messages {"text": TEXT}    say a message in a room: one deed
//	PUT  /messages/{message}/pin                  pin a message; a second pin records nothing
//
// The first start on a path makes the store and the room lobby, and prints that room's eid before the address: a deed
// that no request made. HOST is a loopback address, since chatd asks nobody who they are; port 0 takes a free one.
//
// The ids of a deed. Under Fibervisor (fv run --calls lines -- chatd ...) the span id of a deed is Fibervisor's node
// of the request that made it, or of the attempt when no request did, and `fv show SPAN` answers it; the trace id is
// that of the request's traceparent, else the run's. Without Fibervisor a deed carries the two ids of the request's
// traceparent, or none. Function span is the rule, and commit the one place that applies it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"

	eid "code.jonnify.com/ecd-id"
	"code.jonnify.com/ecd-runtime/apps/chatlog/chat"
	"code.jonnify.com/ecd-runtime/ecr"
	"code.jonnify.com/mx-echo/v7/fibervisor"
	"code.jonnify.com/mx-echo/v7/reqid"
	"code.jonnify.com/mx-echo/v7/service"
)

// deedKind is the kind of chatd's deeds, that of chatlog's.
var deedKind = ecr.MustCode("ded")

// maxBody is the longest request body that chatd reads, in bytes.
const maxBody = 1 << 10

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run is the command, and its goroutine is the owner of the Host. It returns the exit status: that of the service, 1
// when the store does not open or close, and 2 on a usage error.
func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("chatd", flag.ContinueOnError)
	fl.SetOutput(stderr)
	addr := fl.String("addr", "127.0.0.1:8080", "the loopback address to listen on")
	path := fl.String("store", "", "the owner store file; the first start makes it")
	code := fl.String("sys", "3cl", "the detached system code of the store")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	sys, ok := ecr.ParseCode(*code)
	_, err := service.LoopbackPort(*addr)
	if !ok || sys.Class() != eid.Detached || err != nil || *path == "" || fl.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: chatd [-addr LOOPBACK:PORT] [-sys DETACHED-CODE] -store PATH")
		return 2
	}
	ctx, cancel := service.Signals()
	defer cancel()
	a, made, err := start(*path, sys)
	if err != nil {
		fmt.Fprintf(stderr, "chatd: %v\n", err)
		return 1
	}
	status := 0
	if made {
		var id ecr.ID
		if id, err = a.lobby(); err == nil {
			fmt.Fprintf(stdout, "lobby %v\n", id)
		}
	}
	if err == nil {
		status = a.serve(ctx, service.Config{Address: *addr, Stdout: stdout})
	}
	if err = errors.Join(err, a.h.Close()); err != nil {
		fmt.Fprintf(stderr, "chatd: %v\n", err)
		return 1
	}
	return status
}

// app is the open Host and what its owner needs. Every call of h and b runs on the owner's goroutine.
type app struct {
	h   *ecr.Host
	b   *ecr.Buffer
	sys ecr.Code
	sup fibervisor.Supervision // the attempt that Fibervisor runs chatd in, or the zero value without it

	calls chan func()   // the work that requests give the owner
	done  chan struct{} // closed when the owner takes no more of it
}

// start opens the store at path, or makes it for the catalog of chat, and the Host over it, and reads Fibervisor's
// attempt from the environment, once. It reports whether it made the store.
func start(path string, sys ecr.Code) (a *app, made bool, err error) {
	lease, err := eid.DetachedLease(eid.OsRandom{}, eid.SystemClock{}, &sys)
	if err != nil {
		return nil, false, err
	}
	ctx, cat := context.Background(), chat.Catalog(sys)
	var s *ecr.Store
	if _, err = os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		made = true
		s, err = ecr.CreateStore(ctx, path, cat)
	} else {
		s, err = ecr.OpenStore(ctx, path)
	}
	if err != nil {
		return nil, false, err
	}
	m := eid.NewMinter(lease, eid.SystemClock{}, eid.ProcessPid{})
	h, err := ecr.Open(ctx, ecr.Options{Store: s, Catalog: cat, Minter: m, DeedKind: deedKind})
	if err != nil {
		return nil, false, errors.Join(err, s.Close())
	}
	b, err := h.Register(0, "chatd")
	if err != nil {
		return nil, false, errors.Join(err, h.Close())
	}
	sup, _ := fibervisor.Read()
	return &app{h: h, b: b, sys: sys, sup: sup, calls: make(chan func()), done: make(chan struct{})}, made, nil
}

// serve runs the service until ctx ends and returns its status. The calling goroutine is the owner: it runs the work
// of the requests one after another until the service has drained.
func (a *app) serve(ctx context.Context, c service.Config) int {
	mux := http.NewServeMux()
	mux.Handle("POST /rooms", service.HandlerFunc(a.postRoom))
	mux.Handle("GET /rooms/{room}", service.HandlerFunc(a.getRoom))
	mux.Handle("POST /rooms/{room}/messages", service.HandlerFunc(a.postMessage))
	mux.Handle("PUT /messages/{message}/pin", service.HandlerFunc(a.putPin))
	status := make(chan int, 1)
	go func() { status <- c.Run(ctx, service.HostGuard(mux)) }()
	for {
		select {
		case f := <-a.calls:
			f()
		case code := <-status:
			close(a.done) // a request that outlived the drain is answered 503
			return code
		}
	}
}

// do runs f on the owner's goroutine and returns its error.
func (a *app) do(f func() error) error {
	err := make(chan error, 1)
	select {
	case a.calls <- func() { err <- f() }:
		return <-err
	case <-a.done:
		return service.Unavailable(errors.New("chatd has stopped"))
	}
}

// span returns the ids of the deed that the request r makes, or a deed that no request made when r is nil. The
// caller's ids are those of r's traceparent; a malformed one counts as none. Without Fibervisor the deed carries them.
// Under Fibervisor its span is the node of the call, or of the attempt outside a request, which `fv show` answers, and
// its trace the caller's, else the run's: the span of the caller stands in the call's line, as its link.
func span(sup fibervisor.Supervision, r *http.Request) (t ecr.TraceID, s ecr.SpanID) {
	if r != nil {
		caller, parent, err := ecr.ParseTraceparent(r.Header.Get("traceparent"))
		if err == nil {
			t, s = caller, parent
		}
	}
	if sup.AttemptNode == "" {
		return t, s
	}
	node := sup.AttemptNode
	if r != nil {
		if call, ok := sup.RequestNode(reqid.FromContext(r.Context())); ok {
			node = call
		}
	}
	if t.IsZero() {
		t, _ = ecr.ParseTraceID(sup.Trace) // Read answers no id that does not parse
	}
	s, _ = ecr.ParseSpanID(node)
	return t, s
}

// commit is one unit of work, for the request r or for none, on the owner's goroutine: it sets the ids of its deed,
// calls record, which checks first and then records in a.b, and flushes. It sets the ids each time, whether or not r
// names a caller: a flush that takes no record leaves them in the buffer, where the next deed would carry them. An
// error of record drops what it recorded.
func (a *app) commit(r *http.Request, record func() error) (ecr.Result, error) {
	a.b.SetSpan(span(a.sup, r))
	if err := record(); err != nil {
		a.b.Discard()
		return ecr.Result{}, err
	}
	res, err := a.h.Flush(context.Background()) // a client that has gone does not undo its write
	if err == nil && len(res.Outcomes) == 1 && res.Outcomes[0] != ecr.Committed {
		err = fmt.Errorf("the deed was answered %v", res.Outcomes[0])
	}
	return res, err
}

// write is commit for a request, called on the request's goroutine.
func (a *app) write(r *http.Request, record func() error) (res ecr.Result, err error) {
	err = a.do(func() (err error) {
		res, err = a.commit(r, record)
		return err
	})
	return res, err
}

// lobby makes the first room of a new store, work of the server that no request asked for, and returns its eid.
func (a *app) lobby() (ecr.ID, error) {
	name, err := chat.NewText32("lobby")
	if err != nil {
		return ecr.ID{}, err
	}
	var room ecr.Ref
	res, err := a.commit(nil, func() error {
		room = chat.SpawnRom(a.b, a.sys, chat.RomEntity{Name: name})
		return nil
	})
	if err != nil {
		return ecr.ID{}, err
	}
	return res.Spawned(room)
}

// written is the answer of a write: the eid that it made or changed, and the seq of its deed, 0 when it changed
// nothing and no deed was made.
type written struct {
	ID  ecr.ID `json:"id"`
	Seq uint64 `json:"seq"`
}

// created answers 201 with the entity that res committed for ref.
func created(w http.ResponseWriter, res ecr.Result, ref ecr.Ref) error {
	id, err := res.Spawned(ref)
	if err != nil {
		return err
	}
	return service.WriteJSON(w, http.StatusCreated, written{ID: id, Seq: res.Seq})
}

func (a *app) postRoom(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name string }
	if err := service.ReadJSON(w, r, maxBody, &in); err != nil {
		return err
	}
	name, err := chat.NewText32(in.Name)
	if err != nil {
		return refuse(http.StatusUnprocessableEntity, err)
	}
	var room ecr.Ref
	res, err := a.write(r, func() error {
		room = chat.SpawnRom(a.b, a.sys, chat.RomEntity{Name: name})
		return nil
	})
	if err != nil {
		return err
	}
	return created(w, res, room)
}

func (a *app) getRoom(w http.ResponseWriter, r *http.Request) error {
	id, err := a.id(r.PathValue("room"), chat.CodeRom)
	if err != nil {
		return err
	}
	var room chat.RomEntity
	if err := a.do(func() (err error) { room, err = a.room(id); return err }); err != nil {
		return err
	}
	return service.WriteJSON(w, http.StatusOK, struct {
		ID    ecr.ID `json:"id"`
		Name  string `json:"name"`
		Total uint32 `json:"total"`
	}{id, room.Name.String(), uint32(room.Total)})
}

// postMessage commits one deed: the message, its link to the room and the room's new total.
func (a *app) postMessage(w http.ResponseWriter, r *http.Request) error {
	id, err := a.id(r.PathValue("room"), chat.CodeRom)
	if err != nil {
		return err
	}
	var in struct{ Text string }
	if err := service.ReadJSON(w, r, maxBody, &in); err != nil {
		return err
	}
	text, err := chat.NewText64(in.Text)
	if err != nil {
		return refuse(http.StatusUnprocessableEntity, err)
	}
	var msg ecr.Ref
	res, err := a.write(r, func() error {
		room, err := a.room(id)
		if err != nil {
			return err
		}
		total := room.Total + 1
		msg = chat.SpawnMsg(a.b, a.sys, chat.MsgEntity{Line: chat.LineValue{N: uint32(total), Text: text}, Room: chat.RoomValue(id)})
		chat.Total.Set(a.b, ecr.Of(id), total)
		return nil
	})
	if err != nil {
		return err
	}
	return created(w, res, msg)
}

func (a *app) putPin(w http.ResponseWriter, r *http.Request) error {
	id, err := a.id(r.PathValue("message"), chat.CodeMsg)
	if err != nil {
		return err
	}
	res, err := a.write(r, func() error {
		_, ok, err := chat.GetMsg(a.h.Engine(), id) // msg is an All kind: the engine holds every message
		if err != nil {
			return err
		}
		if !ok {
			return service.Refuse(http.StatusNotFound, "no such message")
		}
		pinned, err := chat.Pinned.Has(a.h.Engine(), id)
		if err == nil && !pinned {
			chat.Pinned.Add(a.b, ecr.Of(id))
		}
		return err
	})
	if err != nil {
		return err
	}
	return service.WriteJSON(w, http.StatusOK, written{ID: id, Seq: res.Seq})
}

// room reads a room from the engine, on the owner's goroutine, and through from the store when it is not resident.
func (a *app) room(id ecr.ID) (chat.RomEntity, error) {
	v, ok, err := chat.GetRom(a.h.Engine(), id)
	if errors.Is(err, ecr.ErrMiss) {
		if err := a.h.Load(context.Background(), id); err != nil {
			return v, err
		}
		v, ok, err = chat.GetRom(a.h.Engine(), id)
	}
	if errors.Is(err, ecr.ErrMiss) || err == nil && !ok {
		return v, service.Refuse(http.StatusNotFound, "no such room")
	}
	return v, err
}

// id parses text as an eid of the kind kind of the store's system; any other text names nothing here.
func (a *app) id(text string, kind ecr.Code) (ecr.ID, error) {
	id, err := ecr.ParseString(text)
	if err == nil && (id.System() != a.sys || id.Kind() != kind) {
		err = ecr.ErrKind
	}
	if err != nil {
		return id, refuse(http.StatusNotFound, fmt.Errorf("not an eid of %v_%v: %w", a.sys, kind, err))
	}
	return id, nil
}

// refuse answers status and shows the reader the text of err.
func refuse(status int, err error) error {
	return service.Refusal{Status: status, Reason: err.Error(), Err: err}
}
