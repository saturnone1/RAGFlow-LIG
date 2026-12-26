package component

import (
	"context"

	"ragflow/internal/documentcrypt"
	"ragflow/internal/documentsecret"

	"gorm.io/gorm"
)

// prepareProtectedDocument returns the bytes the parser should read for Office
// and Hancom documents. The saved password is loaded only when the document is
// actually protected, and it never leaves this call.
func prepareProtectedDocument(ctx context.Context, db *gorm.DB, docID, filename string, binary []byte) ([]byte, error) {
	if !documentcrypt.SupportsPassword(filename) {
		return binary, nil
	}
	return documentcrypt.Prepare(filename, binary, func() (string, error) {
		return documentsecret.Load(ctx, db, docID)
	})
}
