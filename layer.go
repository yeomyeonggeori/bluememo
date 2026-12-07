package bluememo

import (
	"context"
	"slices"
	"sort"
	"strings"
)

// Known is a layer a store can stand on: anything that answers what it
// already knows about a query, without being changed by the asking.
type Known interface {
	Search(ctx context.Context, query string, limit int) ([]RecalledMemory, error)
}

// On stands the store on the layers beneath it. A statement one of them
// already knows is not written again, and recall reads through all of them,
// the store's own memories first. The store underneath is shared: closing
// either closes both.
func (store *Store) On(beneath ...Known) *Store {
	layered := *store
	layered.beneath = append(slices.Clone(store.beneath), beneath...)
	return &layered
}

func (store *Store) Search(ctx context.Context, query string, limit int) ([]RecalledMemory, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, ErrEmptyQuery
	}
	if limit <= 0 {
		limit = DefaultRecallLimit
	}
	embedding, _ := store.embedQuery(ctx, trimmed)
	ranked, _, errorValue := store.search(ctx, searchQuery{text: trimmed, embedding: embedding, limit: limit, now: store.now()})
	if errorValue != nil {
		return nil, errorValue
	}
	ranked, _ = store.rerank(ctx, trimmed, ranked, limit)
	return store.throughLayers(ctx, trimmed, ranked, limit)
}

func (store *Store) throughLayers(ctx context.Context, query string, own []RecalledMemory, limit int) ([]RecalledMemory, error) {
	layers := [][]RecalledMemory{own}
	for _, layer := range store.beneath {
		found, errorValue := layer.Search(ctx, query, limit)
		if errorValue != nil {
			return nil, errorValue
		}
		layers = append(layers, found)
	}
	return interleave(layers, limit, recalledIdentifier), nil
}

func (store *Store) resembling(ctx context.Context, content string, embedding []float32) ([]candidate, error) {
	own, errorValue := store.nearestLive(ctx, embedding, SettleCandidateLimit)
	if errorValue != nil {
		return nil, errorValue
	}
	beneath, errorValue := store.resemblingBeneath(ctx, content, embedding)
	if errorValue != nil {
		return nil, errorValue
	}
	return append(own, closestInWording(content, beneath, MostJudgedCandidates-len(own))...), nil
}

func (store *Store) resemblingBeneath(ctx context.Context, content string, embedding []float32) ([]candidate, error) {
	layers := make([][]candidate, 0, len(store.beneath))
	offeredCount := 0
	for _, layer := range store.beneath {
		found, errorValue := store.resemblingIn(ctx, layer, content, embedding)
		if errorValue != nil {
			return nil, errorValue
		}
		layers = append(layers, markedBeneath(found))
		offeredCount += len(found)
	}
	return interleave(layers, offeredCount, candidateIdentifier), nil
}

func closestInWording(content string, offered []candidate, limit int) []candidate {
	contentBigrams := characterBigrams(content)
	shared := make(map[string]int, len(offered))
	for _, held := range offered {
		shared[held.memory.MemoryID] = sharedBigramCount(contentBigrams, held.memory.Content)
	}
	ordered := slices.Clone(offered)
	sort.SliceStable(ordered, func(left int, right int) bool {
		return shared[ordered[left].memory.MemoryID] > shared[ordered[right].memory.MemoryID]
	})
	return ordered[:min(limit, len(ordered))]
}

func (store *Store) resemblingIn(ctx context.Context, layer Known, content string, embedding []float32) ([]candidate, error) {
	if held, isStore := layer.(*Store); isStore && held.configuration.EmbeddingModel == store.configuration.EmbeddingModel {
		return held.resembling(ctx, content, embedding)
	}
	found, errorValue := layer.Search(ctx, content, SettleCandidateLimit)
	if errorValue != nil {
		return nil, errorValue
	}
	candidates := make([]candidate, len(found))
	for index, entry := range found {
		candidates[index] = candidate{memory: entry.Memory}
	}
	return candidates, nil
}

func markedBeneath(candidates []candidate) []candidate {
	marked := make([]candidate, len(candidates))
	for index, held := range candidates {
		held.isBeneath = true
		marked[index] = held
	}
	return marked
}

func candidateIdentifier(held candidate) string {
	return held.memory.MemoryID
}

func recalledIdentifier(entry RecalledMemory) string {
	return entry.Memory.MemoryID
}

func interleave[Entry any](layers [][]Entry, limit int, identify func(Entry) string) []Entry {
	merged := []Entry{}
	seen := map[string]bool{}
	for rank := 0; len(merged) < limit; rank++ {
		hasMore := false
		for _, layer := range layers {
			if rank >= len(layer) {
				continue
			}
			hasMore = true
			identifier := identify(layer[rank])
			if seen[identifier] || len(merged) >= limit {
				continue
			}
			seen[identifier] = true
			merged = append(merged, layer[rank])
		}
		if !hasMore {
			break
		}
	}
	return merged
}
