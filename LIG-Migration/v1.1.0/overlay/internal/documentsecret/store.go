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

func (passwordRecord) TableName() string { return "document_secret" }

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
		return migrateConfigPassword(ctx, db, documentID)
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
	// Clearing keeps an empty record, which Load reports as no saved password.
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
