package documentsecret

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ragflow/internal/entity"
)

// LIG releases up to v1.1.0-lig.4 stored document passwords in their own table,
// record formats and LIG_ variables. This file is the only place that knows
// them, so the rest of the package stays the same as the shared branch.

const legacyTable = "lig_document_secret"

// legacyKeys decrypt records written by those releases. They never seal.
type legacyKeys struct {
	byID    map[string][][]byte
	derived []byte
	pdf     []byte
}

// configuredNames reads the LIG_ variables as one set when none of the shared
// ones holds a key. Mixing both sets could pair a key with the wrong ID.
func configuredNames(getenv func(string) string) func(string) string {
	hasKeys := func(prefix string) bool {
		return strings.TrimSpace(getenv(prefix+"DOCUMENT_PASSWORD_KEY")) != "" ||
			strings.TrimSpace(getenv(prefix+"DOCUMENT_PASSWORD_PREVIOUS_KEYS")) != ""
	}
	if hasKeys("") || !hasKeys("LIG_") {
		return getenv
	}
	return func(name string) string {
		if strings.HasPrefix(name, "DOCUMENT_PASSWORD_") {
			return getenv("LIG_" + name)
		}
		return getenv(name)
	}
}

// legacyKeysFrom keeps every LIG_ key readable even after the shared variables
// take over. A malformed value is an error, not a silently unreadable record.
func legacyKeysFrom(getenv func(string) string) (legacyKeys, error) {
	keys := legacyKeys{byID: map[string][][]byte{}}
	add := func(id, encoded string) error {
		key, err := decodeKey(strings.TrimSpace(encoded))
		if err != nil || !keyIDPattern.MatchString(id) {
			return ErrInvalidKey
		}
		keys.byID[id] = append(keys.byID[id], key)
		return nil
	}
	if encoded := getenv("LIG_DOCUMENT_PASSWORD_KEY"); strings.TrimSpace(encoded) != "" {
		id := strings.TrimSpace(getenv("LIG_DOCUMENT_PASSWORD_KEY_ID"))
		if id == "" {
			id = "primary"
		}
		if err := add(id, encoded); err != nil {
			return legacyKeys{}, err
		}
	}
	for _, entry := range strings.Split(getenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS"), ",") {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		id, encoded, _ := strings.Cut(entry, ":")
		if err := add(strings.TrimSpace(id), encoded); err != nil {
			return legacyKeys{}, err
		}
	}
	if encoded := strings.TrimSpace(getenv("LIG_PDF_PASSWORD_KEY")); encoded != "" {
		key, err := decodeKey(encoded)
		if err != nil {
			return legacyKeys{}, ErrInvalidKey
		}
		keys.pdf = key
	}
	if secret := getenv("RAGFLOW_SECRET_KEY"); strings.TrimSpace(secret) != "" {
		digest := sha256.Sum256([]byte("lig-ragflow/document-password/key/v1\x00" + secret))
		keys.derived = digest[:]
	}
	return keys, nil
}

// openLegacy reports whether record uses an earlier LIG format, and opens it.
// Those formats are v1:data, v2:data, v3:id:data and v4:id:data; the shared
// format is v1:id:data.
func (r *Keyring) openLegacy(documentID, record string) (password string, legacy bool, err error) {
	parts := strings.Split(record, ":")
	var candidates [][]byte
	var aad string
	switch {
	case len(parts) == 3 && (parts[0] == "v3" || parts[0] == "v4"):
		if key := r.keys[parts[1]]; key != nil {
			candidates = append(candidates, key)
		}
		candidates = append(candidates, r.legacy.byID[parts[1]]...)
		aad = "lig-ragflow/document-password/" + parts[0] + "/" + parts[1]
		if parts[0] == "v4" {
			aad += "/" + documentID
		}
	case len(parts) == 2 && (parts[0] == "v1" || parts[0] == "v2"):
		aad = "lig-ragflow/document-password/v2"
		if parts[0] == "v1" {
			aad = "lig-ragflow/pdf-password/v1"
			if r.legacy.pdf != nil {
				candidates = append(candidates, r.legacy.pdf)
			}
		}
		for _, key := range r.keys {
			candidates = append(candidates, key)
		}
		for _, keys := range r.legacy.byID {
			candidates = append(candidates, keys...)
		}
	default:
		return "", false, nil
	}
	if r.legacy.derived != nil {
		candidates = append(candidates, r.legacy.derived)
	}
	data, err := base64.StdEncoding.Strict().DecodeString(parts[len(parts)-1])
	if err != nil {
		return "", true, ErrInvalidSecret
	}
	for _, key := range candidates {
		aead, err := gcm(key)
		if err != nil || len(data) < aead.NonceSize()+aead.Overhead() {
			continue
		}
		plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte(aad))
		if err == nil && len(plain) > 0 && len(plain) <= 1024 && utf8.Valid(plain) {
			return string(plain), true, nil
		}
	}
	return "", true, ErrInvalidSecret
}

