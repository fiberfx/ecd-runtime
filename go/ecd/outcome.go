package ecd

import "strconv"

// Outcome is the store's answer for one deed.
type Outcome uint8

// The outcomes of a deed. Only a deed answered Committed reaches the engine.
const (
	Committed Outcome = iota + 1
	Conflict
	Refused
	Unknown
)

// String returns the name of the outcome in lower case, "committed", "conflict", "refused" or "unknown", and
// "outcome(N)" for a value N that names no outcome, 0 included.
func (o Outcome) String() string {
	switch o {
	case Committed:
		return "committed"
	case Conflict:
		return "conflict"
	case Refused:
		return "refused"
	case Unknown:
		return "unknown"
	}
	return "outcome(" + strconv.Itoa(int(o)) + ")"
}
