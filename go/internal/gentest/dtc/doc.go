// Package dtc is the generated package of the detached catalog detached.catalog.json in the testdata of package gen,
// in the core import mode. TestGolden of package gen requires the file to equal what Generate makes of the catalog,
// and go vet compiles it with the module; no host imports it.
package dtc

//go:generate go run ../../../cmd/gen -import core -in ../../gen/testdata/detached.catalog.json -out dtc_gen.go
