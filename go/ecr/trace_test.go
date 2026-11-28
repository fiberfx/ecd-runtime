package ecr_test

import (
	"errors"
	"testing"

	"github.com/fiberfx/ecd-runtime/go/ecr"
)

// TestParseTraceparent holds criterion A4 of story 47: ParseTraceparent returns the ids that ParseTraceID and
// ParseSpanID return for the fields of the header, and refuses a wrong field count, a version that is ff or not two
// lowercase hex characters, flags that are not, and an id that those functions refuse, with the zero ids and an error
// that matches ErrSpanID for the span id and ErrTraceID for the others. A header of a version above 00 may go on
// after its flags with a "-" and more, as W3C Trace Context's versioning section and its test suite read it; one of
// version 00 may not, and flags followed by anything but a "-" are refused in every version.
func TestParseTraceparent(t *testing.T) {
	const good = "00-" + traceText + "-" + spanText + "-01"
	wantT, err := ecr.ParseTraceID(traceText)
	if err != nil {
		t.Fatal(err)
	}
	wantS, err := ecr.ParseSpanID(spanText)
	if err != nil {
		t.Fatal(err)
	}
	const future = "cc-" + traceText + "-" + spanText + "-01"
	for _, h := range []string{
		good, "00-" + traceText + "-" + spanText + "-00", "cc-" + traceText + "-" + spanText + "-ff",
		future + "-what-the-future-will-be-like", future + "-", "01-" + traceText + "-" + spanText + "-01-0a-b",
	} {
		tr, sp, err := ecr.ParseTraceparent(h)
		if err != nil || tr != wantT || sp != wantS {
			t.Errorf("ParseTraceparent(%q) = %v, %v, %v; want %v, %v and nil", h, tr, sp, err, wantT, wantS)
		}
	}
	for _, c := range []struct {
		name, h string
		want    error
	}{
		{"three fields", "00-" + traceText + "-" + spanText, ecr.ErrTraceID},
		{"five fields", good + "-00", ecr.ErrTraceID},
		{"empty", "", ecr.ErrTraceID},
		{"version ff", "ff-" + traceText + "-" + spanText + "-01", ecr.ErrTraceID},
		{"version of one character", "0-" + traceText + "-" + spanText + "-01", ecr.ErrTraceID},
		{"version upper case", "0A-" + traceText + "-" + spanText + "-01", ecr.ErrTraceID},
		{"flags of three characters", "00-" + traceText + "-" + spanText + "-001", ecr.ErrTraceID},
		{"flags not hex", "00-" + traceText + "-" + spanText + "-0g", ecr.ErrTraceID},
		{"trace id upper case", "00-4BF92F3577B34DA6A3CE929D0E0E4736-" + spanText + "-01", ecr.ErrTraceID},
		{"trace id zero", "00-00000000000000000000000000000000-" + spanText + "-01", ecr.ErrTraceID},
		{"trace id short", "00-" + traceText[1:] + "-" + spanText + "-01", ecr.ErrTraceID},
		{"span id zero", "00-" + traceText + "-0000000000000000-01", ecr.ErrSpanID},
		{"span id long", "00-" + traceText + "-" + spanText + "0-01", ecr.ErrSpanID},
		{"version 00 with more after the flags", good + "-what-the-future-will-be-like", ecr.ErrTraceID},
		{"version 00 with a dash after the flags", good + "-", ecr.ErrTraceID},
		{"version cc of three fields", "cc-" + traceText + "-" + spanText, ecr.ErrTraceID},
		{"version cc with no dash after the flags", future + ".what-the-future-will-be-like", ecr.ErrTraceID},
		{"version ff with more after the flags", "ff-" + traceText + "-" + spanText + "-01-more", ecr.ErrTraceID},
		{"version cc flags not hex", "cc-" + traceText + "-" + spanText + "-0g-more", ecr.ErrTraceID},
		{"version cc trace id short", "cc-" + traceText[1:] + "-" + spanText + "-01-more", ecr.ErrTraceID},
		{"version cc span id zero", "cc-" + traceText + "-0000000000000000-01-more", ecr.ErrSpanID},
	} {
		tr, sp, err := ecr.ParseTraceparent(c.h)
		if !errors.Is(err, c.want) || tr != (ecr.TraceID{}) || sp != (ecr.SpanID{}) {
			t.Errorf("%s: ParseTraceparent(%q) = %v, %v, %v; want the zero ids and an error that matches %q", c.name,
				c.h, tr, sp, err, c.want)
		}
	}
}
