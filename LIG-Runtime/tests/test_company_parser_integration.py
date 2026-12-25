"""Use the actual pinned parser against a fake company gateway; no private data."""
import io
import json
from types import SimpleNamespace
from unittest.mock import patch

import pytest
from pypdf import PdfWriter

from deepdoc.parser.paddleocr_parser import PaddleOCRConfig, PaddleOCRParser
from rag.llm.ocr_model import PaddleOCROcrModel
from rag.llm.embedding_model import OpenAI_APIEmbed


def test_saved_company_url_and_token_beat_environment(monkeypatch):
    monkeypatch.setenv("PADDLEOCR_BASE_URL", "http://paddleocr:8080")
    monkeypatch.setenv("PADDLEOCR_ACCESS_TOKEN", "internal-only")
    model = PaddleOCROcrModel(json.dumps({"paddleocr_api_url": "http://company/ocr", "paddleocr_access_token": "company-only", "paddleocr_api_mode": "company-image", "paddleocr_request_timeout": 0}), "company")
    assert model.base_url == "http://company/ocr"
    assert model.access_token == "company-only"
    assert model.request_timeout == 0
    no_token = PaddleOCROcrModel({"paddleocr_api_url": "http://other-company/ocr"}, "company")
    assert no_token.access_token is None


def test_actual_parser_renders_pages_and_converts_company_result_once():
    writer = PdfWriter()
    writer.add_blank_page(width=200, height=300)
    writer.add_blank_page(width=200, height=300)
    binary = io.BytesIO()
    writer.write(binary)
    response = {"data": {"001": {"bbox": ["10", "20", "60", "80"], "label": "text", "data": [{"text": "한국어 합성 문서", "bbox": [10, 20, 60, 80]}]}}}
    requests = []

    def post(url, **kwargs):
        requests.append((url, kwargs))
        assert set(kwargs["json"]) == {"image"}
        assert kwargs["headers"]["Authorization"] == "Bearer test-only"
        assert kwargs["timeout"] == (10, None)
        assert kwargs["allow_redirects"] is False
        return SimpleNamespace(status_code=200, json=lambda: response)

    parser = PaddleOCRParser(base_url="http://company/ocr", access_token="test-only", algorithm="PP-OCRv5", api_mode="company-image", direct_workers=2, request_timeout=0)
    with patch("deepdoc.parser.paddleocr_parser.requests.post", side_effect=post):
        sections, tables = parser.parse_pdf("synthetic.pdf", binary=binary.getvalue())
    assert len(requests) == 2
    assert [item[0] for item in sections] == ["한국어 합성 문서"] * 2
    assert tables == []


def test_embedding_query_instruction_and_dimension_validation(monkeypatch):
    model = OpenAI_APIEmbed("test-only", "/home/work/AILAB/EmbeddingModels/Qwen3-Embedding-8B", "http://company/v1")
    sent = []
    def create(**kwargs):
        sent.append(kwargs)
        return SimpleNamespace(data=[SimpleNamespace(index=0, embedding=[0.0] * 4096)], usage=SimpleNamespace(total_tokens=1))
    model.client = SimpleNamespace(embeddings=SimpleNamespace(create=create))
    model.encode(["문서 본문"])
    model.encode_queries("검색 질문")
    assert sent[0]["input"] == ["문서 본문"]
    assert sent[1]["input"][0].count("Instruct:") == 1
    assert sent[1]["input"][0].endswith("Query:검색 질문")
    monkeypatch.setenv("LIG_QWEN_QUERY_INSTRUCTION", "")
    model.encode_queries("서버에서 지시문 처리")
    assert sent[2]["input"] == ["서버에서 지시문 처리"]
    model.client.embeddings.create = lambda **kwargs: SimpleNamespace(data=[SimpleNamespace(index=0, embedding=[1.0])], usage=None)
    with pytest.raises(Exception, match="4096"):
        model.encode(["문서"])


def test_company_mode_is_explicit_not_auto_inferred():
    cfg = PaddleOCRConfig.from_dict({"base_url": "http://company/ocr", "api_mode": "company-image", "request_timeout": 0})
    assert cfg.api_mode == "company-image"
    assert cfg.request_timeout == 0


def test_registration_checks_actual_text_but_runtime_check_is_local():
    model = PaddleOCROcrModel({"paddleocr_api_url": "http://company/ocr", "paddleocr_api_mode": "company-image"}, "company")
    with patch("deepdoc.parser.paddleocr_parser.requests.post") as post:
        assert model.check_available() == (True, "")
        post.assert_not_called()
        post.return_value = SimpleNamespace(status_code=200, json=lambda: {"data": {}})
        assert model.verify_connection()[0] is False
        assert post.call_count == 1
        assert post.call_args.kwargs["timeout"][1] > 0
