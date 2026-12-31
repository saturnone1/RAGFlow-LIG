package migration

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"ragflow/internal/common"
	"ragflow/internal/documentsecret"
	"ragflow/internal/entity"
)

// The numbered sequence is one high-water mark shared with upstream, so a
// LIG-owned number would collide with, or hide, a later upstream step. LIG
// schema differences therefore run as idempotent checks outside that sequence.

const (
	// ligLegacyVersionID and ligLegacyVersionSummary identify the record that
	// earlier LIG builds wrote for the api_key widening when it was numbered.
	ligLegacyVersionID      = 2
	ligLegacyVersionSummary = "Widen tenant_model_instance.api_key to TEXT"
)

// modelInstanceAPIKey declares only the widened column so the check does not
// depend on the evolving entity.
type modelInstanceAPIKey struct {
	APIKey string `gorm:"column:api_key;type:text;not null"`
}

func (modelInstanceAPIKey) TableName() string { return "tenant_model_instance" }

func modelInstanceAPIKeyNeedsWidening(db *gorm.DB) (bool, error) {
	migrator := db.Migrator()
	if !migrator.HasTable("tenant_model_instance") {
		return false, nil
	}
	columns, err := migrator.ColumnTypes("tenant_model_instance")
	if err != nil {
		return false, err
	}
	for _, column := range columns {
		if column.Name() == "api_key" {
			return !strings.Contains(strings.ToLower(column.DatabaseTypeName()), "text"), nil
		}
	}
	return false, nil
}

func hasLegacyLIGVersion(db *gorm.DB) (bool, error) {
	if !db.Migrator().HasTable(&entity.DatabaseVersion{}) {
		return false, nil
	}
	var count int64
	err := db.Model(&entity.DatabaseVersion{}).
		Where("id = ? AND summary = ?", ligLegacyVersionID, ligLegacyVersionSummary).
		Count(&count).Error
	return count > 0, err
}

// ligSchemaPending reports whether the LIG schema checks have work to do.
func ligSchemaPending(ctx context.Context, db *gorm.DB) (bool, error) {
	db = db.WithContext(ctx)
	legacy, err := hasLegacyLIGVersion(db)
	if err != nil || legacy {
		return legacy, err
	}
	if pending, err := documentsecret.LegacyRecordsPending(ctx, db); err != nil || pending {
		return pending, err
	}
	return modelInstanceAPIKeyNeedsWidening(db)
}

// applyLIGSchema widens api_key to TEXT when a shared-baseline database still
// carries the bounded varchar, and drops the retired numbered record so the
// upstream sequence owns every version number. It also copies document passwords
// from the LIG table into the shared document_secret table.
func applyLIGSchema(ctx context.Context, db *gorm.DB) error {
	db = db.WithContext(ctx)
	widen, err := modelInstanceAPIKeyNeedsWidening(db)
	if err != nil {
		return fmt.Errorf("inspect tenant_model_instance.api_key: %w", err)
	}
	if widen {
		if err := db.Migrator().AlterColumn(&modelInstanceAPIKey{}, "APIKey"); err != nil {
			return fmt.Errorf("widen tenant_model_instance.api_key to TEXT: %w", err)
		}
		common.Info("Widened tenant_model_instance.api_key to TEXT")
	}
	legacy, err := hasLegacyLIGVersion(db)
	if err != nil {
		return fmt.Errorf("inspect retired LIG database version: %w", err)
	}
	if legacy {
		if err := db.Where("id = ? AND summary = ?", ligLegacyVersionID, ligLegacyVersionSummary).
			Delete(&entity.DatabaseVersion{}).Error; err != nil {
			return fmt.Errorf("remove retired LIG database version: %w", err)
		}
	}
	if err := documentsecret.MigrateLegacyRecords(ctx, db); err != nil {
		return fmt.Errorf("copy document passwords from lig_document_secret: %w", err)
	}
	return nil
}
