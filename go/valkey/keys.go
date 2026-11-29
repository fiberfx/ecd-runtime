package valkey

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// The store's key layout, the one place that names a key. Every key of one store is under the prefix
// "ecr:{<inst>}:", whose hash tag keeps them in one slot, <inst> being the 32 hex characters of the instance drawn at
// Create; the one key outside it is the name pointer "ecr:name:<name>", which holds <inst>. An eid in a key name is
// its 32 lower-case hex characters; an eid as a member or a field is its 16 bytes, so that ZRANGEBYLEX's memcmp order
// is eid order. Integers inside values and fields are big-endian; a seq that EXEC compares with IFEQ is decimal text.

// metaFormat is the value of meta's field format that this edition writes, and the only one Open admits.
const metaFormat = "ecr-valkey/1"

// The fields of the meta hash: the format, the time of the create in Unix milliseconds, and the class, as
// store.Class's String names it.
const (
	metaFieldFormat  = "format"
	metaFieldCreated = "created"
	metaFieldClass   = "class"
)

// The fields of the id hash: the store id and the lineage, 16 bytes each.
const (
	idFieldStore   = "store"
	idFieldLineage = "lineage"
)

// The fields of a log entry: the deed's eid (16 bytes), its trace id (16 bytes) and span id (8 bytes), the commit
// time in Unix milliseconds (decimal), and its body (ecd.AppendOps).
const (
	logFieldEID   = "eid"
	logFieldTrace = "trace"
	logFieldSpan  = "span"
	logFieldMS    = "ms"
	logFieldBody  = "body"
)

// The causes of a lineage row of hist.
const (
	causeCreate  = "create"
	causeRebuild = "rebuild"
)

// namePrefix is the prefix of every name pointer.
const namePrefix = "ecr:name:"

// nameKey is the name pointer of the store named name: a string holding the store's <inst>.
func nameKey(name string) string { return namePrefix + name }

// instLen is the length of an <inst>: 32 lower-case hex characters, 16 bytes.
const instLen = 32

