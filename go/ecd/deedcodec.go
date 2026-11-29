package ecd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// ErrDeed is matched by DecodeOps of a body that ends inside an op or holds a value length past its end.
var ErrDeed = errors.New("ecd: malformed deed body")

// opHead is the length of an op in a deed body before its value: code, entity, CID and value length.
const opHead = 1 + 16 + 2 + 4

// AppendOps appends the body of a deed with ops to dst and returns the extended slice. The body is, for each op in
// list order, its code (1 byte), its entity (16 bytes), its CID (2 bytes, big-endian), its value's length (4 bytes,
// big-endian) and the value. A deed with no op has a body of length 0, so AppendOps appends nothing; a store that
// binds a nil slice as NULL passes a dst that is not nil. AppendOps keeps neither ops nor any Op.Value.
func AppendOps(dst []byte, ops []Op) []byte {
	n := 0
	for i := range ops {
		n += opHead + len(ops[i].Value)
	}
	dst = slices.Grow(dst, n)
	for i := range ops {
		op := &ops[i]
		dst = append(dst, byte(op.Code))
		dst = append(dst, op.Entity[:]...)
		dst = binary.BigEndian.AppendUint16(dst, uint16(op.CID))
		dst = binary.BigEndian.AppendUint32(dst, uint32(len(op.Value)))
		dst = append(dst, op.Value...)
	}
	return dst
}

// DecodeOps rebuilds the ops of a deed from its body, the encoding of AppendOps. A value of length 0 decodes as nil;
// any other value aliases body, with a capacity equal to its length, so an append to it never writes into body. A
// body of length 0 decodes as no op. A body that ends inside an op and a value length past the body's end are each
// an error that matches ErrDeed and names the byte offset of the op.
func DecodeOps(body []byte) ([]Op, error) {
	var ops []Op
	for b := body; len(b) > 0; {
		at := len(body) - len(b)
		if len(b) < opHead {
			return nil, fmt.Errorf("%w: ends inside the op at byte %d", ErrDeed, at)
		}
		op := Op{Code: OpCode(b[0])}
		copy(op.Entity[:], b[1:17])
		op.CID = CID(binary.BigEndian.Uint16(b[17:19]))
		n := binary.BigEndian.Uint32(b[19:opHead])
		b = b[opHead:]
		if uint64(n) > uint64(len(b)) {
			return nil, fmt.Errorf("%w: the op at byte %d has a value of %d bytes past its end", ErrDeed, at, n)
		}
		if n > 0 {
			op.Value = b[:n:n]
		}
		b = b[n:]
		ops = append(ops, op)
	}
	return ops, nil
}
