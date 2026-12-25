package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ragflow/internal/ingestion/component/schema"
)

var storedVectorField = regexp.MustCompile(`^q_[0-9]+_vec$`)

// ReembedStoredChunks replaces only vectors. It shares the ingestion encoder's
// field selection, model-tokenizer truncation and filename weighting, without
// OCR, rechunking, retokenizing, renumbering or modifying the serving rows.
func ReembedStoredChunks(ctx context.Context, rows []map[string]any, tenantID, datasetID, name string,
	params map[string]any, resolver EmbedderResolver) ([]map[string]any, int, error) {
	if resolver == nil {
		return nil, 0, errors.New("reembedding requires a model resolver")
	}
	instance, err := newTokenizerComponent(params, resolver)
	if err != nil {
		return nil, 0, err
	}
	tokenizer := instance.(*TokenizerComponent)
	chunks := make([]schema.ChunkDoc, len(rows))
	for i, row := range rows {
		id, ok := row["id"].(string)
		if !ok || id == "" {
			return nil, 0, errors.New("stored chunk is missing its stable ID")
		}
		text, _ := row["content_with_weight"].(string)
		if text == "" {
			text, _ = row["content"].(string)
		}
		if text == "" {
			text, _ = row["text"].(string)
		}
		chunks[i] = schema.ChunkDoc{ID: id, Text: text}
		if err := chunks[i].SetExtraValue("id", id); err != nil {
			return nil, 0, err
		}
		// Read only fields used by embedding. Stored token arrays, layout data,
		// graph relationships and other index fields need no schema conversion.
		for _, field := range tokenizer.param.Fields {
			if field == "text" {
				continue
			}
			if value, ok := row[field]; ok {
				if err := chunks[i].SetExtraValue(field, value); err != nil {
					return nil, 0, err
				}
			}
		}
		chunks[i].ContextAbove, _ = row["context_above"].(string)
		chunks[i].ContextBelow, _ = row["context_below"].(string)
		chunks[i].Questions = storedEmbeddingText(row["questions"])
		if chunks[i].Questions == "" {
			chunks[i].Questions = storedEmbeddingText(row["question_kwd"])
		}
		chunks[i].Keywords = storedEmbeddingText(row["keywords"])
		if chunks[i].Keywords == "" {
			chunks[i].Keywords = storedEmbeddingText(row["important_kwd"])
		}
		chunks[i].Summary = storedEmbeddingText(row["summary"])
	}
	encoded, tokens, err := tokenizer.embedChunks(ctx, tenantID, datasetID, name, chunks, nil)
	if err != nil {
		return nil, 0, err
	}
	out := make([]map[string]any, len(rows))
	for i, chunk := range encoded {
		copyRow := make(map[string]any, len(rows[i])+1)
		for key, value := range rows[i] {
			if !storedVectorField.MatchString(key) {
				copyRow[key] = value
			}
		}
		vectors := 0
		for key, value := range chunk.Extra {
			if storedVectorField.MatchString(key) {
				var vector []float64
				if err := json.Unmarshal(value, &vector); err != nil {
					return nil, 0, err
				}
				copyRow[key] = vector
				vectors++
			}
		}
		if vectors != 1 {
			return nil, 0, fmt.Errorf("stored chunk %s produced no unambiguous embedding (fields: %s)", chunk.ID, strings.Join(tokenizer.param.Fields, ","))
		}
		out[i] = copyRow
	}
	return out, tokens, nil
}

func storedEmbeddingText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []string:
		return strings.Join(v, "\n")
	case []any:
		var text []string
		for _, item := range v {
			if part, ok := item.(string); ok {
				text = append(text, part)
			}
		}
		return strings.Join(text, "\n")
	default:
		return ""
	}
}
