package lesson

import (
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestCodeConst is R31-10 in the facade mode (audit B5): System and each kind code are typed constants equal to
// ecr.MustCode, which is eid.MustCode, of their name, and the kinds are built of them.
func TestCodeConst(t *testing.T) {
	const system, ech, drf ecr.Code = System, CodeEch, CodeDrf // constants, or this does not compile
	for _, c := range []struct {
		name string
		got  ecr.Code
	}{{"lsn", system}, {"ech", ech}, {"drf", drf}} {
		if want := ecr.MustCode(c.name); c.got != want {
			t.Errorf("the constant of %q = %#04x, want %#04x", c.name, uint16(c.got), uint16(want))
		}
	}
	if k := KindEch; k.System != ecr.MustCode("lsn") || k.Kind != ecr.MustCode("ech") {
		t.Errorf("KindEch = %+v, want the system lsn and the kind ech", k)
	}
}
