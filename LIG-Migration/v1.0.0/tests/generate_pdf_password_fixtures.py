"""Generate independent PDF encryption fixtures, not runtime parser code.

Requires pypdf==7.1.1 and cryptography==50.0.2. Passwords below are public test data.
"""

import base64
import io
import json
from pathlib import Path

from pypdf import PdfReader, PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject


def pdf_bytes(algorithm=None, password="open-password"):
    writer = PdfWriter()
    page = writer.add_blank_page(width=595, height=842)
    font = DictionaryObject({
        NameObject("/Type"): NameObject("/Font"),
        NameObject("/Subtype"): NameObject("/Type1"),
        NameObject("/BaseFont"): NameObject("/Helvetica"),
    })
    page[NameObject("/Resources")] = DictionaryObject({
        NameObject("/Font"): DictionaryObject({NameObject("/F1"): writer._add_object(font)})
    })
    stream = DecodedStreamObject()
    stream.set_data(b"BT /F1 12 Tf 72 720 Td (PDF password regression) Tj ET")
    page[NameObject("/Contents")] = writer._add_object(stream)
    if algorithm:
        writer.encrypt(password, "owner-password", algorithm=algorithm)
    output = io.BytesIO()
    writer.write(output)
    data = output.getvalue()
    reader = PdfReader(io.BytesIO(data))
    if algorithm:
        assert reader.decrypt(password)
    assert len(reader.pages) == 1
    assert "PDF password regression" in reader.pages[0].extract_text()
    return base64.b64encode(data).decode("ascii")


fixtures = {"plain": pdf_bytes()}
for algorithm in ("RC4-40", "RC4-128", "AES-128", "AES-256-R5", "AES-256"):
    fixtures[algorithm] = pdf_bytes(algorithm)
fixtures["permissions"] = pdf_bytes("AES-256", "")
fixtures["unicode"] = pdf_bytes("AES-256", "한글 암호 🔐")
target = Path(__file__).resolve().parents[1] / "overlay/internal/deepdoc/parser/pdf/pdfium/testdata/passwords.json"
target.parent.mkdir(parents=True, exist_ok=True)
target.write_text(json.dumps(fixtures, indent=2) + "\n", encoding="utf-8")
print(f"Generated and independently reopened {len(fixtures)} public PDF test fixtures.")
