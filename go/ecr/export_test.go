package ecr

// EngineOf returns the whole engine of h, for the tests that call its Name or Apply, which the EngineReader of
// Host.Engine does not hold.
func EngineOf(h *Host) Engine { return h.engine }
