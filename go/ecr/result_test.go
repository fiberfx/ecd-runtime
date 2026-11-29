package ecr_test

import (
	"reflect"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestResultLog holds criterion A5 of story 47 on the SQLite store: given a flush of three deeds whose second the store
// refuses, Result.Committed is what Store.Log returns for the flush's seq, the first and third deeds with their ord,
// trace id, span id and ops, and holds no refused deed. A flush that commits nothing carries none.
func TestResultLog(t *testing.T) {
	h := mustOpen(t, options(t))
	var bufs []*ecr.Buffer
	for _, name := range []string{"a", "b", "c"} {
		b, err := h.Register(0, name)
		if err != nil {
			t.Fatalf("Register(%q): %v", name, err)
		}
		bufs = append(bufs, b)
	}
	trace, err := ecr.ParseTraceID(traceText)
	if err != nil {
		t.Fatal(err)
	}
	span, err := ecr.ParseSpanID(spanText)
	if err != nil {
		t.Fatal(err)
	}
	ghost, err := ecr.FromParts(sysTst, kindAll.Kind, startMs, 9, 1)
	if err != nil {
		t.Fatal(err)
	}
	a := bufs[0].Spawn(kindAll)
	bufs[0].Set(a, cidOne, []byte("aaaaaaaa"))
	bufs[1].Set(ecr.Of(ghost), cidOne, []byte("bbbbbbbb")) // the store holds no such entity: Refused
	bufs[2].SetSpan(trace, span)
	c := bufs[2].Spawn(kindAll)
	bufs[2].Set(c, cidOne, []byte("cccccccc"))
	bufs[2].Unset(c, cidOne)
	res, err := h.Flush(bg)
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	want := []ecr.Outcome{ecr.Committed, ecr.Refused, ecr.Committed}
	if !reflect.DeepEqual(res.Outcomes, want) || res.Seq != 1 {
		t.Fatalf("Flush: Seq %d, outcomes %v; want 1 and %v", res.Seq, res.Outcomes, want)
	}
	seqs, logs := logged(t, h, res.Seq-1)
	for _, s := range seqs {
		if s != res.Seq {
			t.Fatalf("Log holds a deed at seq %d; want only seq %d", s, res.Seq)
		}
	}
	if len(logs) != 2 || !reflect.DeepEqual(res.Committed, logs) {
		t.Errorf("Result.Committed is %+v; want what Log returns for seq %d, %+v", res.Committed, res.Seq, logs)
	}
	for _, d := range res.Committed {
		if d.ID == res.Deeds[1] {
			t.Errorf("Result.Committed holds the refused deed %v", d.ID)
		}
	}

	bufs[1].Set(ecr.Of(ghost), cidOne, []byte("bbbbbbbb"))
	if res, err := h.Flush(bg); err != nil || res.Seq != 0 || res.Committed != nil {
		t.Errorf("a flush whose one deed was refused: Seq %d, Committed %v, %v; want 0, nil and nil", res.Seq,
			res.Committed, err)
	}
}
