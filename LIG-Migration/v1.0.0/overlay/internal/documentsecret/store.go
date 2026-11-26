package documentsecret

import (
	"context"
	"errors"
	"time"

	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// passwordRecord is deliberately separate from serializable document/parser settings.
type passwordRecord struct {
	DocumentID string    `gorm:"column:document_id;size:32;primaryKey"`
	Ciphertext string    `gorm:"column:ciphertext;type:text;not null"`
	UpdatedAt  time.Time `gorm:"column:updated_at;not null"`
}

func (passwordRecord) TableName() string { return "lig_document_secret" }

func storedPassword(config entity.JSONMap) string {
	for _, key := range []string{"_lig_document_password_v2", "_lig_pdf_password_v1"} {
		if value, ok := config[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

// Load returns a password only to the trusted ingestion path, never to HTTP callers.
func Load(ctx context.Context, db *gorm.DB, documentID string) (string, error) {
	if documentID == "" {
		return "", nil
	}
	if db == nil {
		return "", errors.New("document password storage is unavailable")
	}
	var row passwordRecord
	err := db.WithContext(ctx).Where("document_id = ?", documentID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return migrateStoredPassword(ctx, db, documentID)
	} else if err != nil {
		return "", errors.New("document password storage is unavailable")
	}
	return openStoredPassword(ctx, documentID, row.Ciphertext)
}

func openStoredPassword(ctx context.Context, documentID, ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	ring, err := fromRuntime(ctx)
	if err != nil {
		return "", err
	}
	return ring.Open(documentID, ciphertext)
}

func migrateStoredPassword(ctx context.Context, db *gorm.DB, documentID string) (password string, err error) {
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var doc entity.Document
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "parser_config").Where("id = ?", documentID).Take(&doc).Error; err != nil {
			return err
		}
		var current passwordRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("document_id = ?", documentID).Take(&current).Error; err == nil {
			var err error
			password, err = openStoredPassword(ctx, documentID, current.Ciphertext)
			return err
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		ciphertext := storedPassword(doc.ParserConfig)
		if ciphertext == "" {
			return nil
		}
		ring, err := fromRuntime(ctx)
		if err != nil {
			return err
		}
		password, err = ring.Open(documentID, ciphertext)
		if err != nil {
			return err
		}
		sealed, err := ring.Seal(documentID, password)
		if err != nil {
			return err
		}
		if err := tx.Create(&passwordRecord{DocumentID: documentID, Ciphertext: sealed, UpdatedAt: time.Now().UTC()}).Error; err != nil {
			return err
		}
		return removeConfigPasswords(tx, documentID)
	})
	if err != nil {
		return "", err
	}
	return password, nil
}

// Remove only password fields in SQL so concurrent parser-setting changes are
// not replaced by a stale copy of the complete JSON configuration.
func removeConfigPasswords(tx *gorm.DB, documentID string) error {
	expression := "JSON_REMOVE(COALESCE(parser_config, '{}'), '$._lig_document_password_v2', '$._lig_pdf_password_v1')"
	if tx.Dialector.Name() == "postgres" {
		expression = "COALESCE(parser_config::jsonb, '{}'::jsonb) - '_lig_document_password_v2' - '_lig_pdf_password_v1'"
	}
	return tx.Model(&entity.Document{}).Where("id = ?", documentID).Update("parser_config", gorm.Expr(expression)).Error
}

func save(ctx context.Context, db *gorm.DB, documentID, password string, clear bool) error {
	sealed := ""
	if !clear {
		ring, err := fromRuntime(ctx)
		if err != nil {
			return err
		}
		sealed, err = ring.Seal(documentID, password)
		if err != nil {
			return err
		}
	}
	// An empty record is intentional: clearing a password must not resurrect
	// an older record still present in document parser settings.
	row := passwordRecord{DocumentID: documentID, Ciphertext: sealed, UpdatedAt: time.Now().UTC()}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var doc entity.Document
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", documentID).Take(&doc).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "document_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"ciphertext", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
		return removeConfigPasswords(tx, documentID)
	})
}
