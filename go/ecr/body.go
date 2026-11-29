package ecr

import "github.com/fiberfx/ecd-runtime/go/ecd"

// The body of a component: a value of any length up to its cap that the owner store holds whole and that no engine
// holds. A View's Body reads it by entity and component at the view's seq; generated code in ecr mode reads it
// through a *View, inside Store.View or Reader.View.

// Body is ecd.Body, the Form of a body: its Size is its cap, and an engine keeps its presence only, as a tag's.
const Body = ecd.Body
