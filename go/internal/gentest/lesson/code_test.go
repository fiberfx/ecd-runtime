package lesson_test

import (
	"testing"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/internal/gentest/lesson"
)

// TestCodeConst is R31-10 in the core mode (audit B5): System and each kind code are typed constants equal to
// eid.MustCode of their name, and the kinds are built of them.
func TestCodeConst(t *testing.T) {
	const system, ech, drf eid.Code = lesson.System, lesson.CodeEch, lesson.CodeDrf // constants, or this does not compile
	for _, c := range []struct {
		name string
		got  eid.Code
	}{{"lsn", system}, {"ech", ech}, {"drf", drf}} {
		if want := eid.MustCode(c.name); c.got != want {
			t.Errorf("the constant of %q = %#04x, want %#04x", c.name, uint16(c.got), uint16(want))
		}
	}
	if k := lesson.KindEch; k.System != eid.MustCode("lsn") || k.Kind != eid.MustCode("ech") {
		t.Errorf("KindEch = %+v, want the system lsn and the kind ech", k)
	}
}