// legacyRecord is a passwordRecord row in the table of earlier releases.
type legacyRecord passwordRecord

func (legacyRecord) TableName() string { return legacyTable }

// pendingLegacyRecords returns rows that the shared table lacks or holds in an
// older version, which happens after an image rollback. Rows are matched here
// because the two tables may have different collations.
func pendingLegacyRecords(db *gorm.DB) ([]passwordRecord, error) {
	if !db.Migrator().HasTable(legacyTable) {
		return nil, nil
	}
	var stored []legacyRecord
	if err := db.Find(&stored).Error; err != nil {
		return nil, fmt.Errorf("read %s: %w", legacyTable, err)
	}
	if len(stored) == 0 {
		return nil, nil
	}
	current := map[string]time.Time{}
	if db.Migrator().HasTable(&passwordRecord{}) {
		var rows []passwordRecord
		if err := db.Select("document_id", "updated_at").Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("read document_secret: %w", err)
		}
		for _, row := range rows {
			current[row.DocumentID] = row.UpdatedAt
		}
	}
	var pending []passwordRecord
	for _, row := range stored {
		if updated, ok := current[row.DocumentID]; !ok || updated.Before(row.UpdatedAt) {
			pending = append(pending, passwordRecord(row))
		}
	}
	return pending, nil
}

// LegacyRecordsPending reports whether MigrateLegacyRecords has rows to copy.
func LegacyRecordsPending(ctx context.Context, db *gorm.DB) (bool, error) {
	pending, err := pendingLegacyRecords(db.WithContext(ctx))
	return len(pending) > 0, err
}

// MigrateLegacyRecords copies rows of the earlier table into document_secret
// without decrypting them, so it needs no key. The earlier table is left as it
// was: it is the source for an image rollback.
func MigrateLegacyRecords(ctx context.Context, db *gorm.DB) error {
	db = db.WithContext(ctx)
	pending, err := pendingLegacyRecords(db)
	if err != nil || len(pending) == 0 {
		return err
	}
	if err := db.AutoMigrate(&passwordRecord{}); err != nil {
		return fmt.Errorf("create document_secret: %w", err)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "document_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"ciphertext", "updated_at"}),
		}).CreateInBatches(pending, 200).Error
	})
}

// configPassword returns a password record kept in document parser settings
// before passwords had their own table.
func configPassword(config entity.JSONMap) string {
	for _, key := range []string{"_lig_document_password_v2", "_lig_pdf_password_v1"} {
		if value, ok := config[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

// migrateConfigPassword moves a password from parser settings into the table.
func migrateConfigPassword(ctx context.Context, db *gorm.DB, documentID string) (password string, err error) {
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
		ciphertext := configPassword(doc.ParserConfig)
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

// removeConfigPasswords edits only the password fields in SQL so concurrent
// parser-setting changes are not replaced by a stale copy of the whole JSON.
func removeConfigPasswords(tx *gorm.DB, documentID string) error {
	expression := "JSON_REMOVE(COALESCE(parser_config, '{}'), '$._lig_document_password_v2', '$._lig_pdf_password_v1')"
	if tx.Dialector.Name() == "postgres" {
		expression = "COALESCE(parser_config::jsonb, '{}'::jsonb) - '_lig_document_password_v2' - '_lig_pdf_password_v1'"
	}
	return tx.Model(&entity.Document{}).Where("id = ?", documentID).Update("parser_config", gorm.Expr(expression)).Error
}
