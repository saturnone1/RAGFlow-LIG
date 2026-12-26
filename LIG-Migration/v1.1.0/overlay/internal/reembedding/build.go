package reembedding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"math"
	"regexp"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/ingestion/component"
)

const scanBatchSize = 128 // Streaming batch, not a document or corpus size ceiling.
var vectorField = regexp.MustCompile(`^q_[0-9]+_vec$`)

func (r *Runner) scan(ctx context.Context, job *entity.EmbeddingMigration, offset int) (*types.SearchResult, error) {
	result, err := r.chunks.Search(ctx, &types.SearchRequest{
		IndexNames: []string{"ragflow_" + job.TenantID}, KbIDs: []string{job.DatasetID},
		Offset: offset, Limit: scanBatchSize, SelectFields: []string{"*"}, IncludeUnavailable: true, StoredRows: true,
		OrderBy: (&types.OrderByExpr{}).Asc("id"),
	})
	if errors.Is(err, types.ErrIndexNotFound) && offset == 0 {
		return &types.SearchResult{}, nil
	}
	if err == nil && result == nil {
		return nil, errors.New("empty index response")
	}
	return result, err
}

func (r *Runner) build(ctx context.Context, job *entity.EmbeddingMigration) (string, error) {
	var kb entity.Knowledgebase
	if err := r.db.WithContext(ctx).Take(&kb, "id = ?", job.DatasetID).Error; err != nil {
		return "source_read_failed", err
	}
	sourceCtx, err := types.WithDatasetIndexSnapshots(ctx, indexstate.Source(job))
	if err != nil {
		return "source_changed", err
	}
	targetCtx, err := types.WithDatasetIndexSnapshots(indexstate.WithBuild(ctx, job.ID, job.WorkerID), indexstate.Target(job))
	if err != nil {
		return "source_changed", err
	}
	encoder, err := r.resolve(ctx, job)
	if err != nil || encoder == nil {
		return "model_unavailable", errors.New("target model unavailable")
	}
	probe, err := encoder.Encode(ctx, []string{"Embedding dimension verification."})
	if err != nil || len(probe) != 1 || len(probe[0].Vector) == 0 {
		return "model_unavailable", errors.New("target dimension verification failed")
	}
	dimension := len(probe[0].Vector)
	first, err := r.scan(sourceCtx, job, 0)
	if err != nil {
		return "source_read_failed", err
	}
	total := first.Total
	if total < int64(len(first.Chunks)) || (total == 0 && kb.ChunkNum > 0) {
		return "source_read_failed", errors.New("source index count is inconsistent")
	}
	if err := r.indexes.SetPlan(ctx, job.ID, job.WorkerID, total, dimension); err != nil {
		return "source_changed", err
	}
	language := "English"
	if kb.Language != nil {
		language = *kb.Language
	}
	if err := r.chunks.CreateChunkStore(targetCtx, "ragflow_"+job.TenantID, job.DatasetID, dimension, kb.ParserID, language); err != nil {
		return "candidate_write_failed", err
	}
	resolver := func(context.Context, string, string) (component.Embedder, string, error) {
		return encoder, job.TargetTenantModelID, nil
	}
	for offset := job.ProcessedChunks; offset < total; {
		batch, err := r.scan(sourceCtx, job, int(offset))
		if err != nil {
			return "source_read_failed", err
		}
		if batch.Total != total || len(batch.Chunks) == 0 {
			return "source_changed", errors.New("source scan changed")
		}
		// Filename weighting and tokenizer fields belong to a document, so a
		// storage scan batch is split at document boundaries without reordering.
		for start := 0; start < len(batch.Chunks); {
			docID, _ := batch.Chunks[start]["doc_id"].(string)
			end := start + 1
			for end < len(batch.Chunks) && batch.Chunks[end]["doc_id"] == docID {
				end++
			}
			params, err := r.parameters(ctx, &kb, docID)
			if err != nil {
				return "validation_failed", err
			}
			name, _ := batch.Chunks[start]["docnm_kwd"].(string)
			if name == "" {
				name, _ = batch.Chunks[start]["docnm"].(string)
			}
			rows, _, err := component.ReembedStoredChunks(ctx, batch.Chunks[start:end], job.TenantID, job.DatasetID, name, params, resolver)
			if err != nil {
				return "model_unavailable", err
			}
			if err := validateVectors(rows, dimension); err != nil {
				return "validation_failed", err
			}
			if _, err := r.chunks.InsertStoredChunks(targetCtx, rows, "ragflow_"+job.TenantID, job.DatasetID, language); err != nil {
				return "candidate_write_failed", err
			}
			offset += int64(end - start)
			if err := r.indexes.Checkpoint(ctx, job.ID, job.WorkerID, offset); err != nil {
				return "source_changed", err
			}
			start = end
		}
	}
	digest, err := r.validate(sourceCtx, targetCtx, job, total, dimension)
	if err != nil {
		return "validation_failed", err
	}
	if err := r.indexes.Verify(ctx, job.ID, job.WorkerID, total, digest); err != nil {
		return "validation_failed", err
	}
	return "source_changed", r.indexes.Activate(ctx, job.ID, job.WorkerID)
}

