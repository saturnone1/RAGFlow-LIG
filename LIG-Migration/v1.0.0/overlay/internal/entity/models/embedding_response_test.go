package models

import (
	"math"
	"testing"
)

func TestNormalizeEmbeddingsRejectsInvalidVectors(t *testing.T) {
	cases := map[string][]EmbeddingData{
		"missing":          {{Index: 0, Embedding: []float64{1, 2}}},
		"duplicate":        {{Index: 0, Embedding: []float64{1, 2}}, {Index: 0, Embedding: []float64{3, 4}}},
		"negative":         {{Index: -1, Embedding: []float64{1, 2}}, {Index: 1, Embedding: []float64{3, 4}}},
		"outside":          {{Index: 2, Embedding: []float64{1, 2}}, {Index: 1, Embedding: []float64{3, 4}}},
		"empty":            {{Index: 0}, {Index: 1, Embedding: []float64{3, 4}}},
		"mixed dimensions": {{Index: 0, Embedding: []float64{1}}, {Index: 1, Embedding: []float64{3, 4}}},
		"NaN":              {{Index: 0, Embedding: []float64{math.NaN(), 2}}, {Index: 1, Embedding: []float64{3, 4}}},
		"infinity":         {{Index: 0, Embedding: []float64{math.Inf(1), 2}}, {Index: 1, Embedding: []float64{3, 4}}},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := normalizeEmbeddings(data, 2, 0); err == nil {
				t.Fatal("invalid vectors accepted")
			}
		})
	}
	if _, err := normalizeEmbeddings([]EmbeddingData{{Embedding: []float64{1, 2}}}, 1, 4096); err == nil {
		t.Fatal("configured dimension ignored")
	}
}
