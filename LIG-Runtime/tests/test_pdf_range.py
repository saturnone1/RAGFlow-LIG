from io import BytesIO
from concurrent.futures import ThreadPoolExecutor

import pytest
from pypdf import PdfReader, PdfWriter
from lig_runtime.pdf_range import slice_pdf


def fixture():
    writer = PdfWriter()
    for width in (100, 200, 300, 400):
        writer.add_blank_page(width=width, height=500)
    output = BytesIO()
    writer.write(output)
    return output.getvalue()


def test_range_preserves_page_order_and_dimensions():
    result = PdfReader(BytesIO(slice_pdf(fixture(), 1, 3)))
    assert [int(page.mediabox.width) for page in result.pages] == [200, 300]


def test_whole_document_is_not_rewritten():
    data = fixture()
    assert slice_pdf(data, 0, 100000) is data


def test_empty_range_is_rejected():
    with pytest.raises(ValueError, match="Empty PDF"):
        slice_pdf(fixture(), 4, 5)


def test_concurrent_native_calls_are_safe():
    data = fixture()
    with ThreadPoolExecutor(max_workers=4) as pool:
        results = list(pool.map(lambda _: slice_pdf(data, 2, 4), range(12)))
    assert all(len(PdfReader(BytesIO(result)).pages) == 2 for result in results)
