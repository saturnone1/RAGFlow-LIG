import ast
import asyncio
import copy
import logging
from contextlib import nullcontext
from types import SimpleNamespace
from unittest.mock import AsyncMock, MagicMock

import pytest
from lig_runtime import client_ocr, embedding_transition
from lig_runtime.generation_readers import SearchReaders
from test_runtime_patch_contract import MANIFEST, ROOT


def test_offline_user_yields_executor_without_ack_or_failure(monkeypatch):
    relative = "rag/svr/task_executor.py"
    lines = (ROOT / "RAGFlow" / relative).read_text(encoding="utf-8").splitlines(keepends=True)
    for edit in reversed(MANIFEST["files"][relative]["edits"]):
        lines[edit["start"]:edit["end"]] = edit["lines"]
    function = next(node for node in ast.parse("".join(lines)).body if isinstance(node, ast.AsyncFunctionDef) and node.name == "handle_task")
    messages, leases = [MagicMock(), MagicMock()], [MagicMock(), MagicMock()]
    tasks = [{"id": identity, "doc_id": identity, "task_type": "", "dataflow_id": "", "retry_count": 1} for identity in ("offline-alice", "online-bob")]

    async def execute(task):
        if task["id"] == "offline-alice":
            raise client_ocr.ClientOcrPending("offline")

    async def refresh(*_args):
        await asyncio.sleep(3600)

    monkeypatch.setenv("TE_RUN_MODE", "2")
    scope = dict(asyncio=asyncio, copy=copy, logging=logging, os=__import__("os"),  # noqa: C408 -- named execution globals
                 DONE_TASKS=0, FAILED_TASKS=0, CURRENT_TASKS={},
                 collect=AsyncMock(side_effect=[(messages[i], tasks[i], leases[i]) for i in range(2)]),
                 TASK_TYPE_TO_PIPELINE_TASK_TYPE={}, PipelineTaskType=SimpleNamespace(PARSE="parse"),
                 set_llm_request_context=lambda **kw: None, normalize_llm_user_id=lambda value: value,
                 reset_llm_request_context=lambda value: None, _refresh_task_lease=refresh,
                 _redact_task_user=lambda task: task, set_recording_context=lambda ctx: None,
                 NullRecordingContext=MagicMock, do_handle_task=execute,
                 ClientOcrPending=client_ocr.ClientOcrPending, TaskCanceledException=type("Canceled", (Exception,), {}),
                 TaskService=MagicMock(), set_progress=MagicMock(), _KB_FANOUT_TASK_TYPES=set(),
                 PipelineOperationLogService=MagicMock(), get_recording_context=MagicMock())
    exec(compile(ast.Module(body=[function], type_ignores=[]), relative, "exec"), scope)  # noqa: S102 -- trusted pinned source under test

    async def run():
        assert await scope["handle_task"]()
        messages[0].ack.assert_not_called()
        leases[0].release.assert_called_once()
        assert scope["FAILED_TASKS"] == scope["DONE_TASKS"] == 0
        assert not scope["CURRENT_TASKS"]
        assert await scope["handle_task"]()
        messages[1].ack.assert_called_once()
        assert scope["DONE_TASKS"] == 1 and scope["FAILED_TASKS"] == 0
    asyncio.run(run())


def test_reembedding_round_visits_other_users_even_after_one_failure(monkeypatch):
    visited = []
    def process(dataset):
        visited.append(dataset.id)
        if dataset.id == "alice":
            raise RuntimeError("offline model")
        return True
    monkeypatch.setattr(embedding_transition, "process_dataset", process)
    monkeypatch.setattr(embedding_transition, "collect_retired_indexes", lambda identity: None)
    assert embedding_transition.run_round([SimpleNamespace(id=name) for name in ("alice", "bob", "carol")])
    assert visited == ["alice", "bob", "carol"]


def test_reader_leases_are_distinct_and_released_per_request():
    redis = MagicMock()
    alice = SearchReaders({"dataset": "old-index"}, redis)
    bob = SearchReaders({"dataset": "old-index"}, redis)
    assert alice.identity != bob.identity
    try:
        alice.start()
        bob.start()
        redis.pipeline.return_value.__enter__.return_value.zadd.assert_any_call(
            "lig:index-readers:dataset:old-index", {alice.identity: pytest.approx(__import__("time").time() + 180, abs=2)})
        alice.lost.set()
        with pytest.raises(RuntimeError, match="lease was lost"):
            alice.check()
        bob.check()
    finally:
        alice.close()
        bob.close()
    redis.zrem.assert_any_call("lig:index-readers:dataset:old-index", alice.identity)
    redis.zrem.assert_any_call("lig:index-readers:dataset:old-index", bob.identity)


def test_expired_reader_cannot_recreate_a_lease_after_index_collection():
    redis = MagicMock()
    redis.eval.return_value = 0
    reader = SearchReaders({"dataset": "retired"}, redis)
    with pytest.raises(RuntimeError, match="expired"):
        reader._refresh()
    redis.pipeline.assert_not_called()


def test_gc_protects_live_searches_and_only_deletes_expired_retired_indexes(monkeypatch):
    import sys
    kb = SimpleNamespace(id="kb", tenant_id="owner", parser_config={"_lig_index_generation": {
        "id": "current", "history": [{"id": "busy", "retired_at": 1}, {"id": "idle", "retired_at": 1}, {"id": "unknown-age"}]}})
    database, model = MagicMock(), MagicMock()
    model.select.return_value.where.return_value.for_update.return_value.first.return_value = kb
    store, redis = MagicMock(), MagicMock()
    redis.zcount.side_effect = [1, 0]
    monkeypatch.setitem(sys.modules, "api.db.db_models", SimpleNamespace(DB=database, Knowledgebase=model))
    monkeypatch.setitem(sys.modules, "common", SimpleNamespace(settings=SimpleNamespace(docStoreConn=SimpleNamespace(backend=store))))
    monkeypatch.setitem(sys.modules, "rag.nlp.search", SimpleNamespace(index_name=lambda owner: "ragflow_" + owner))
    monkeypatch.setitem(sys.modules, "rag.utils.redis_conn", SimpleNamespace(REDIS_CONN=SimpleNamespace(REDIS=redis)))
    monkeypatch.setattr("lig_runtime.dataset_mutation.DatasetMutation", lambda *a, **kw: nullcontext())
    embedding_transition.collect_retired_indexes("kb")
    store.delete_idx.assert_called_once_with("ragflow_owner", "idle")
    saved = model.update.call_args.kwargs["parser_config"]["_lig_index_generation"]["history"]
    assert [row["id"] for row in saved] == ["busy", "unknown-age"]
    assert saved[1]["retired_at"] > 1


def test_unavailable_client_yields_before_submission(monkeypatch):
    monkeypatch.setattr(client_ocr, "load_device", lambda *args: {"url": "https://192.168.1.2:42320", "certificate": "public", "token": "x"})
    monkeypatch.setattr("lig_runtime.pdf_range.slice_pdf", lambda value, *args: value)
    monkeypatch.setattr(client_ocr, "device_session", lambda config: nullcontext(MagicMock()))
    monkeypatch.setattr(client_ocr, "check_device", MagicMock(side_effect=client_ocr.DeviceUnavailable()))
    token = client_ocr._OWNER.set("alice")
    try:
        with pytest.raises(client_ocr.ClientOcrPending):
            client_ocr.parse_on_device("fixture.pdf", binary=b"%PDF-test", layout_recognizer="Client-DeepDOC")
    finally:
        client_ocr._OWNER.reset(token)
