"""Resolve saved OCR settings without leaking bundled credentials into remote calls."""

from __future__ import annotations

import os
from collections.abc import Mapping


def resolve(config: Mapping, *keys: str, default=None, environ=None):
    environment = os.environ if environ is None else environ
    for key in keys:
        if key in config and config[key] not in (None, ""):
            return config[key]
    for key in keys:
        if key.isupper() and environment.get(key) not in (None, ""):
            return environment[key]
    return default


def saved_url(config: Mapping):
    return resolve(config, "paddleocr_base_url", "paddleocr_api_url", "PADDLEOCR_BASE_URL", "PADDLEOCR_API_URL", environ={})


def access_token(config: Mapping):
    # An explicitly selected endpoint must never inherit a different endpoint's token.
    environment = {} if saved_url(config) else None
    return resolve(config, "paddleocr_access_token", "PADDLEOCR_ACCESS_TOKEN", environ=environment)
