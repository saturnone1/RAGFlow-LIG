"""Durable rolling re-embedding of an Infinity dataset, keeping old search live."""

import copy
import logging
import os
import re
import threading
import time
import uuid
from pathlib import Path

from lig_runtime.index_generation import (
    INDEX_STATE,
    TRANSITION,
    model_fingerprint,
    physical_id,
)

logger = logging.getLogger(__name__)


class LeaseLost(RuntimeError):
    pass


def _touch_liveness():
    root = Path("/tmp/lig-embedding-heartbeats")
    root.mkdir(exist_ok=True)
    (root / str(os.getpid())).write_text(
        os.environ.get("LIG_WORKER_BOOT_ID", ""), encoding="ascii"
    )


def _model_identity(model_id: str, tenant_id: str) -> dict:
    """Read non-secret identity without connection-closing service decorators."""
    import json

    from api.db.db_models import TenantModel, TenantModelInstance, TenantModelProvider

    model = TenantModel.get_or_none(id=model_id)
    if model is None and isinstance(model_id, str) and "@" in model_id:
        from api.db.joint_services.tenant_model_service import split_model_name

        name, instance_name, provider_name = split_model_name(model_id)
        candidates = list(
            TenantModel.select()
            .join(
                TenantModelInstance,
                on=(TenantModel.instance_id == TenantModelInstance.id),
            )
            .join(
                TenantModelProvider,
                on=(TenantModel.provider_id == TenantModelProvider.id),
            )
            .where(
                (TenantModelProvider.tenant_id == tenant_id)
                & (TenantModelProvider.provider_name == provider_name)
                & (TenantModelInstance.instance_name == instance_name)
                & (TenantModel.model_name == name)
                & ((TenantModel.model_type.bin_and(2)) != 0)
            )
        )
        if len(candidates) == 1:
            model = candidates[0]
    if model is None:
        raise LookupError("Dataset embedding model record is unavailable")
    instance = TenantModelInstance.get_or_none(id=model.instance_id)
    provider = TenantModelProvider.get_or_none(id=model.provider_id)
    if instance is None or provider is None:
        raise LookupError("Dataset embedding model instance or provider is unavailable")
    extra = json.loads(instance.extra) if instance.extra else {}
    return {
        "lig_model_id": model.id,
        "llm_name": model.model_name,
        "llm_factory": provider.provider_name,
        "api_base": extra.get("base_url", ""),
    }


def preserve_index_state(incoming: dict, previous: dict) -> dict:
    result = copy.deepcopy(incoming)
    for key in (INDEX_STATE, TRANSITION):
        result.pop(key, None)
        if key in previous:
            result[key] = copy.deepcopy(previous[key])
    return result


def stage_model_change(req: dict, kb) -> None:
    """Keep effective model/index unchanged until background validation succeeds."""
    from common import settings

    previous = kb.parser_config or {}
    config = preserve_index_state(req.get("parser_config", previous), previous)
    target = req.get("tenant_embd_id")
    current = kb.tenant_embd_id or kb.embd_id
    if not current and not kb.chunk_num:
        req["parser_config"] = config
        return
    old_config = _model_identity(current, kb.tenant_id) if target else None
    current = old_config["lig_model_id"] if old_config else current
    if target and target != current:
        if (
            settings.DOC_ENGINE != "infinity"
            or os.environ.get("API_PROXY_SCHEME", "python").lower() != "python"
        ):
            raise ValueError(
                "Rolling embedding transitions require the Python API and Infinity engine."
            )
        target_config = _model_identity(target, kb.tenant_id)
        existing = previous.get(TRANSITION)
        if (
            existing
            and existing.get("target") != target
            and existing.get("phase") != "failed"
        ):
            raise ValueError(
                "Another embedding transition is active. Finish or retry that transition first."
            )
        if not existing or existing.get("phase") == "failed":
            config[TRANSITION] = {
                "job": uuid.uuid4().hex,
                "index": existing["index"] if existing else uuid.uuid4().hex,
                "target": target,
                "target_ref": req["embd_id"],
                "target_name": target_config["llm_name"],
                "model": model_fingerprint(target_config),
                "source_model": previous.get(INDEX_STATE, {}).get("model")
                or model_fingerprint(old_config),
                "source": physical_id(kb.id, previous),
                "phase": "waiting",
                "offset": 0,
            }
        req.pop("embd_id", None)
        req.pop("tenant_embd_id", None)
    elif previous.get(TRANSITION) and "embd_id" in req:
        # A full settings form still contains the effective old model while a
        # staged transition is running. Do not accidentally cancel that job.
        req.pop("embd_id", None)
        req.pop("tenant_embd_id", None)
    req["parser_config"] = config


