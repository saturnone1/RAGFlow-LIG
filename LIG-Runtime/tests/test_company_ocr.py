import unittest

from lig_runtime.company_ocr import convert_response
from lig_runtime.ocr_config import access_token, resolve


class CompanyOcrTests(unittest.TestCase):
    def test_saved_alias_precedes_environment(self):
        result = resolve({"paddleocr_api_url": "http://company/ocr"}, "paddleocr_base_url", "paddleocr_api_url", "PADDLEOCR_BASE_URL", environ={"PADDLEOCR_BASE_URL": "http://paddleocr:8080"})
        self.assertEqual(result, "http://company/ocr")

    def test_zero_is_not_treated_as_missing(self):
        self.assertEqual(resolve({"timeout": 0}, "timeout", default=600), 0)

    def test_remote_url_never_inherits_internal_token(self):
        self.assertIsNone(access_token({"paddleocr_api_url": "http://company/ocr"}))

    def test_korean_text_and_coordinates_are_not_duplicated(self):
        result = convert_response({"data": {"001": {"bbox": ["1", "2", "30", "40"], "label": "text", "data": [{"text": "한국어 시험", "bbox": [1, 2, 30, 40]}]}}})
        blocks = result["layoutParsingResults"][0]["prunedResult"]["parsing_res_list"]
        self.assertEqual([b["block_content"] for b in blocks], ["한국어 시험"])
        self.assertEqual(result["ocrResults"], [])

    def test_empty_page_is_valid_but_unknown_contract_is_not(self):
        self.assertEqual(convert_response({"data": {}})["ocrResults"], [])
        with self.assertRaises(TypeError):
            convert_response({"result": {}})

    def test_invalid_bbox_is_rejected(self):
        with self.assertRaises(ValueError):
            convert_response({"data": {"x": {"bbox": [0, 0, "NaN", 1], "data": []}}})
