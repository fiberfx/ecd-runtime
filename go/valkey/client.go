package valkey

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
)

// replyBound is how long a send waits for the replies of its pipeline once it is handed over, when dial is given no
// other bound.
const replyBound = 10 * time.Second

// dialTimeout bounds the TCP dial of each connection.
const dialTimeout = 5 * time.Second

// errNotSent is the error of a send that handed nothing over: the caller's context was done, the writer was broken
// or closed, or the pipeline was malformed. Nothing reached the server, so the send is a definite no-op, and the
// writer stays as it was. The error wraps its cause.
var errNotSent = errors.New("valkey: not handed over, nothing sent")

// errUnconfirmed is the error of a send whose pipeline was handed over and whose replies did not all come back: a
// failed write or read, the bound passed, a closed connection, or an answer the writer cannot read. The server may
// have run any part of the pipeline, so the outcome is indeterminate; the writer is poisoned, and nothing is resent.
// The error wraps its cause.
//
// TODO(rung VS): the store maps errUnconfirmed to store.ErrUnconfirmed, the seam's sentinel that rung VS adds.
var errUnconfirmed = errors.New("valkey: handed over, reply lost")

// errDiscarded is the error of a send whose EXEC answered Null, since a condition of EXEC failed or a watched key
// changed, or EXECABORT, since a command was refused while queued: the transaction did not run, a definite no-op, and
// the writer stays usable. The error wraps its cause.
var errDiscarded = errors.New("valkey: EXEC discarded the transaction")

// errPartial is the error of a send whose EXEC answered an array holding an error element: the transaction ran in
// part, since Valkey rolls nothing back, and the writer is poisoned. The error wraps the first error element.
var errPartial = errors.New("valkey: EXEC ran the transaction in part")

// errBroken is the cause of errNotSent for a send on a writer that an earlier send poisoned.
var errBroken = errors.New("valkey: writer broken by an earlier send")

// errClosed is the cause of errNotSent for a send on a closed writer.
var errClosed = errors.New("valkey: writer closed")

// errNull is the cause of errDiscarded for an EXEC that answered Null.
var errNull = errors.New("valkey: EXEC answered Null")

// class is the outcome of one send. The error of each class but classDone matches the class's sentinel:
// errNotSent, errUnconfirmed, errDiscarded or errPartial.
type class int

const (
	// classDone: every reply came back, and EXEC, when the pipeline held one, answered an array without an error
	// element.
	classDone class = iota
	// classNotSent: nothing was handed over; a definite no-op.
	classNotSent
	// classLost: handed over, and a reply was lost; indeterminate, and the writer is poisoned.
	classLost
	// classDiscarded: EXEC answered Null or EXECABORT; a definite no-op.
	classDiscarded
	// classPartial: an error element inside EXEC's array; the transaction ran in part, and the writer is poisoned.
	classPartial
)

// String names the class.
func (c class) String() string {
	switch c {
	case classDone:
		return "done"
	case classNotSent:
		return "not sent"
	case classLost:
		return "lost"
	case classDiscarded:
		return "discarded"
	case classPartial:
		return "partial"
	}
	return "class(" + strconv.Itoa(int(c)) + ")"
}

// wrapped is the error of a sentinel with its cause; errors.Is and errors.As match either.
type wrapped struct {
	sentinel error
	cause    error
}

// Error returns the sentinel's text and the cause's, without a second prefix.
func (e *wrapped) Error() string {
	return e.sentinel.Error() + ": " + strings.TrimPrefix(e.cause.Error(), "valkey: ")
}

// Unwrap returns the sentinel and the cause.
func (e *wrapped) Unwrap() []error { return []error{e.sentinel, e.cause} }

// client is a valkey-go client of one server, opened as trafeq opens its own.
type client struct {
	vk    valkeygo.Client
	bound time.Duration
}

// dial opens a client of the server at addr (host:port). bound is how long a send waits for its replies once its
// pipeline is handed over; 0 or less is replyBound.
func dial(addr string, bound time.Duration) (*client, error) {
	if bound <= 0 {
		bound = replyBound
	}
	opt := valkeygo.ClientOption{InitAddress: []string{addr}, Dialer: net.Dialer{Timeout: dialTimeout}}
	// valkey-go never resends a command whose reply was lost, as in trafeq.
	opt.DisableRetry = true
	// No CLIENT TRACKING: the store reads the server, never a cache.
	opt.DisableCache = true
	// One standalone server, without a cluster probe.
	opt.ForceSingleClient = true
	vk, err := valkeygo.NewClient(opt)
	if err != nil {
		return nil, fmt.Errorf("valkey: dial %s: %w", addr, err)
	}
	return &client{vk: vk, bound: bound}, nil
}

