module github.com/fiberfx/ecd-runtime/go/valkey

go 1.27.4

require (
	github.com/fiberfx/ecd-runtime/go v0.11.0
	github.com/valkey-io/valkey-go v1.0.78
)

require (
	github.com/fiberfx/ecd-id/go v0.11.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/fiberfx/ecd-runtime/go => ../
