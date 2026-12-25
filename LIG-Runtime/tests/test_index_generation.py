import asyncio
from types import SimpleNamespace, ModuleType
from unittest.mock import MagicMock
from contextlib import nullcontext

import pytest
from lig_runtime.index_generation import INDEX_STATE, TRANSITION, physical_id, model_fingerprint, GenerationStore, pin_search_generation
from lig_runtime.embedding_transition import preserve_index_state, _reembed


def test_model_fingerprint_does_not_include_credentials():
    config = {"llm_name": "qwen", "llm_factory": "vllm", "api_base": "http://local/v1", "lig_model_id": "a", "api_key": "one"}
    assert model_fingerprint(config) == model_fingerprint({**config, "api_key": "two"})
    assert model_fingerprint(config) != model_fingerprint({**config, "lig_model_id": "b"})


def test_old_query_uses_retained_generation_after_switch():
    config = {INDEX_STATE: {"id": "new-index", "model": "new-model", "history": [{"id": "old-index", "model": "old-model"}]}}
    assert physical_id("dataset", config, "old-model") == "old-index"
    assert physical_id("dataset", config, "new-model") == "new-index"
    with pytest.raises(RuntimeError, match="does not match"):
        physical_id("dataset", config, "another-model")


def test_client_cannot_replace_internal_generation_metadata():
    previous = {INDEX_STATE: {"id": "owned"}, TRANSITION: {"phase": "copying"}}
    result = preserve_index_state({INDEX_STATE: {"id": "foreign"}, "dpi": 144}, previous)
    assert result == {**previous, "dpi": 144}
    result[INDEX_STATE]["id"] = "changed"
    assert previous[INDEX_STATE]["id"] == "owned"
    assert preserve_index_state(previous, {}) == {}


def test_reembedding_preserves_ids_content_metadata_and_changes_vector_dimension():
    model = SimpleNamespace(max_length=100, encode=lambda texts: ([[1.0, 2.0] for _ in texts], 1))
    rows = [{"id": "chunk", "content_with_weight": "hello", "q_3_vec": [3, 3, 3], "meta_fields": {"owner": "a"}}]
    assert _reembed(rows, model, {"filename_embd_weight": 0}) == 2
    assert rows == [{"id": "chunk", "content_with_weight": "hello", "q_2_vec": [1.0, 2.0], "meta_fields": {"owner": "a"}}]


def test_unknown_embedding_input_fails_without_overwriting_old_vector():
    rows = [{"id": "chunk", "q_3_vec": [1, 2, 3]}]
    with pytest.raises(ValueError, match="no reproducible"):
        _reembed(rows, SimpleNamespace(max_length=100), {})
    assert rows[0]["q_3_vec"] == [1, 2, 3]


def test_nonvector_metadata_row_retains_zero_vector_semantics():
    model = SimpleNamespace(max_length=100, encode=lambda texts: ([[1.0, 2.0] for _ in texts], 1))
    rows = [{"id": "metadata", "q_3_vec": [0, 0, 0]}]
    _reembed(rows, model, {})
    assert rows == [{"id": "metadata", "q_2_vec": [0.0, 0.0]}]


def fake_database(monkeypatch, rows):
    monkeypatch.setattr("lig_runtime.index_generation.mutation_scope", lambda *args, **kwargs: nullcontext())
    module = ModuleType("api.db.db_models")
    module.DB = MagicMock()
    module.Knowledgebase = MagicMock()
    module.Knowledgebase.select.return_value.where.return_value.__iter__.side_effect = lambda: iter(rows)
    module.Knowledgebase.select.return_value.where.return_value.for_update.return_value.__iter__.side_effect = lambda: iter(rows)
    monkeypatch.setitem(__import__("sys").modules, "api.db.db_models", module)
    monkeypatch.setitem(__import__("sys").modules, "rag.utils.redis_conn", SimpleNamespace(REDIS_CONN=SimpleNamespace(REDIS=MagicMock())))


def test_router_preserves_logical_chunk_ownership(monkeypatch):
    fake_database(monkeypatch, [SimpleNamespace(id="logical", parser_config={INDEX_STATE: {"id": "physical"}})])
    class Backend:
        def insert(self, rows, index_name, knowledgebase_id=None):
            return rows, index_name, knowledgebase_id
    row = {"kb_id": "logical", "id": "chunk"}
    result = GenerationStore(Backend()).insert([row], "ragflow_owner", "logical")
    assert result == ([row], "ragflow_owner", "physical")
    assert row["kb_id"] == "logical"


def test_source_mutations_are_rejected_only_during_copy(monkeypatch):
    fake_database(monkeypatch, [SimpleNamespace(id="logical", parser_config={TRANSITION: {"phase": "copying"}})])
    class Backend:
        def delete(self, condition, index_name, dataset_id):
            raise AssertionError("Must not mutate the stable source index")
    with pytest.raises(RuntimeError, match="retry"):
        GenerationStore(Backend()).delete({}, "ragflow_owner", "logical")


def test_query_generation_remains_pinned_across_await(monkeypatch):
    fingerprint = model_fingerprint({"lig_model_id": "old"})
    row = SimpleNamespace(id="logical", parser_config={INDEX_STATE: {"id": "physical", "model": fingerprint}})
    fake_database(monkeypatch, [row])
    class Backend:
        def search(self, knowledgebase_ids):
            return knowledgebase_ids
    store = GenerationStore(Backend())
    @pin_search_generation
    async def search(kb_ids, emb_mdl):
        row.parser_config = {INDEX_STATE: {"id": "changed", "model": "new"}}
        await asyncio.sleep(0)
        return store.search(kb_ids)
    assert asyncio.run(search(["logical"], SimpleNamespace(model_config={"lig_model_id": "old"}))) == ["physical"]
