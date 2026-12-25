"""Extract page ranges without pypdf's eager Python page-tree expansion."""

import sys
from io import BytesIO
from threading import Lock

_PDFIUM_LOCK = sys.modules.setdefault("global_shared_lock_pdfplumber", Lock())


def slice_pdf(data: bytes, first: int, last: int) -> bytes:
    import pypdfium2 as pdfium

    # PDFium is not thread-safe. Protect native calls, releasing all handles
    # after each range; OCR and HTTP execution are outside this lock.
    with _PDFIUM_LOCK, pdfium.PdfDocument(data) as source:
        count = len(source)
        start = max(0, int(first))
        stop = min(count, max(start, int(last)))
        if start >= stop:
            raise ValueError(f"Empty PDF page range: {start}..{stop}")
        if start == 0 and stop == count:
            return data
        with pdfium.PdfDocument.new() as target:
            target.import_pages(source, pages=list(range(start, stop)))
            output = BytesIO()
            target.save(output)
            return output.getvalue()
