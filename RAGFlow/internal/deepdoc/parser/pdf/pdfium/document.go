//go:build cgo

package pdfium

/*
#include "pdf_buffer.h"

extern FPDF_DOCUMENT FPDF_LoadMemDocument64(const void*, size_t, const char*);
extern FPDF_DOCUMENT FPDF_CreateNewDocument(void);
extern void FPDF_CloseDocument(FPDF_DOCUMENT);
extern int FPDF_GetPageCount(FPDF_DOCUMENT);
extern unsigned long FPDF_GetLastError(void);
extern int FPDF_ImportPagesByIndex(FPDF_DOCUMENT, FPDF_DOCUMENT, const int*, unsigned long, int);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"ragflow/internal/deepdoc/parser/pdf/pdfsync"
)

// Document owns one open PDF for page selection and rendering. Close releases
// its native document and input buffer. Operations share the pdfsync lock.
type Document struct {
	document C.FPDF_DOCUMENT
	input    unsafe.Pointer
	count    int
}

// Open loads unencrypted PDF bytes once. The caller must Close the document.
// PreparePDF handles standard password protection before this boundary.
func Open(ctx context.Context, data []byte) (document *Document, err error) {
	if len(data) == 0 {
		return nil, ErrInvalidPDF
	}
	pdfsync.With(func() {
		if err = ctx.Err(); err != nil {
			return
		}
		Init()
		input := C.CBytes(data)
		handle := C.FPDF_LoadMemDocument64(input, C.size_t(len(data)), nil)
		if handle == nil {
			C.free(input)
			err = ErrInvalidPDF
			if C.FPDF_GetLastError() == 4 {
				err = ErrPasswordRequired
			}
			return
		}
		count := int(C.FPDF_GetPageCount(handle))
		if err = ctx.Err(); err != nil || count < 1 {
			C.FPDF_CloseDocument(handle)
			C.free(input)
			if err == nil {
				err = ErrInvalidPDF
			}
			return
		}
		document = &Document{document: handle, input: input, count: count}
	})
	return document, err
}

func (s *Document) PageCount() int { return s.count }

// Extract takes zero-based page indexes and preserves their order, including
// repeated pages. The returned PDF is independent of the source lifetime.
func (s *Document) Extract(ctx context.Context, pages []int) (data []byte, err error) {
	if len(pages) == 0 {
		return nil, errors.New("PDF page selection is empty")
	}
	pdfsync.With(func() {
		if err = ctx.Err(); err != nil {
			return
		}
		if s.document == nil {
			err = errors.New("PDF document is closed")
			return
		}
		indexes := make([]C.int, len(pages))
		for i, page := range pages {
			if page < 0 || page >= s.count {
				err = fmt.Errorf("PDF page index %d is outside the document", page)
				return
			}
			indexes[i] = C.int(page)
		}
		output := C.FPDF_CreateNewDocument()
		if output == nil {
			err = errors.New("PDF page extraction could not create a document")
			return
		}
		defer C.FPDF_CloseDocument(output)
		if C.FPDF_ImportPagesByIndex(output, s.document, &indexes[0], C.ulong(len(indexes)), 0) == 0 {
			err = errors.New("PDF page extraction failed")
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		var buffer C.lig_pdf_buffer
		defer func() { C.free(unsafe.Pointer(buffer.data)) }()
		// FPDF_NO_INCREMENTAL in the pinned PDFium 7809 fpdf_save.h.
		if C.lig_pdf_save(output, &buffer, 1<<1) == 0 || buffer.size == 0 || uint64(buffer.size) > uint64(^uint(0)>>1) {
			err = errors.New("PDF page extraction could not serialize the document")
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		data = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(buffer.data)), int(buffer.size))...)
	})
	return data, err
}

func (s *Document) Close() {
	if s == nil {
		return
	}
	pdfsync.With(func() {
		if s.document != nil {
			C.FPDF_CloseDocument(s.document)
			s.document = nil
		}
		if s.input != nil {
			C.free(s.input)
			s.input = nil
		}
	})
}
