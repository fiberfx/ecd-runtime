package rt

import (
	"fmt"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// eidTyped reports whether def holds the 16 bytes of an eid: a component or an edge of Size 16 with no pointers. The
// catalog keeps no field types, so a component of 16 plain bytes is eid-typed as well.
func eidTyped(def ecd.ComponentDef) bool {
	return (def.Form == ecd.Component || def.Form == ecd.Edge) && def.Size == len(eid.ID{}) && !def.Pointers
}

// links is the resolve step for the SetRef records of b: it refuses, with an error that matches ErrRef and names the
// record and its component, the first SetRef in record order whose component is not an eid-typed component of the
// catalog, or whose target is the zero Ref, a placeholder that another buffer or an earlier flush of b issued, or an
// entity that a Destroy record of b names. It returns nil when every SetRef of b resolves.
func (x *index) links(b *Buffer) error {
	var gone map[Ref]bool // the entities that the Destroy records of b name
	for _, rec := range b.recs {
		if rec.code == ecd.OpDestroy {
			if gone == nil {
				gone = map[Ref]bool{}
			}
			gone[rec.ref] = true
		}
	}
	for i, rec := range b.recs {
		if !rec.link {
			continue
		}
		var fault string
		switch def, ok := x.comps[rec.cid]; {
		case !ok:
			fault = "not declared"
		case !eidTyped(def):
			fault = "not eid-typed"
		case rec.to.buf == nil && rec.to.id == (eid.ID{}):
			fault = "the target names no entity"
		case rec.to.buf != nil && (rec.to.buf != b || rec.to.epoch != b.epoch):
			fault = "the target is a placeholder of another buffer or of an earlier flush"
		case gone[rec.to]:
			fault = "the target is an entity that the buffer destroys"
		default:
			continue
		}
		return fmt.Errorf("rt: system %q record %d: component %d: %s: %w", b.name, i, rec.cid, fault, ErrRef)
	}
	return nil
}
