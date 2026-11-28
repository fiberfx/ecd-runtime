package ecr

import (
	"fmt"
	"strings"
)

// ParseTraceparent parses a W3C traceparent header, "00-<trace id>-<span id>-<flags>", into the trace id and the span
// id that ParseTraceID and ParseSpanID return for its second and third fields; a Buffer's Span takes both. The header
// has exactly four fields, separated by "-": a version of two lowercase hex characters that is not "ff", the trace id,
// the span id and flags of two lowercase hex characters, which it checks and does not return. Any refusal returns the
// zero ids and an error: one that matches ErrSpanID when the span id is refused, and ErrTraceID for every other fault,
// a wrong field count, a refused version or flags among them. A tracestate header is not parsed.
func ParseTraceparent(s string) (TraceID, SpanID, error) {
	f := strings.Split(s, "-")
	if len(f) != 4 {
		return TraceID{}, SpanID{}, fmt.Errorf("ecr: traceparent: %d fields, want 4: %w", len(f), ErrTraceID)
	}
	if !hex2(f[0]) || f[0] == "ff" {
		return TraceID{}, SpanID{}, fmt.Errorf("ecr: traceparent: version %q: %w", f[0], ErrTraceID)
	}
	if !hex2(f[3]) {
		return TraceID{}, SpanID{}, fmt.Errorf("ecr: traceparent: flags %q: %w", f[3], ErrTraceID)
	}
	t, err := ParseTraceID(f[1])
	if err != nil {
		return TraceID{}, SpanID{}, fmt.Errorf("ecr: traceparent: %w", err)
	}
	sp, err := ParseSpanID(f[2])
	if err != nil {
		return TraceID{}, SpanID{}, fmt.Errorf("ecr: traceparent: %w", err)
	}
	return t, sp, nil
}

// hex2 reports whether s is two lowercase hex characters.
func hex2(s string) bool {
	return len(s) == 2 && isHex(s[0]) && isHex(s[1])
}

// isHex reports whether c is a lowercase hex character.
func isHex(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' }
