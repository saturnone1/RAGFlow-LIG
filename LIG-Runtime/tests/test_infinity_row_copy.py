import ast
import copy
import json
import re
from types import SimpleNamespace
from unittest.mock import MagicMock

import pytest
from test_runtime_patch_contract import MANIFEST, ROOT


def insert_function():
    relative = "rag/utils/infinity_conn.py"
    lines = (ROOT / "RAGFlow" / relative).read_text(encoding="utf-8").splitlines(keepends=True)
    for edit in reversed(MANIFEST["files"][relative]["edits"]):
        lines[edit["start"]:edit["end"]] = edit["lines"]
    tree = ast.parse("".join(lines))
    cls = next(node for node in tree.body if isinstance(node, ast.ClassDef) and node.name == "InfinityConnection")
    function = next(node for node in cls.body if isinstance(node, ast.FunctionDef) and node.name == "insert")
    namespace = {"copy": copy, "json": json, "re": re, "_JSON_LIST_FIELDS": frozenset()}
    exec(compile(ast.Module(body=[function], type_ignores=[]), relative, "exec"), namespace)
    return namespace["insert"]


def backend():
    table = MagicMock()
    table.show_columns.return_value.rows.return_value = [
        ("title_kwd", "Varchar", "", None),
        ("aliases", "Json", "[]", None),
        ("q_8_vec", "Embedding(float,8)", None, None),
    ]
    pool = MagicMock()
    pool.get_conn.return_value.get_database.return_value.get_table.return_value = table
    pool.get_conn.return_value.get_database.return_value.list_tables.return_value.table_names = ["index_dataset"]
    source = SimpleNamespace(connPool=pool, dbName="default", logger=MagicMock(),
        field_keyword=lambda key: key.endswith("_kwd"),
        list2str=lambda value, sep=" ": value if isinstance(value, str) else sep.join(value))
    return source, table


def test_full_row_copy_encodes_empty_keyword_and_json_defaults():
    source, table = backend()
    row = {"id": "a", "title_kwd": [], "docnm_kwd": "doc", "aliases": [], "q_8_vec": [1.0] * 8}
    assert insert_function()(source, [row], "index", "dataset") == []
    written = table.insert.call_args.args[0][0]
    assert written["title_kwd"] == ""
    assert json.loads(written["aliases"]) == []
    assert row["aliases"] == []


def test_invalid_empty_array_is_rejected_before_deleting_existing_rows():
    source, table = backend()
    with pytest.raises(ValueError, match="unexpected"):
        insert_function()(source, [{"id": "a", "unexpected": []}], "index", "dataset")
    table.delete.assert_not_called()
    table.insert.assert_not_called()