func (r *Runner) parameters(ctx context.Context, kb *entity.Knowledgebase, docID string) (map[string]any, error) {
	config := kb.ParserConfig
	if docID != "" {
		var doc entity.Document
		if err := r.db.WithContext(ctx).Select("id", "kb_id", "parser_config").Take(&doc, "id = ? AND kb_id = ?", docID, kb.ID).Error; err != nil {
			return nil, err
		}
		if len(doc.ParserConfig) != 0 {
			config = doc.ParserConfig
		}
	}
	var params map[string]any
	found := false
	for key, value := range config {
		if !strings.HasPrefix(strings.ToLower(key), "tokenizer:") {
			continue
		}
		if found {
			return params, errors.New("ambiguous stored tokenizer configuration")
		}
		found = true
		raw, err := json.Marshal(value)
		if err != nil {
			return params, err
		}
		if err := json.Unmarshal(raw, &params); err != nil {
			return params, err
		}
	}
	return params, nil
}

func validateVectors(rows []map[string]any, dimension int) error {
	for _, row := range rows {
		fields := 0
		for key, value := range row {
			if !vectorField.MatchString(key) {
				continue
			}
			fields++
			if key != common.VectorColumnName(dimension) {
				return errors.New("vector field dimension mismatch")
			}
			values, ok := value.([]float64)
			if !ok {
				raw, err := json.Marshal(value)
				if text, ok := value.(string); ok {
					raw = []byte(text)
				}
				if err != nil || json.Unmarshal(raw, &values) != nil {
					return errors.New("invalid vector")
				}
			}
			if len(values) != dimension {
				return errors.New("vector length mismatch")
			}
			for _, value := range values {
				if math.IsNaN(value) || math.IsInf(value, 0) {
					return errors.New("non-finite embedding")
				}
			}
		}
		if fields != 1 {
			return errors.New("chunk does not contain exactly one vector")
		}
	}
	return nil
}

func hashMetadata(digest hash.Hash, row map[string]any) error {
	copyRow := make(map[string]any, len(row))
	for key, value := range row {
		if vectorField.MatchString(key) || key == "_score" || key == "score" || key == "row_id()" || key == "ROW_ID" {
			continue
		}
		copyRow[key] = value
	}
	data, err := json.Marshal(copyRow)
	if err != nil {
		return err
	}
	digest.Write(data)
	digest.Write([]byte{'\n'})
	return nil
}

func (r *Runner) validate(sourceCtx, targetCtx context.Context, job *entity.EmbeddingMigration, total int64, dimension int) (string, error) {
	sourceHash, targetHash := sha256.New(), sha256.New()
	for offset := int64(0); ; {
		source, err := r.scan(sourceCtx, job, int(offset))
		if err != nil {
			return "", err
		}
		target, err := r.scan(targetCtx, job, int(offset))
		if err != nil {
			return "", err
		}
		if source.Total != total || target.Total != total || len(source.Chunks) != len(target.Chunks) {
			return "", errors.New("candidate count differs from source")
		}
		if err := validateVectors(target.Chunks, dimension); err != nil {
			return "", err
		}
		for i := range source.Chunks {
			if err := hashMetadata(sourceHash, source.Chunks[i]); err != nil {
				return "", err
			}
			if err := hashMetadata(targetHash, target.Chunks[i]); err != nil {
				return "", err
			}
		}
		offset += int64(len(source.Chunks))
		if offset == total {
			break
		}
		if len(source.Chunks) == 0 || offset > total {
			return "", errors.New("incomplete candidate scan")
		}
	}
	if string(sourceHash.Sum(nil)) != string(targetHash.Sum(nil)) {
		return "", errors.New("candidate changed stored chunk metadata")
	}
	return hex.EncodeToString(targetHash.Sum(nil)), nil
}
