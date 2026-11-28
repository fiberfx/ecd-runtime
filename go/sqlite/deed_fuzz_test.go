package sqlite

import (
	"bytes"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// FuzzDecodeDeed holds the round trip of a stored deed: decodeDeed never panics, whatever it reads, and a deed that it
// decodes gives back what was stored: encodeBody of its ops is the body, byte for byte, and its eid, ord, trace id and
// span id are the stored ones, a NULL trace id or span id read as the zero value. The seeds are bodies of encodeBody,
// one cut inside an op, one whose value length runs past its end and one with an ord below 0.
func FuzzDecodeDeed(f *testing.F) {
	id := eid.ID{0x80, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	trace := bytes.Repeat([]byte{0xab}, 16)
	span := bytes.Repeat([]byte{0xcd}, 8)
	body := encodeBody([]ecd.Op{
		{Code: ecd.OpSpawn, Entity: id},
		{Code: ecd.OpSet, Entity: id, CID: 1, Value: []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		{Code: ecd.OpSet, Entity: id, CID: 2},
		{Code: ecd.OpUnset, Entity: id, CID: 1},
		{Code: ecd.OpDestroy, Entity: id},
	})
	f.Add(id[:], int64(0), trace, span, body)
	f.Add(id[:], int64(7), []byte(nil), []byte(nil), []byte{})
	f.Add(id[:], int64(1), trace, []byte(nil), body[:opHead+3])
	long := bytes.Clone(body[:opHead])
	long[opHead-1] = 0xff
	f.Add(id[:], int64(0), []byte(nil), span, long)
	f.Add(id[:], int64(-1), trace, span, body)
	f.Fuzz(func(t *testing.T, id []byte, ord int64, trace, span, body []byte) {
		d, err := decodeDeed(id, ord, trace, span, body)
		if err != nil {
			return
		}
		if got := encodeBody(d.Ops); !bytes.Equal(got, body) {
			t.Fatalf("encodeBody of the decoded ops = %x; want the body %x", got, body)
		}
		if !bytes.Equal(d.ID[:], id) || int64(d.Ord) != ord {
			t.Fatalf("decoded eid %x, ord %d; want %x and %d", d.ID[:], d.Ord, id, ord)
		}
		if (trace == nil) != d.TraceID.IsZero() || trace != nil && !bytes.Equal(d.TraceID.Bytes(), trace) {
			t.Fatalf("decoded trace id %v; want the stored %x", d.TraceID, trace)
		}
		if (span == nil) != d.SpanID.IsZero() || span != nil && !bytes.Equal(d.SpanID.Bytes(), span) {
			t.Fatalf("decoded span id %v; want the stored %x", d.SpanID, span)
		}
	})
}
