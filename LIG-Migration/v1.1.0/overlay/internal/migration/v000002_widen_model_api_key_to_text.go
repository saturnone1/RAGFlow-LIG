package migration

import (
	"context"
	"strings"

	"gorm.io/gorm"
)

func init() {
	register("Widen tenant_model_instance.api_key to TEXT", widenModelInstanceAPIKeyToText)
}

// modelInstanceAPIKey declares only the widened column so the step does not
// depend on the evolving entity.
type modelInstanceAPIKey struct {
	APIKey string `gorm:"column:api_key;type:text;not null"`
}

func (modelInstanceAPIKey) TableName() string { return "tenant_model_instance" }

// widenModelInstanceAPIKeyToText gives provider keys of any length one stored
// shape. A fresh install already creates TEXT; a database that carries the
// bounded varchar from the shared baseline is widened without touching data.
func widenModelInstanceAPIKeyToText(ctx context.Context, db *gorm.DB) error {
	migrator := db.WithContext(ctx).Migrator()
	if !migrator.HasTable("tenant_model_instance") {
		return nil
	}
	columns, err := migrator.ColumnTypes("tenant_model_instance")
	if err != nil {
		return err
	}
	for _, column := range columns {
		if column.Name() != "api_key" {
			continue
		}
		if strings.Contains(strings.ToLower(column.DatabaseTypeName()), "text") {
			return nil
		}
		return migrator.AlterColumn(&modelInstanceAPIKey{}, "APIKey")
	}
	return nil
}