// close closes every connection of the client.
func (c *client) close() { c.vk.Close() }

// pipeline is what one send hands over, in this order: pre, then MULTI, tx and EXEC with conds when tx or conds is
// not empty, then WAITAOF when aof is set. Each command is its tokens, the name first, as Arbitrary takes them; conds
// are EXEC's arguments, Valkey 9.2's conditions such as IFEQ key value.
type pipeline struct {
	pre   [][]string
	tx    [][]string
	conds []string
	aof   *barrier
}

// barrier is a WAITAOF: local and replicas are its numlocal and numreplicas, and timeout its wait, which must be at
// least 1 ms (0 waits for ever) and below the client's bound (a longer wait would read as a lost reply).
type barrier struct {
	local    int
	replicas int
	timeout  time.Duration
}

// commit reports whether p holds a transaction.
func (p *pipeline) commit() bool { return len(p.tx) > 0 || len(p.conds) > 0 }

// check returns the error of a pipeline that a writer refuses to send: an empty pipeline, an empty command, or a
// barrier whose timeout is below 1 ms or not below bound.
func (p *pipeline) check(bound time.Duration) error {
	if len(p.pre) == 0 && !p.commit() && p.aof == nil {
		return errors.New("valkey: empty pipeline")
	}
	for _, cmds := range [][][]string{p.pre, p.tx} {
		for _, cmd := range cmds {
			if len(cmd) == 0 || cmd[0] == "" {
				return errors.New("valkey: empty command")
			}
		}
	}
	if p.aof != nil && (p.aof.timeout < time.Millisecond || p.aof.timeout >= bound) {
		return fmt.Errorf("valkey: WAITAOF timeout %v is not between 1ms and the bound %v", p.aof.timeout, bound)
	}
	return nil
}

// commands builds p's commands with b, in the order of the pipeline.
func (p *pipeline) commands(b valkeygo.Builder) []valkeygo.Completed {
	cmds := make([]valkeygo.Completed, 0, len(p.pre)+len(p.tx)+3)
	for _, cmd := range p.pre {
		cmds = append(cmds, b.Arbitrary(cmd...).Build())
	}
	if p.commit() {
		cmds = append(cmds, b.Arbitrary("MULTI").Build())
		for _, cmd := range p.tx {
			cmds = append(cmds, b.Arbitrary(cmd...).Build())
		}
		cmds = append(cmds, b.Arbitrary("EXEC").Args(p.conds...).Build())
	}
	if p.aof != nil {
		local, replicas := strconv.Itoa(p.aof.local), strconv.Itoa(p.aof.replicas)
		ms := strconv.FormatInt(p.aof.timeout.Milliseconds(), 10)
		cmds = append(cmds, b.Arbitrary("WAITAOF", local, replicas, ms).Build())
	}
	return cmds
}

// reply is what a send read back.
type reply struct {
	class class

	// pre holds the answers of the pipeline's pre commands, in order, for classDone, classDiscarded and classPartial.
	pre []valkeygo.ValkeyResult

	// exec holds EXEC's array for classDone; nil when the pipeline held no transaction.
	exec []valkeygo.ValkeyMessage

	// aofLocal and aofReplicas are WAITAOF's counts for classDone with a barrier; aofErr is set, and the counts are 0,
	// when the server refused WAITAOF, as it does without AOF, or answered other than two counts.
	aofLocal    int64
	aofReplicas int64
	aofErr      error
}

// writer holds one connection of a client, dedicated to it for its life: every command of a send goes over that
// connection, and no other caller's command is pipelined into it. A writer never resends. Once a send has handed its
// pipeline over and lost a reply, or EXEC ran it in part, the writer is poisoned: it closes its connection and answers
// every later send errNotSent with errBroken, without sending, and it never takes another connection under the same
// handle. Its methods may be called from several goroutines, and run one at a time.
type writer struct {
	c  *client
	dc valkeygo.DedicatedClient

	// id is the CLIENT ID of the writer's connection, read when it was dedicated.
	id int64

	// mu serialises the methods; err is the cause that poisoned the writer, nil while it is sound.
	mu     sync.Mutex
	err    error
	closed bool
}

// openWriter dedicates one connection of c to a new writer and reads the connection's CLIENT ID, waiting at most
// the client's bound.
func (c *client) openWriter(ctx context.Context) (*writer, error) {
	dc, _ := c.vk.Dedicate()
	ictx, cancel := context.WithTimeout(ctx, c.bound)
	defer cancel()
	id, err := dc.Do(ictx, dc.B().Arbitrary("CLIENT", "ID").Build()).AsInt64()
	if err != nil {
		dc.Close()
		return nil, fmt.Errorf("valkey: CLIENT ID of the writer's connection: %w", err)
	}
	return &writer{c: c, dc: dc, id: id}, nil
}

