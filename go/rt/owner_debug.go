//go:build ecrdebug

package rt

import (
	"bytes"
	"fmt"
	"runtime"
	"strconv"
	"sync/atomic"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// owner is the owner check of a Runtime in a build with the tag ecrdebug: the id of the goroutine of the first Flush,
// 0 until that call. Go gives a goroutine no id that a program reads, so the check reads it from the first line of the
// goroutine's stack trace, "goroutine N [...]"; it is a debug check and costs a stack trace per call. It tells
// goroutines apart, not overlapping calls, so a Runtime handed on to another goroutine is refused there too.
type owner struct {
	g atomic.Uint64
}

// claim makes the calling goroutine the owner when there is none, and answers nil on the owner and an error that
// matches ecd.ErrOwner, naming call and both goroutines, on any other goroutine.
func (o *owner) claim(call string) error {
	g := goid()
	if o.g.CompareAndSwap(0, g) {
		return nil
	}
	return o.on(call, g)
}

// check answers nil before the first Flush and on the owner, and an error that matches ecd.ErrOwner, naming call and
// both goroutines, on any other goroutine.
func (o *owner) check(call string) error {
	if o.g.Load() == 0 {
		return nil
	}
	return o.on(call, goid())
}

// on answers nil when g is the owner and an error that matches ecd.ErrOwner otherwise.
func (o *owner) on(call string, g uint64) error {
	if own := o.g.Load(); own != g {
		return fmt.Errorf("rt: %s on goroutine %d, the owner is goroutine %d: %w", call, g, own, ecd.ErrOwner)
	}
	return nil
}

// goid returns the id of the calling goroutine, read from the first line of its stack trace, or a panic when the
// line does not have the form that the runtime has always written.
func goid() uint64 {
	var buf [64]byte
	line := buf[:runtime.Stack(buf[:], false)]
	b, ok := bytes.CutPrefix(line, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); ok && i > 0 {
		if g, err := strconv.ParseUint(string(b[:i]), 10, 64); err == nil {
			return g
		}
	}
	panic("rt: the stack trace does not begin with the goroutine id: " + strconv.Quote(string(line)))
}
