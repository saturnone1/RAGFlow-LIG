import ast
import asyncio
import logging
from types import SimpleNamespace
from unittest.mock import AsyncMock, MagicMock

from test_runtime_patch_contract import MANIFEST, ROOT


def test_executor_loses_lease_and_exits_before_another_write():
    relative = "rag/svr/task_executor.py"
    original = (ROOT / "RAGFlow" / relative).read_bytes().replace(b"\r\n", b"\n").decode()
    lines = original.splitlines(keepends=True)
    for edit in reversed(MANIFEST["files"][relative]["edits"]):
        lines[edit["start"]:edit["end"]] = edit["lines"]
    tree = ast.parse("".join(lines))
    function = next(node for node in tree.body if isinstance(node, ast.AsyncFunctionDef) and node.name == "_refresh_task_lease")
    stopped = MagicMock(side_effect=SystemExit(76))
    scope = {"asyncio": SimpleNamespace(sleep=AsyncMock()), "logging": logging, "os": SimpleNamespace(_exit=stopped), "TASK_LEASE_REFRESH_SECONDS": 1}
    exec(compile(ast.Module(body=[function], type_ignores=[]), relative, "exec"), scope)
    lease = SimpleNamespace(refresh=MagicMock(side_effect=[True, False]))
    try:
        asyncio.run(scope["_refresh_task_lease"](lease, "task"))
    except SystemExit as exit:
        assert exit.code == 76
    else:
        raise AssertionError("Executor did not stop after losing ownership")
    stopped.assert_called_once_with(76)
    assert lease.refresh.call_count == 2
