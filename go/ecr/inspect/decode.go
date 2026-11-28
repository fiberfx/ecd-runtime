package inspect

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/internal/gen"
)

// field is one field of a component value as the catalog declares it, with its offset in the codec.
type field struct {
	name     string
	ft       gen.FieldType
	off, end int
}

// component is one component, tag or body of a catalog, ready to decode a stored value.
type component struct {
	cid    uint16
	name   string
	form   string // "component", "tag" or "body"
	typ    string // the type of a single-type component; empty for a component of fields
	fields []field
	size   int // codec bytes of a component; 0 for a tag and a body
}

// newComponent builds the decoder of c. Parse has checked every type, so ParseType does not fail here.
func newComponent(c gen.Component) (*component, error) {
	k := &component{cid: uint16(c.CID), name: c.Name, form: c.Form, typ: c.Type}
	if c.Form != "component" {
		return k, nil
	}
	if c.Type != "" {
		ft, err := gen.ParseType(c.Type)
		if err != nil {
			return nil, fmt.Errorf("component %s: %w", c.Name, err)
		}
		k.fields = []field{{ft: ft, end: ft.Size()}}
		k.size = ft.Size()
		return k, nil
	}
	for _, f := range c.Fields {
		ft, err := gen.ParseType(f.Type)
		if err != nil {
			return nil, fmt.Errorf("component %s: field %s: %w", c.Name, f.Name, err)
		}
		k.fields = append(k.fields, field{name: f.Name, ft: ft, off: k.size, end: k.size + ft.Size()})
		k.size += ft.Size()
	}
	return k, nil
}

// Field is one field of a decoded component value, in declared order.
type Field struct {
	Name  string
	Type  string
	Value any
}

// Fields is the value of a component of fields. Its JSON is an object whose keys are the field names in declared
// order.
type Fields []Field

// MarshalJSON writes the fields as one object, in declared order.
func (fs Fields) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fs {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(f.Name)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(f.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// value decodes the stored bytes v of k into c: a component's value by its field types (SQ-37: big-endian, packed,
// fields in declared order), a body's size and sha256 digest with its bytes when body is true, and a tag's presence.
// A value that does not decode keeps its bytes in Hex and the reason in Error.
func (k *component) value(v []byte, body bool) Value {
	c := Value{CID: k.cid, Name: k.name, Form: k.form, Type: k.typ, Size: len(v)}
	switch k.form {
	case "tag":
		if len(v) != 0 {
			c.Error, c.Hex = fmt.Sprintf("a tag holds %d bytes, want 0", len(v)), hex.EncodeToString(v)
		}
	case "body":
		sum := sha256.Sum256(v)
		c.SHA256 = hex.EncodeToString(sum[:])
		if body {
			if utf8.Valid(v) {
				s := string(v)
				c.Text = &s
			} else {
				s := base64.StdEncoding.EncodeToString(v)
				c.Base64 = &s
			}
		}
	default:
		x, err := k.decode(v)
		if err != nil {
			c.Error, c.Hex = err.Error(), hex.EncodeToString(v)
		} else {
			c.Value = x
		}
	}
	return c
}

// decode reads the codec bytes of a component: the one value of a single type, or Fields.
func (k *component) decode(v []byte) (any, error) {
	if len(v) != k.size {
		return nil, fmt.Errorf("%d bytes, want %d", len(v), k.size)
	}
	if k.typ != "" {
		return decodeField(k.fields[0].ft, v)
	}
	fs := make(Fields, len(k.fields))
	for i, f := range k.fields {
		x, err := decodeField(f.ft, v[f.off:f.end])
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", f.name, err)
		}
		fs[i] = Field{Name: f.name, Type: typeName(f.ft), Value: x}
	}
	return fs, nil
}

// typeName is the catalog's spelling of t.
func typeName(t gen.FieldType) string {
	if t.N != 0 {
		return t.Base + "[" + strconv.Itoa(t.N) + "]"
	}
	return t.Base
}

// decodeField reads one field of type t from b, which holds t.Size() bytes. An integer is a number; a float a
// number, or "NaN", "+Inf" or "-Inf", which JSON cannot hold as numbers; a bool true or false; an eid its text, or nil
// for the zero eid; bytes[N] lowercase hex; text[N] the text. A byte the codec does not write is refused.
func decodeField(t gen.FieldType, b []byte) (any, error) {
	switch t.Base {
	case "u8":
		return b[0], nil
	case "i8":
		return int8(b[0]), nil
	case "u16":
		return binary.BigEndian.Uint16(b), nil
	case "i16":
		return int16(binary.BigEndian.Uint16(b)), nil
	case "u32":
		return binary.BigEndian.Uint32(b), nil
	case "i32":
		return int32(binary.BigEndian.Uint32(b)), nil
	case "u64":
		return binary.BigEndian.Uint64(b), nil
	case "i64":
		return int64(binary.BigEndian.Uint64(b)), nil
	case "f32":
		return float(float64(math.Float32frombits(binary.BigEndian.Uint32(b))), 32), nil
	case "f64":
		return float(math.Float64frombits(binary.BigEndian.Uint64(b)), 64), nil
	case "bool":
		if b[0] > 1 {
			return nil, fmt.Errorf("bool byte 0x%02x, want 0 or 1", b[0])
		}
		return b[0] == 1, nil
	case "eid":
		if bytes.Equal(b, make([]byte, 16)) {
			return nil, nil
		}
		id, err := eid.FromBytes(b)
		if err != nil {
			return nil, fmt.Errorf("eid %x: %w", b, err)
		}
		return id.String(), nil
	case "bytes":
		return hex.EncodeToString(b), nil
	case "text":
		n := int(b[0])
		if n > t.N {
			return nil, fmt.Errorf("text length %d, at most %d", n, t.N)
		}
		for i := 1 + n; i < len(b); i++ {
			if b[i] != 0 {
				return nil, fmt.Errorf("text byte %d after the text is not zero", i)
			}
		}
		return string(b[1 : 1+n]), nil
	}
	return nil, fmt.Errorf("type %s is not a field type", t.Base)
}

// float is f as a JSON number of its shortest decimal at the given bits, or a string for a NaN or an infinity.
func float(f float64, bits int) any {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "+Inf"
	case math.IsInf(f, -1):
		return "-Inf"
	}
	return json.Number(strconv.FormatFloat(f, 'g', -1, bits))
}
