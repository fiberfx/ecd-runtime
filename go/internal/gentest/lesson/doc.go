// Package lesson is the generated package of the body catalog lesson.catalog.json in the testdata of package gen, in
// the core import mode; go/ecr/internal/lesson holds the same catalog in the mode ecr. TestGolden of package gen
// requires the file to equal what Generate makes of the catalog, and go vet compiles it with the module; no host
// imports it.
package lesson

//go:generate go run ../../../cmd/gen -import core -in ../../gen/testdata/lesson.catalog.json -out lesson_gen.go
