//go:build cgo

package pdfium

/*
#include "pdf_buffer.h"
extern FPDF_DOCUMENT FPDF_LoadMemDocument64(const void*, size_t, const char*);
extern void FPDF_CloseDocument(FPDF_DOCUMENT);
extern unsigned long FPDF_GetLastError(void);
extern int FPDF_GetSecurityHandlerRevision(FPDF_DOCUMENT);
*/
import "C"

import (
	"context"
	"errors"
	"strings"
	"unsafe"

	"ragflow/internal/deepdoc/parser/pdf/pdfsync"
)

var (
	ErrPasswordRequired  = errors.New("PDF password is required")
	ErrIncorrectPassword = errors.New("PDF password is incorrect")
	ErrInvalidPDF        = errors.New("PDF cannot be opened; the file may be damaged or unsupported")
	ErrDecryptPDF        = errors.New("PDF was opened but could not be saved without encryption")
)

// PreparePDF opens a PDF and removes standard PDF encryption in memory.
// Unencrypted documents are returned unchanged. The original upload is never replaced.
func PreparePDF(ctx context.Context, data []byte, password string) (prepared []byte, err error) {
	if len(data) == 0 {
		return nil, ErrInvalidPDF
	}
	if strings.ContainsRune(password, '\x00') {
		return nil, ErrIncorrectPassword
	}
	pdfsync.With(func() {
		if err = ctx.Err(); err != nil {
			return
		}
		Init()
		input := C.CBytes(data)
		defer C.free(input)
		secret := C.CString(password)
		defer func() {
			C.memset(unsafe.Pointer(secret), 0, C.size_t(len(password)))
			C.free(unsafe.Pointer(secret))
		}()
		doc := C.FPDF_LoadMemDocument64(input, C.size_t(len(data)), secret)
		if doc == nil {
			if C.FPDF_GetLastError() == 4 {
				if password == "" {
					err = ErrPasswordRequired
				} else {
					err = ErrIncorrectPassword
				}
			} else {
				err = ErrInvalidPDF
			}
			return
		}
		defer C.FPDF_CloseDocument(doc)
		if C.FPDF_GetSecurityHandlerRevision(doc) < 0 {
			prepared = data
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		var buffer C.ragflow_pdf_buffer
		defer func() { C.free(unsafe.Pointer(buffer.data)) }()
		// FPDF_REMOVE_SECURITY in the pinned PDFium 7809 fpdf_save.h.
		if C.ragflow_pdf_save(doc, &buffer, 1<<2) == 0 || buffer.size == 0 || uint64(buffer.size) > uint64(^uint(0)>>1) {
			err = ErrDecryptPDF
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		prepared = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(buffer.data)), int(buffer.size))...)
	})
	return prepared, err
}
