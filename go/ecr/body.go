package ecr

import "github.com/fiberfx/ecd-runtime/go/ecd"

// The body of a component: a value of any length up to its cap that the owner store holds whole and that no engine
// holds. Store.Body reads it by entity and component at the store's seq; generated code in ecr mode reads it through a
// BodyReader, and the Store of a Host is one.

// BodyReader is ecd.BodyReader: a store that answers the stored value of one component of one entity, whole.
type BodyReader = ecd.BodyReader

// Body is ecd.Body, the Form of a body: its Size is its cap, and an engine keeps its presence only, as a tag's.
const Body = ecd.Body

var _ BodyReader = (*Store)(nil)