def _persist(kb_id: str, job: str, **updates) -> bool:
    from api.db.db_models import DB, Knowledgebase

    with DB.atomic():
        row = Knowledgebase.select().where(Knowledgebase.id == kb_id).for_update().get()
        config = copy.deepcopy(row.parser_config or {})
        transition = config.get(TRANSITION)
        if (
            not transition
            or transition.get("job") != job
            or transition.get("phase") == "canceling"
        ):
            return False
        transition.update(updates)
        Knowledgebase.update(parser_config=config).where(
            Knowledgebase.id == kb_id
        ).execute()
        return True


def _reembed(rows: list[dict], model, parser_config: dict) -> int:
    import numpy as np
    from common.token_utils import truncate

    texts = []
    zero_rows = []
    for row in rows:
        text = (
            "\n".join(row.get("question_kwd") or [])
            or row.get("content_with_weight")
            or row.get("graph_text")
        )
        if not isinstance(text, str) or not text.strip():
            original = [
                value for key, value in row.items() if re.fullmatch(r"q_\d+_vec", key)
            ]
            if not original or any(np.asarray(vector).any() for vector in original):
                raise ValueError(
                    "A stored row has no reproducible embedding input; its source index has been preserved."
                )
            zero_rows.append(len(texts))
            text = "None"
        texts.append(
            truncate(
                re.sub(r"</?(table|td|caption|tr|th)( [^<>]{0,12})?>", " ", text),
                model.max_length - 10,
            )
        )
    vectors, _ = model.encode(texts)
    vectors = np.asarray(vectors)
    if vectors.ndim != 2 or len(vectors) != len(rows) or not np.isfinite(vectors).all():
        raise ValueError("Embedding response is incomplete or non-finite")
    weight = parser_config.get("filename_embd_weight", 0.1)
    weight = 0.1 if weight is None else float(weight)
    if weight:
        titles, _ = model.encode([row.get("docnm_kwd") or "Title" for row in rows])
        titles = np.asarray(titles)
        if titles.shape != vectors.shape or not np.isfinite(titles).all():
            raise ValueError(
                "Title embedding dimensions differ from content embeddings"
            )
        vectors = weight * titles + (1 - weight) * vectors
    for index in zero_rows:
        vectors[index] = 0
    dimension = vectors.shape[1]
    for row, vector in zip(rows, vectors):
        for key in list(row):
            if re.fullmatch(r"q_\d+_vec", key):
                del row[key]
        row[f"q_{dimension}_vec"] = vector.tolist()
    return dimension


