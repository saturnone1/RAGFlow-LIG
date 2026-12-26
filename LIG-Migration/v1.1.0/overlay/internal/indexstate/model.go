package indexstate

import (
	"context"
	"errors"
	"sort"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type modelBusyError struct{}

func (modelBusyError) Error() string {
	return "Embedding model is used by a dataset or an active index migration; finish or cancel the migration and select a replacement model before removing it"
}
func (modelBusyError) Code() common.ErrorCode { return common.CodeConflict }
func (e modelBusyError) Message() string      { return e.Error() }

var ErrModelBusy error = modelBusyError{}

// GuardModelChange runs after the caller locks the selected model rows. Locking
// reads see committed bindings even inside an older MySQL transaction snapshot.
// Destructive identity changes additionally protect the serving dataset model.
// Guard reads never wait behind dataset/job locks: enqueue/cutover take those
// locks before model rows, so waiting here would reverse their lock order.
func GuardModelChange(ctx context.Context, tx *gorm.DB, models []entity.TenantModel, destructive bool) error {
	var ids []string
	for _, model := range models {
		if entity.ModelType(model.ModelType).Has(entity.ModelTypeEmbedding) {
			ids = append(ids, model.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var tenants, aliases []string
	for _, model := range models {
		if !entity.ModelType(model.ModelType).Has(entity.ModelTypeEmbedding) {
			continue
		}
		var provider entity.TenantModelProvider
		var instance entity.TenantModelInstance
		if err := tx.WithContext(ctx).Select("provider_name", "tenant_id").Where("id = ?", model.ProviderID).Take(&provider).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		if err := tx.WithContext(ctx).Select("instance_name").Where("id = ? AND provider_id = ?", model.InstanceID, model.ProviderID).Take(&instance).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		tenants = append(tenants, provider.TenantID)
		aliases = append(aliases, model.ModelName+"@"+provider.ProviderName, model.ModelName+"@"+instance.InstanceName+"@"+provider.ProviderName)
	}
	var job entity.EmbeddingMigration
	binding := tx.Where("target_tenant_model_id IN ? OR source_tenant_model_id IN ? OR source_embedding_id IN ?", ids, ids, ids)
	if len(aliases) > 0 {
		binding = binding.Or("tenant_id IN ? AND (source_embedding_id IN ? OR target_embedding_id IN ?)", tenants, aliases, aliases)
	}
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"}).Select("id").Where("active_dataset_id IS NOT NULL").Where(binding).Take(&job).Error
	if err == nil {
		return ErrModelBusy
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return modelGuardError(err)
	}
	if !destructive {
		return nil
	}
	var kb entity.Knowledgebase
	binding = tx.Where("tenant_embd_id IN ? OR embd_id IN ?", ids, ids)
	if len(aliases) > 0 {
		binding = binding.Or("tenant_id IN ? AND embd_id IN ?", tenants, aliases)
	}
	err = tx.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE", Options: "NOWAIT"}).Select("id").Where("status = ?", string(entity.StatusValid)).Where(binding).Take(&kb).Error
	if err == nil {
		return ErrModelBusy
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return modelGuardError(err)
	}
	return nil
}

func modelGuardError(err error) error {
	var mysqlError *mysqldriver.MySQLError
	if errors.As(err, &mysqlError) && mysqlError.Number == 3572 {
		return ErrModelBusy
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) && state.SQLState() == "55P03" {
		return ErrModelBusy
	}
	return err
}

// lockModels joins enqueue/cutover to model configuration changes. Catalog-only
// models have no tenant row; registered models must remain active embeddings.
func lockModels(ctx context.Context, tx *gorm.DB, sourceID, targetID string) error {
	ids := []string{}
	if sourceID != "" {
		ids = append(ids, sourceID)
	}
	if targetID != "" && targetID != sourceID {
		ids = append(ids, targetID)
	}
	sort.Strings(ids)
	for _, id := range ids {
		var model entity.TenantModel
		err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "model_type", "status").Where("id = ?", id).Take(&model).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && id != targetID {
			continue
		}
		if err != nil {
			return err
		}
		if id == targetID && (!entity.ModelType(model.ModelType).Has(entity.ModelTypeEmbedding) || model.Status != "active") {
			return errors.New("target embedding model is no longer active")
		}
	}
	return nil
}
