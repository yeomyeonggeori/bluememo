package bluememo

import (
	"context"
	"strings"
)

// Statements is a layer of sentences a host holds only for a while, such as
// what one run's tools answered. It ranks them by wording, as a store does
// when it has no embedder.
type Statements []Memory

func (statements Statements) Search(_ context.Context, query string, limit int) ([]RecalledMemory, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, ErrEmptyQuery
	}
	if limit <= 0 {
		limit = DefaultRecallLimit
	}
	contents := make([]string, len(statements))
	for index, statement := range statements {
		contents[index] = statement.Content
	}
	found := []RecalledMemory{}
	for _, index := range rankByOverlap(trimmed, contents, limit) {
		found = append(found, RecalledMemory{Memory: statements[index]})
	}
	return found, nil
}