// send hands p over to the writer's connection as one pipeline and reads every reply. The caller's ctx is read until
// the hand-over only: a ctx done before it answers classNotSent with ctx's error, and nothing is sent. Once handed
// over, the replies are awaited for the client's bound whatever ctx says, so that a cancel never turns an answer of
// the server into a guess. The error of every class but classDone matches the class's sentinel.
func (w *writer) send(ctx context.Context, p pipeline) (reply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.closed:
		return reply{class: classNotSent}, w.end(classNotSent, errClosed)
	case w.err != nil:
		return reply{class: classNotSent}, w.end(classNotSent, &wrapped{errBroken, w.err})
	}
	if bad := p.check(w.c.bound); bad != nil {
		return reply{class: classNotSent}, w.end(classNotSent, bad)
	}
	if err := ctx.Err(); err != nil {
		return reply{class: classNotSent}, w.end(classNotSent, err)
	}
	cmds := p.commands(w.dc.B())
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.c.bound)
	defer cancel()
	res := w.dc.DoMulti(bctx, cmds...)
	if err := transportErr(res); err != nil {
		return reply{class: classLost}, w.end(classLost, err)
	}
	r := reply{class: classDone, pre: res[:len(p.pre)]}
	if p.commit() {
		multi := len(p.pre)
		if ok, err := res[multi].ToString(); err != nil || ok != "OK" {
			return reply{class: classLost}, w.end(classLost, fmt.Errorf("valkey: MULTI answered %q, %v", ok, err))
		}
		m, _ := res[multi+1+len(p.tx)].ToMessage() // execClass reads EXEC's error answers from m
		c, cause := execClass(&m)
		if c != classDone {
			r.class = c
			return r, w.end(c, cause)
		}
		r.exec, _ = m.ToArray() // execClass read m as an array
	}
	if p.aof != nil {
		counts, err := res[len(res)-1].AsIntSlice()
		switch {
		case err != nil:
			r.aofErr = err
		case len(counts) != 2:
			r.aofErr = fmt.Errorf("valkey: WAITAOF answered %d counts, want 2", len(counts))
		default:
			r.aofLocal, r.aofReplicas = counts[0], counts[1]
		}
	}
	return r, nil
}

// transportErr returns the first error of res that is not an answer of the server: a write or a read that failed,
// the bound passed, or a closed connection.
func transportErr(res []valkeygo.ValkeyResult) error {
	for i := range res {
		if err := res[i].NonValkeyError(); err != nil {
			return err
		}
	}
	return nil
}

// execClass reads EXEC's answer m. Null (a condition of EXEC failed, or a watched key changed) and EXECABORT (a
// command was refused while queued) discard the transaction; another error answer leaves its fate unknown, as a lost
// reply does; an array ran it, in full unless an element is an error.
func execClass(m *valkeygo.ValkeyMessage) (class, error) {
	if m.IsNil() {
		return classDiscarded, errNull
	}
	if e, ok := valkeygo.IsValkeyErr(m.Error()); ok {
		if strings.HasPrefix(e.Error(), "EXECABORT") {
			return classDiscarded, e
		}
		return classLost, e
	}
	elems, err := m.ToArray()
	if err != nil {
		return classLost, err
	}
	for i := range elems {
		if e, ok := valkeygo.IsValkeyErr(elems[i].Error()); ok {
			return classPartial, fmt.Errorf("valkey: EXEC element %d: %w", i, e)
		}
	}
	return classDone, nil
}

// end returns the error of a send of class c, which wraps c's sentinel and cause, and poisons the writer for the
// classes that leave the server's state unknown to it.
func (w *writer) end(c class, cause error) error {
	switch c {
	case classNotSent:
		return &wrapped{errNotSent, cause}
	case classDiscarded:
		return &wrapped{errDiscarded, cause}
	case classPartial:
		w.poison(cause)
		return &wrapped{errPartial, cause}
	}
	w.poison(cause)
	return &wrapped{errUnconfirmed, cause}
}

// poison closes the writer's connection for good, so that no command is sent on it again, and keeps cause: every
// later send answers errNotSent with errBroken, without sending.
func (w *writer) poison(cause error) {
	w.dc.Close()
	w.err = cause
}

// close ends the writer and closes its connection; a later send answers errNotSent with errClosed. A second close does
// nothing.
func (w *writer) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	if w.err == nil {
		w.dc.Close()
	}
}
