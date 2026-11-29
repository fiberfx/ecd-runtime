package ecd_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// codecHead is the length of an op in a deed body before its value, spelled out: code, entity, CID and value length.
const codecHead = 1 + 16 + 2 + 4

// codecID is the entity of the codec's tests.
var codecID = eid.ID{0x80, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}

// codecOps is the deed of go/sqlite's FuzzDecodeDeed seed: a spawn, a set with a value, a set of a tag, an unset and
// a destroy.
func codecOps() []ecd.Op {
	return []ecd.Op{
		{Code: ecd.OpSpawn, Entity: codecID},
		{Code: ecd.OpSet, Entity: codecID, CID: 1, Value: []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		{Code: ecd.OpSet, Entity: codecID, CID: 2},
		{Code: ecd.OpUnset, Entity: codecID, CID: 1},
		{Code: ecd.OpDestroy, Entity: codecID},
	}
}

// TestDeedCodec holds the deed codec that go/sqlite stores: the bytes of AppendOps, its round trip through DecodeOps,
// values that alias the body with their capacity capped, and the malformed bodies that DecodeOps refuses with ErrDeed.
func TestDeedCodec(t *testing.T) {
	t.Run("bytes", func(t *testing.T) {
		ops := []ecd.Op{
			{Code: ecd.OpSpawn, Entity: codecID},
			{Code: ecd.OpSet, Entity: codecID, CID: 0x0102, Value: []byte{0xaa, 0xbb}},
		}
		var want []byte
		want = append(want, 0x01)
		want = append(want, codecID[:]...)
		want = append(want, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00)
		want = append(want, 0x02)
		want = append(want, codecID[:]...)
		want = append(want, 0x01, 0x02, 0x00, 0x00, 0x00, 0x02, 0xaa, 0xbb)
		if got := ecd.AppendOps(nil, ops); !bytes.Equal(got, want) {
			t.Errorf("AppendOps = %x; want %x", got, want)
		}
		if got := ecd.AppendOps([]byte("pre"), ops); !bytes.Equal(got, append([]byte("pre"), want...)) {
			t.Errorf("AppendOps after a prefix = %x; want the prefix, then %x", got, want)
		}
		if got := ecd.AppendOps([]byte{}, nil); got == nil || len(got) != 0 {
			t.Errorf("AppendOps of no op onto an empty slice = %#v; want an empty slice that is not nil", got)
		}
	})
	t.Run("round trip", func(t *testing.T) {
		ops := codecOps()
		body := ecd.AppendOps(nil, ops)
		got, err := ecd.DecodeOps(body)
		if err != nil {
			t.Fatalf("DecodeOps: %v", err)
		}
		if len(got) != len(ops) {
			t.Fatalf("DecodeOps = %d ops; want %d", len(got), len(ops))
		}
		for i := range ops {
			g, w := got[i], ops[i]
			if g.Code != w.Code || g.Entity != w.Entity || g.CID != w.CID || !bytes.Equal(g.Value, w.Value) {
				t.Errorf("op %d = %+v; want %+v", i, g, w)
			}
			if len(g.Value) == 0 && g.Value != nil {
				t.Errorf("op %d: a value of length 0 decoded as %#v; want nil", i, g.Value)
			}
		}
		if got, err := ecd.DecodeOps(nil); err != nil || got != nil {
			t.Errorf("DecodeOps of an empty body = %v, %v; want no op and nil", got, err)
		}
	})
	t.Run("values alias the body", func(t *testing.T) {
		body := ecd.AppendOps(nil, codecOps())
		got, err := ecd.DecodeOps(body)
		if err != nil {
			t.Fatalf("DecodeOps: %v", err)
		}
		v := got[1].Value
		if cap(v) != len(v) {
			t.Errorf("the value's capacity is %d; want its length %d", cap(v), len(v))
		}
		body[2*codecHead] ^= 0xff // the first byte of the second op's value
		if v[0] != 1^0xff {
			t.Errorf("after a change to the body the value reads %x; want it to alias the body", v)
		}
		next := slices.Clone(body[2*codecHead+8:])
		_ = append(v, 0xee)
		if !bytes.Equal(body[2*codecHead+8:], next) {
			t.Errorf("an append to a decoded value wrote into the body")
		}
	})
	t.Run("malformed", func(t *testing.T) {
		body := ecd.AppendOps(nil, codecOps())
		long := bytes.Clone(body[:codecHead])
		long[codecHead-1] = 0xff
		for _, c := range []struct {
			name string
			body []byte
		}{
			{"inside the head of the first op", body[:1]},
			{"inside an op", body[:codecHead+3]},
			{"inside a value", body[:2*codecHead+3]},
			{"a value length past the end", long},
		} {
			ops, err := ecd.DecodeOps(c.body)
			if !errors.Is(err, ecd.ErrDeed) || ops != nil {
				t.Errorf("%s: DecodeOps = %v, %v; want no op and an error matching ErrDeed", c.name, ops, err)
			}
		}
		if ecd.ErrDeed.Error() != "ecd: malformed deed body" {
			t.Errorf("ErrDeed = %q; want \"ecd: malformed deed body\"", ecd.ErrDeed.Error())
		}
	})
}

// FuzzDecodeOps holds the round trip of a deed body: DecodeOps never panics, whatever it reads; an error it answers
// matches ErrDeed; and the ops it decodes give back the body through AppendOps, byte for byte. The seeds are those of
// go/sqlite's FuzzDecodeDeed: a body of five ops, an empty body, one cut inside an op and one whose value length runs
// past its end.
func FuzzDecodeOps(f *testing.F) {
	body := ecd.AppendOps(nil, codecOps())
	f.Add(body)
	f.Add([]byte{})
	f.Add(body[:codecHead+3])
	long := bytes.Clone(body[:codecHead])
	long[codecHead-1] = 0xff
	f.Add(long)
	f.Fuzz(func(t *testing.T, body []byte) {
		ops, err := ecd.DecodeOps(body)
		if err != nil {
			if !errors.Is(err, ecd.ErrDeed) {
				t.Fatalf("DecodeOps error %v does not match ErrDeed", err)
			}
			return
		}
		if got := ecd.AppendOps(nil, ops); !bytes.Equal(got, body) {
			t.Fatalf("AppendOps of the decoded ops = %x; want the body %x", got, body)
		}
	})
}
