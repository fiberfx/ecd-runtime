// Package lake is ecr-lake's door: DuckDB answers behind bearer tokens.
package lake

import (
	"context"
	"errors"
)

// Result is one answer: its columns, its rows, and the Lake-Tokens value naming what it read.
type Result struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	Token     string   `json:"-"`
}

// Engine answers named views and one read-only statement.
type Engine interface {
	Ping(ctx context.Context) (version string, err error)
	View(ctx context.Context, name string) (Result, error)
	Query(ctx context.Context, sql string) (Result, error)
}

var (
	ErrRefused     = errors.New("refused: not exactly one query") // 400
	ErrUnknownView = errors.New("unknown view")                   // 404
	ErrTooLarge    = errors.New("result over the row cap")        // 413
)
