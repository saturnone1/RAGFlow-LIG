package dao

import (
	"context"
	"encoding/json"
	"reflect"

	"ragflow/internal/entity"
	"ragflow/internal/indexstate"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// writeModels serializes provider/model edits with shadow-index admission and
// cutover. Every model deletion path uses the same transaction and binding guard.
func writeModels(ctx context.Context, db *gorm.DB, where string, args []any, updates map[string]any, remove bool, apply func(*gorm.DB) (int64, error)) (int64, error) {
	var affected int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var models []entity.TenantModel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(where, args...).Order("id").Find(&models).Error; err != nil {
			return err
		}
		destructive := remove
		verificationOnly := !remove && len(updates) == 1
		for _, model := range models {
			destructive = destructive || changesEmbeddingIdentity(model, updates)
			verificationOnly = verificationOnly && verificationOnlyChange(model, updates)
		}
		if !verificationOnly {
			if err := indexstate.GuardModelChange(ctx, tx, models, destructive); err != nil {
				return err
			}
		}
		var err error
		affected, err = apply(tx)
		return err
	})
	return affected, err
}

func verificationOnlyChange(model entity.TenantModel, updates map[string]any) bool {
	raw, ok := updates["extra"].(string)
	if !ok {
		return false
	}
	before, after := map[string]any{}, map[string]any{}
	if (model.Extra != "" && json.Unmarshal([]byte(model.Extra), &before) != nil) || json.Unmarshal([]byte(raw), &after) != nil || after == nil {
		return false
	}
	if _, ok := after["verify"]; !ok {
		return false
	}
	if before == nil {
		before = map[string]any{}
	}
	delete(before, "verify")
	delete(after, "verify")
	return reflect.DeepEqual(before, after)
}

func changesEmbeddingIdentity(model entity.TenantModel, updates map[string]any) bool {
	if !entity.ModelType(model.ModelType).Has(entity.ModelTypeEmbedding) {
		return false
	}
	for _, key := range []string{"model_name", "model_type", "provider_id", "instance_id"} {
		if value, ok := updates[key]; ok {
			switch key {
			case "model_type":
				if value != model.ModelType {
					return true
				}
			case "model_name":
				if value != model.ModelName {
					return true
				}
			case "provider_id":
				if value != model.ProviderID {
					return true
				}
			case "instance_id":
				if value != model.InstanceID {
					return true
				}
			}
		}
	}
	if status, ok := updates["status"].(string); ok && status != "active" && status != model.Status {
		return true
	}
	if raw, ok := updates["extra"].(string); ok {
		var before, after map[string]any
		if (model.Extra != "" && json.Unmarshal([]byte(model.Extra), &before) != nil) || json.Unmarshal([]byte(raw), &after) != nil {
			return true
		}
		performance := map[string]bool{"max_tokens": true, "max_batch_size": true, "batch_size": true, "tokenizer_id": true, "verify": true}
		for key, value := range after {
			if !performance[key] && !reflect.DeepEqual(before[key], value) {
				return true
			}
		}
		for key := range before {
			if _, ok := after[key]; !ok && !performance[key] {
				return true
			}
		}
	}
	return false
}