def process_dataset(kb):
    from api.db.db_models import DB, Document, Knowledgebase, Task
    from api.db.joint_services.tenant_model_service import get_model_config_by_id
    from api.db.services.llm_service import LLMBundle
    from api.db.services.task_service import has_canceled
    from common import settings
    from common.constants import LLMType, TaskStatus
    from common.doc_store.doc_store_base import OrderByExpr
    from rag.nlp.search import index_name
    from rag.utils.redis_conn import RedisDistributedLock

    state = copy.deepcopy((kb.parser_config or {}).get(TRANSITION, {}))
    if not state or state.get("phase") == "failed":
        return
    lease = RedisDistributedLock(
        f"lig:embedding-transition:{kb.id}", timeout=180, blocking_timeout=0
    )
    if not lease.acquire():
        return
    model = None
    heartbeat_stop = threading.Event()
    lease_lost = threading.Event()

    def refresh_lease():
        from rag.utils.redis_conn import REDIS_CONN

        refresh_at = time.monotonic() + 30
        while not heartbeat_stop.wait(1):
            if state["phase"] != "canceling" and REDIS_CONN.get(
                f"lig:embedding-cancel:{kb.id}:{state['job']}"
            ):
                logger.info(
                    "Canceling embedding transition process for dataset %s", kb.id
                )
                lease.release()
                os._exit(75)
            if time.monotonic() < refresh_at:
                continue
            refresh_at = time.monotonic() + 30
            if not lease.refresh():
                lease_lost.set()
                return

    heartbeat = threading.Thread(target=refresh_lease, daemon=True)
    heartbeat.start()
    try:
        store = settings.docStoreConn.backend
        if state["phase"] == "canceling":
            from rag.nlp.search import index_name

            with DB.atomic():
                current = (
                    Knowledgebase.select()
                    .where(Knowledgebase.id == kb.id)
                    .for_update()
                    .get()
                )
                config = copy.deepcopy(current.parser_config or {})
                if (
                    config.get(TRANSITION, {}).get("job") == state["job"]
                    and config[TRANSITION]["phase"] == "canceling"
                ):
                    store.delete_idx(index_name(kb.tenant_id), state["index"])
                    del config[TRANSITION]
                    Knowledgebase.update(parser_config=config).where(
                        Knowledgebase.id == kb.id
                    ).execute()
            return
        if state["phase"] == "waiting":
            from lig_runtime.dataset_mutation import DatasetBusy, DatasetMutation

            try:
                with DatasetMutation(kb.id, allow_frozen=True):
                    running = (
                        Document.select()
                        .where(
                            (Document.kb_id == kb.id)
                            & (Document.run == TaskStatus.RUNNING.value)
                        )
                        .exists()
                    )
                    unfinished_rows = list(
                        Task.select(Task.id)
                        .join(Document, on=(Task.doc_id == Document.id))
                        .where(
                            (Document.kb_id == kb.id)
                            & (Task.progress >= 0)
                            & (Task.progress < 1)
                        )
                    )
                    unfinished = any(
                        not has_canceled(task.id) for task in unfinished_rows
                    )
                    if running or unfinished:
                        return
                    if not _persist(kb.id, state["job"], phase="copying"):
                        return
            except DatasetBusy:
                return
            state["phase"] = "copying"
        config = get_model_config_by_id(
            kb.tenant_id, LLMType.EMBEDDING, state["target"]
        )
        if model_fingerprint(config) != state["model"]:
            raise ValueError(
                "Target model profile changed after staging; retry with its current configuration."
            )
        model = LLMBundle(kb.tenant_id, config, kb.language)
        if hasattr(model.mdl, "fail_fast"):
            # A failed shadow build is retried by an explicit save, not by
            # keeping the original index frozen in an unlimited HTTP loop.
            model.mdl.fail_fast = True
        index = index_name(kb.tenant_id)
        if state["offset"] == 0:
            store.delete_idx(index, state["index"])
        fields = []
        if store.index_exist(index, state["source"]):
            connection = store.connPool.get_conn()
            try:
                table = connection.get_database(store.dbName).get_table(
                    f"{index}_{state['source']}"
                )
                fields = [name for name, *_ in table.show_columns().rows()]
            finally:
                store.connPool.release_conn(connection)
        fields.extend(
            [
                "docnm_kwd",
                "content_with_weight",
                "important_kwd",
                "question_kwd",
                "authors_tks",
            ]
        )
        fields = list(dict.fromkeys(fields))
        offset = state["offset"]
        dimension = state.get("dimension")
        batch = max(1, settings.EMBEDDING_BATCH_SIZE)
        while True:
            _touch_liveness()
            if lease_lost.is_set() or not lease.refresh():
                raise LeaseLost("Embedding transition lease was lost")
            if fields and store.index_exist(index, state["source"]):
                result = store.search(
                    fields,
                    [],
                    {},
                    [],
                    OrderByExpr().asc("id"),
                    offset,
                    batch,
                    index,
                    [state["source"]],
                )
                records = store.get_fields(result, fields)
                rows = [
                    {**values, "id": identity} for identity, values in records.items()
                ]
            else:
                rows = []
            if not rows:
                break
            dimension = _reembed(rows, model, kb.parser_config or {})
            if lease_lost.is_set() or not lease.refresh():
                raise LeaseLost(
                    "Embedding transition lease was lost after model request"
                )
            with DB.atomic():
                live = (
                    Knowledgebase.select()
                    .where(Knowledgebase.id == kb.id)
                    .for_update()
                    .get()
                )
                live_transition = (live.parser_config or {}).get(TRANSITION, {})
                if (
                    live_transition.get("job") != state["job"]
                    or live_transition.get("phase") != "copying"
                ):
                    return
                if offset == 0:
                    store.create_idx(index, state["index"], dimension, kb.parser_id)
                errors = store.insert(rows, index, state["index"])
                if errors:
                    raise RuntimeError("Shadow index insert failed")
            offset += len(rows)
            if not _persist(kb.id, state["job"], offset=offset, dimension=dimension):
                return
            # Give every other dataset one batch before coming back to this one.
            # Durable offset + per-dataset lease also survive coordinator restarts.
            return True
        probe, _ = model.encode_queries("LIG embedding index validation")
        if not len(probe):
            raise ValueError("Target model query embedding is empty")
        if offset and len(probe) != dimension:
            raise ValueError("Target model query and document vector dimensions differ")
        if lease_lost.is_set() or not lease.refresh():
            raise LeaseLost("Embedding transition lease was lost before activation")
        with DB.atomic():
            current = (
                Knowledgebase.select()
                .where(Knowledgebase.id == kb.id)
                .for_update()
                .get()
            )
            config = copy.deepcopy(current.parser_config or {})
            live_transition = config.get(TRANSITION, {})
            if (
                live_transition.get("job") != state["job"]
                or live_transition.get("phase") != "copying"
            ):
                return
            store.create_idx(index, state["index"], len(probe), kb.parser_id)
            count_result = store.search(
                ["id"], [], {}, [], OrderByExpr(), 0, 1, index, [state["index"]]
            )
            if store.get_total(count_result) != offset:
                raise ValueError("Shadow index row count does not match copied rows")
            previous = config.get(INDEX_STATE, {})
            history = previous.get("history", []) + [
                {"id": state["source"], "model": state["source_model"], "retired_at": time.time()}
            ]
            config[INDEX_STATE] = {
                "id": state["index"],
                "model": state["model"],
                "history": history,
            }
            del config[TRANSITION]
            Knowledgebase.update(
                embd_id=state["target_ref"],
                tenant_embd_id=state["target"],
                parser_config=config,
            ).where(Knowledgebase.id == kb.id).execute()
        logger.info(
            "Activated embedding generation for dataset %s (%s rows)", kb.id, offset
        )
        return True
    except LeaseLost:
        logger.warning(
            "Lost embedding transition leadership for dataset %s; leaving durable state for the next coordinator",
            kb.id,
        )
    except Exception:
        logger.exception("Rolling embedding transition failed for dataset %s", kb.id)
        if Knowledgebase.get_or_none(id=kb.id):
            _persist(
                kb.id,
                state["job"],
                phase="failed",
                error="Re-embedding failed. Existing search is intact. Save the target model again to retry.",
            )
    finally:
        heartbeat_stop.set()
        heartbeat.join(timeout=5)
        if model:
            model.close()
        lease.release()


