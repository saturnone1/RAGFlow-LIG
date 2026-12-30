#ifndef RAGFLOW_PDF_BUFFER_H
#define RAGFLOW_PDF_BUFFER_H

#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef struct FPDF_DOCUMENT__* FPDF_DOCUMENT;
typedef struct FPDF_FILEWRITE_ {
    int version;
    int (*WriteBlock)(struct FPDF_FILEWRITE_*, const void*, unsigned long);
} FPDF_FILEWRITE;
extern int FPDF_SaveAsCopy(FPDF_DOCUMENT, FPDF_FILEWRITE*, unsigned long);

typedef struct {
    FPDF_FILEWRITE writer;
    unsigned char* data;
    size_t size;
    size_t capacity;
} ragflow_pdf_buffer;

static int ragflow_pdf_write(FPDF_FILEWRITE* writer, const void* data, unsigned long size) {
    ragflow_pdf_buffer* buffer = (ragflow_pdf_buffer*)writer;
    if ((size_t)size > SIZE_MAX - buffer->size) return 0;
    size_t required = buffer->size + (size_t)size;
    if (required > buffer->capacity) {
        size_t capacity = required;
        if (buffer->capacity <= SIZE_MAX / 2 && buffer->capacity * 2 > capacity)
            capacity = buffer->capacity * 2;
        unsigned char* resized = (unsigned char*)realloc(buffer->data, capacity);
        if (!resized) return 0;
        buffer->data = resized;
        buffer->capacity = capacity;
    }
    if (size) memcpy(buffer->data + buffer->size, data, (size_t)size);
    buffer->size = required;
    return 1;
}

static int ragflow_pdf_save(FPDF_DOCUMENT document, ragflow_pdf_buffer* buffer, unsigned long flags) {
    buffer->writer.version = 1;
    buffer->writer.WriteBlock = ragflow_pdf_write;
    return FPDF_SaveAsCopy(document, &buffer->writer, flags);
}

#endif
