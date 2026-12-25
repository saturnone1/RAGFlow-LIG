"""Apply document-run settings without overriding identity or storage ownership."""

from copy import deepcopy

_FIELDS = (
    "parser_id",
    "parser_config",
    "kb_parser_config",
    "language",
    "embd_id",
    "tenant_embd_id",
    "pagerank",
    "img2txt_id",
    "asr_id",
    "llm_id",
    "tenant_llm_id",
)


def apply_snapshot(task: dict, snapshot: object) -> None:
    if isinstance(snapshot, dict):
        for key in _FIELDS:
            if key in snapshot:
                task[key] = deepcopy(snapshot[key])