def collect_retired_indexes(kb_id):
    from api.db.db_models import DB, Knowledgebase
    from common import settings
    from rag.nlp.search import index_name
    from rag.utils.redis_conn import REDIS_CONN

    from lig_runtime.dataset_mutation import DatasetBusy, DatasetMutation
    from lig_runtime.generation_readers import has_readers

    try:
        with DatasetMutation(kb_id, allow_frozen=True), DB.atomic():
            kb = Knowledgebase.select().where(Knowledgebase.id == kb_id).for_update().first()
            if not kb:
                return
            config = copy.deepcopy(kb.parser_config or {})
            state = config.get(INDEX_STATE, {})
            history = state.get("history", [])
            retained = []
            now = time.time()
            grace = max(0, float(os.environ.get("LIG_INDEX_RETIRE_GRACE_SECONDS", "600")))
            for generation in history:
                generation.setdefault("retired_at", now)
                protected = {state.get("id"), config.get(TRANSITION, {}).get("source")}
                if (generation["id"] in protected
                        or now - generation["retired_at"] < grace
                        or has_readers(kb_id, generation["id"], REDIS_CONN.REDIS)):
                    retained.append(generation)
                    continue
                settings.docStoreConn.backend.delete_idx(index_name(kb.tenant_id), generation["id"])
            if history:
                state["history"] = retained
                if config != (kb.parser_config or {}):
                    Knowledgebase.update(parser_config=config).where(Knowledgebase.id == kb_id).execute()
    except DatasetBusy:
        return


def run_round(datasets):
    """One durable batch per dataset; a large dataset never monopolizes a round."""
    progress = False
    for dataset in datasets:
        try:
            progress = bool(process_dataset(dataset)) or progress
            collect_retired_indexes(dataset.id)
        except Exception:
            logger.exception("Embedding maintenance failed for dataset %s", dataset.id)
    return progress


def main():
    from api.db.db_models import DB, Knowledgebase
    from common import settings

    settings.init_settings()
    if settings.DOC_ENGINE != "infinity":
        return
    while True:
        _touch_liveness()
        try:
            with DB.connection_context():
                datasets = list(
                    Knowledgebase.select().where(
                        Knowledgebase.parser_config.contains(f'"{TRANSITION}"')
                        | Knowledgebase.parser_config.contains(f'"{INDEX_STATE}"')
                    )
                )
                progress = run_round(datasets)
        except Exception:
            logger.exception("Embedding transition coordinator iteration failed")
            progress = False
        time.sleep(0.05 if progress else 5)


if __name__ == "__main__":
    main()
