package gen_test

// init adds the facade-mode cases to the goldens of TestGolden: the generated packages of go/ecr/internal/llm and
// go/ecr/internal/lesson must equal what Generate makes of the llm catalog and of the body catalog lesson in the mode
// ecr. Each case names the file by its relative path; no Go file outside go/ecr holds the import path of package ecr.
func init() {
	goldens = append(goldens, golden{"ecr", "../llm/llm.catalog.json", "ecr", "../../ecr/internal/llm/llm_gen.go"},
		golden{"body-ecr", "testdata/lesson.catalog.json", "ecr", "../../ecr/internal/lesson/lesson_gen.go"})
}
