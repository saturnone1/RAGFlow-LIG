"""Strict conversion of the company's image/data OCR contract to parser blocks."""

from __future__ import annotations

import math


def _bbox(value):
    if not isinstance(value, (list, tuple)) or len(value) != 4:
        raise ValueError("Company OCR bbox must contain four coordinates")
    try:
        box = [float(v) for v in value]
    except (TypeError, ValueError) as exc:
        raise ValueError("Company OCR bbox contains non-numeric coordinates") from exc
    if not all(math.isfinite(v) and v >= 0 for v in box) or box[2] < box[0] or box[3] < box[1]:
        raise ValueError("Company OCR bbox is invalid")
    return box


def convert_response(body):
    if not isinstance(body, dict) or not isinstance(body.get("data"), dict):
        raise TypeError("Unsupported company OCR response: expected data object")
    blocks = []
    texts = []
    polygons = []
    for region in body["data"].values():
        if not isinstance(region, dict) or not isinstance(region.get("data"), list):
            raise TypeError("Unsupported company OCR region")
        box = _bbox(region.get("bbox"))
        lines = []
        for line in region["data"]:
            if not isinstance(line, dict) or not isinstance(line.get("text"), str):
                raise TypeError("Unsupported company OCR text line")
            left, top, right, bottom = _bbox(line.get("bbox"))
            text = line["text"].strip()
            if text:
                lines.append(text)
                texts.append(text)
                polygons.append([[left, top], [right, top], [right, bottom], [left, bottom]])
        if lines:
            blocks.append({"block_label": str(region.get("label", "text")), "block_content": "\n".join(lines), "block_bbox": box, "block_id": len(blocks), "block_order": len(blocks)})
    return {"layoutParsingResults": [{"prunedResult": {"parsing_res_list": blocks, "overall_ocr_res": {"rec_texts": texts, "rec_polys": polygons, "dt_polys": polygons}}}], "ocrResults": []}