// validInst reports whether inst is 32 lower-case hex characters, as Create draws them.
func validInst(inst string) bool {
	if len(inst) != instLen {
		return false
	}
	for i := 0; i < len(inst); i++ {
		if c := inst[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// keys names the keys of one store instance.
type keys struct {
	p string // "ecr:{<inst>}:"
}

// keysOf answers the keys of the instance inst.
func keysOf(inst string) keys { return keys{p: "ecr:{" + inst + "}:"} }

// prefix answers "ecr:{<inst>}:", the prefix of every key of the instance.
func (k keys) prefix() string { return k.p }

// meta is a hash: format (metaFormat), created and class.
func (k keys) meta() string { return k.p + "meta" }

// id is a hash: the store id and the lineage, 16 bytes each.
func (k keys) id() string { return k.p + "id" }

// hist is a list of lineage rows (histRow): lineage, parent, fork seq, cause, ms.
func (k keys) hist() string { return k.p + "hist" }

// cat is a string: the catalog record (encodeCatalog).
func (k keys) cat() string { return k.p + "cat" }

// own is a string: the owner's token, 32 hex characters, set with NX and PX.
func (k keys) own() string { return k.p + "own" }

// seq is a string: the store's seq in decimal (seqText), 0 at Create.
func (k keys) seq() string { return k.p + "seq" }

// vgen is a string: a counter that every view registration INCRs, 0 at Create.
func (k keys) vgen() string { return k.p + "vgen" }

// views is a zset: a view's token to the seq it reads at.
func (k keys) views() string { return k.p + "views" }

// viewx is a hash: a view's token to its lease's expiry in Unix milliseconds.
func (k keys) viewx() string { return k.p + "viewx" }

// log is a stream: one entry per committed deed, id logID(seq, ord), fields logField*.
func (k keys) log() string { return k.p + "log" }

// deeds is a hash: a committed deed's eid (16 bytes) to its seq and ord (deedValue).
func (k keys) deeds() string { return k.p + "deeds" }

// entity is a string: the born seq and gone seq of the entity id (entityValue).
func (k keys) entity(id [16]byte) string { return k.p + "e:" + hex.EncodeToString(id[:]) }

// kind is a zset: the eids (16 bytes, score 0) of the kind.
func (k keys) kind(kd ecd.Kind) string { return k.p + "k:" + kindText(kd) }

// holders is a zset: the eids (16 bytes, score 0) of the kind that ever held the component cid.
func (k keys) holders(kd ecd.Kind, cid ecd.CID) string {
	return k.p + "x:" + kindText(kd) + ":" + strconv.FormatUint(uint64(cid), 10)
}

// value is a hash: a component's CID (cidField) to its current version (versionValue at the seq it was written).
func (k keys) value(id [16]byte) string { return k.p + "v:" + hex.EncodeToString(id[:]) }

// old is a hash: a CID and the seq a version was written at (oldField) to the superseded version (versionValue at
// the seq it was superseded).
func (k keys) old(id [16]byte) string { return k.p + "o:" + hex.EncodeToString(id[:]) }

// superseded is a set: the members "<eid hex>:<oldField>" of the o: fields superseded at seq s, for collection.
func (k keys) superseded(s uint64) string { return k.p + "g:" + seqText(s) }

// kindText is a kind in a key name: its system and its kind, 4 lower-case hex characters each, separated by a dot.
func kindText(kd ecd.Kind) string {
	var b [4]byte
	binary.BigEndian.PutUint16(b[0:2], uint16(kd.System))
	binary.BigEndian.PutUint16(b[2:4], uint16(kd.Kind))
	h := hex.EncodeToString(b[:])
	return h[:4] + "." + h[4:]
}

// seqText is a seq as seq, vgen and IFEQ hold it: decimal text.
func seqText(s uint64) string { return strconv.FormatUint(s, 10) }

// parseSeq reads a seq or a counter that seqText wrote; "" (an absent key) is an error.
func parseSeq(v string) (uint64, error) {
	s, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, errors.New("valkey: not a seq: " + strconv.Quote(v))
	}
	return s, nil
}

// logID is the stream id of the deed of ord in the commit of seq: "<seq>-<ord>".
func logID(s uint64, ord uint32) string {
	return seqText(s) + "-" + strconv.FormatUint(uint64(ord), 10)
}

// parseLogID reads an id that logID wrote.
func parseLogID(v string) (s uint64, ord uint32, ok bool) {
	a, b, found := strings.Cut(v, "-")
	if !found {
		return 0, 0, false
	}
	s, err := strconv.ParseUint(a, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	o, err := strconv.ParseUint(b, 10, 32)
	if err != nil {
		return 0, 0, false
	}
	return s, uint32(o), true
}

// entityValue is the value of an entity key: its born seq and its gone seq, 8 bytes each, gone 0 while it is alive.
// An entity is alive at seq S when born <= S and (gone == 0 or gone > S).
func entityValue(born, gone uint64) string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[0:8], born)
	binary.BigEndian.PutUint64(b[8:16], gone)
	return string(b[:])
}

// parseEntity reads a value that entityValue wrote; ok is false for any other length.
func parseEntity(v string) (born, gone uint64, ok bool) {
	if len(v) != 16 {
		return 0, 0, false
	}
	return binary.BigEndian.Uint64([]byte(v[0:8])), binary.BigEndian.Uint64([]byte(v[8:16])), true
}

// deedValue is the value of a deed's field in deeds: its seq (8 bytes) and its ord (4 bytes).
func deedValue(s uint64, ord uint32) string {
	var b [12]byte
	binary.BigEndian.PutUint64(b[0:8], s)
	binary.BigEndian.PutUint32(b[8:12], ord)
	return string(b[:])
}

// parseDeed reads a value that deedValue wrote; ok is false for any other length.
func parseDeed(v string) (s uint64, ord uint32, ok bool) {
	if len(v) != 12 {
		return 0, 0, false
	}
	return binary.BigEndian.Uint64([]byte(v[0:8])), binary.BigEndian.Uint32([]byte(v[8:12])), true
}

// cidField is a component's field in a value hash: its CID, 2 bytes.
func cidField(cid ecd.CID) string {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], uint16(cid))
	return string(b[:])
}

// oldField is a superseded version's field in an old hash: its CID (2 bytes) and the seq it was written at (8).
func oldField(cid ecd.CID, written uint64) string {
	var b [10]byte
	binary.BigEndian.PutUint16(b[0:2], uint16(cid))
	binary.BigEndian.PutUint64(b[2:10], written)
	return string(b[:])
}

// parseOldField reads a field that oldField wrote; ok is false for any other length.
func parseOldField(f string) (cid ecd.CID, written uint64, ok bool) {
	if len(f) != 10 {
		return 0, 0, false
	}
	return ecd.CID(binary.BigEndian.Uint16([]byte(f[0:2]))), binary.BigEndian.Uint64([]byte(f[2:10])), true
}

// versionValue is a version of a component: a seq (8 bytes: written-at in value, superseded-at in old), a present
// flag (1 byte, 1 for a set and 0 for an unset) and the value's bytes.
func versionValue(s uint64, present bool, value []byte) string {
	b := make([]byte, 9, 9+len(value))
	binary.BigEndian.PutUint64(b[0:8], s)
	if present {
		b[8] = 1
	}
	return string(append(b, value...))
}

// parseVersion reads a value that versionValue wrote; ok is false when it is shorter than 9 bytes or its flag is
// neither 0 nor 1. value is a substring of v.
func parseVersion(v string) (s uint64, present bool, value string, ok bool) {
	if len(v) < 9 || v[8] > 1 {
		return 0, false, "", false
	}
	return binary.BigEndian.Uint64([]byte(v[0:8])), v[8] == 1, v[9:], true
}
