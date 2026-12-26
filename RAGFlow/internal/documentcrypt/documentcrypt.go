// Package documentcrypt opens password-protected Office and Hancom documents in
// memory and converts HWP/HWPX files to parser-ready text. Source bytes are never
// modified, no temporary files are written, and passwords never appear in errors.
package documentcrypt

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var (
	// ErrPasswordRequired means the document is protected and no password is saved.
	ErrPasswordRequired = errors.New("document is password protected; enter its password and try again")
	// ErrIncorrectPassword means the saved password does not open the document.
	ErrIncorrectPassword = errors.New("the document password is incorrect")
	// ErrUnsupported means the protection scheme or format is not handled.
	ErrUnsupported = errors.New("document protection is not supported")
	// ErrCorrupt means the file is damaged or not the format its name claims.
	ErrCorrupt = errors.New("document is damaged or not a valid file of its type")
)

func errCorrupt(detail string) error     { return fmt.Errorf("%w: %s", ErrCorrupt, detail) }
func errUnsupported(detail string) error { return fmt.Errorf("%w: %s", ErrUnsupported, detail) }

// PasswordSource returns the saved document password. It is called only when
// the document is actually protected.
type PasswordSource func() (string, error)

const maxPasswordBytes = 1024

// Extensions the document password feature accepts besides PDF.
var (
	officeExtensions = map[string]bool{".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true}
)

// SupportsPassword reports whether a saved password can apply to the file name.
func SupportsPassword(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	return ext == ".pdf" || ext == ".hwp" || ext == ".hwpx" || officeExtensions[ext]
}

// Prepare returns the bytes the parser should read. Plain Office documents are
// returned unchanged, protected Office documents are decrypted, and HWP/HWPX
// files are converted to UTF-8 text. PDFs are handled by the PDF engine.
func Prepare(filename string, data []byte, password PasswordSource) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch {
	case officeExtensions[ext]:
		return prepareOffice(data, password)
	case ext == ".hwpx":
		return prepareHWPX(data, password)
	case ext == ".hwp":
		return prepareHWP(data, password)
	}
	return data, nil
}

func resolvePassword(source PasswordSource) (string, error) {
	if source == nil {
		return "", ErrPasswordRequired
	}
	password, err := source()
	if err != nil {
		return "", fmt.Errorf("document password: %w", err)
	}
	if password == "" {
		return "", ErrPasswordRequired
	}
	if len(password) > maxPasswordBytes {
		return "", ErrIncorrectPassword
	}
	return password, nil
}
