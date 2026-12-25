package models

import (
	"fmt"
	"math"
)

// normalizeEmbeddings binds each returned vector to its requested input before
// ingestion or search consumes it. Provider array order is not input order.
func normalizeEmbeddings(data []EmbeddingData, count, dimension int) ([]EmbeddingData, error) {
	if len(data) != count {
		return nil, fmt.Errorf("embedding model: unexpected embedding count: got %d, want %d", len(data), count)
	}
	ordered := make([]EmbeddingData, count)
	seen := make([]bool, count)
	for _, item := range data {
		if item.Index < 0 || item.Index >= count || seen[item.Index] {
			return nil, fmt.Errorf("embedding response has invalid or duplicate input index %d", item.Index)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("embedding response has an empty vector for input %d", item.Index)
		}
		if dimension == 0 {
			dimension = len(item.Embedding)
		}
		if len(item.Embedding) != dimension {
			return nil, fmt.Errorf("embedding response dimension %d does not match expected dimension %d for input %d", len(item.Embedding), dimension, item.Index)
		}
		for _, value := range item.Embedding {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("embedding response has non-finite values for input %d", item.Index)
			}
		}
		ordered[item.Index] = item
		seen[item.Index] = true
	}
	return ordered, nil
}
