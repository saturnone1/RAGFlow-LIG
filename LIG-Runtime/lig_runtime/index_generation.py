"""Route logical dataset IDs to immutable embedding index generations."""

import hashlib
import inspect
import json
from contextvars import ContextVar
from functools import wraps

from lig_runtime.dataset_mutation import mutation_scope

INDEX_STATE = "_lig_index_generation"
TRANSITION = "_lig_embedding_transition"
_PINNED = ContextVar("lig_index_generations", default=None)
_READERS = ContextVar("lig_index_readers", default=None)
_MUTATIONS = {
    "insert",
    "update",
    "delete",
    "create_idx",
    "delete_idx",
    "adjust_chunk_pagerank_fea",
}
_OPERATIONS = _MUTATIONS | {"get", "search", "index_exist"}
_ID_ARGUMENTS = {"dataset_id", "dataset_ids", "knowledgebase_id", "knowledgebase_ids"}


def model_fingerprint(config: dict) -> str:
    # Do not persist credentials in generation metadata.
    identity = {
        key: config.get(key, "")
        for key in ("llm_name", "llm_factory", "api_base", "lig_model_id")
    }
    return hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest()


def physical_id(kb_id: str, config: dict, fingerprint: str | None = None) -> str:
    state = config.get(INDEX_STATE, {})
    if fingerprint and state and fingerprint != state.get("model"):
        for generation in reversed(state.get("history", [])):
            if generation.get("model") == fingerprint:
                return generation["id"]
        raise RuntimeError(
            "The query embedding model does not match a retained dataset index generation."
        )
    return state.get("id", kb_id)


def pin_search_generation(function):
    signature = inspect.signature(function)

    @wraps(function)
    async def wrapped(*args, **kwargs):
        existing = _PINNED.get()
        if existing is not None:
            return await function(*args, **kwargs)
        from api.db.db_models import DB, Knowledgebase

        arguments = signature.bind_partial(*args, **kwargs).arguments
        model = arguments.get("embd_mdl") or arguments.get("emb_mdl")
        fingerprint = (
            model_fingerprint(model.model_config) if model is not None else None
        )
        ids = arguments.get("kb_ids", [])
        from rag.utils.redis_conn import REDIS_CONN

        from lig_runtime.generation_readers import SearchReaders

        readers = None
        try:
            with DB.connection_context(), DB.atomic():
                rows = Knowledgebase.select(
                    Knowledgebase.id, Knowledgebase.parser_config
                ).where(Knowledgebase.id.in_(ids)).for_update()
                mapping = {
                    row.id: physical_id(row.id, row.parser_config or {}, fingerprint)
                    for row in rows
                }
                # Register under the same row lock used by retired-index GC.
                readers = SearchReaders(mapping, REDIS_CONN.REDIS)
                readers.start()
        except BaseException:
            if readers:
                readers.close()
            raise
        token = _PINNED.set(mapping)
        reader_token = _READERS.set(readers)
        try:
            return await function(*args, **kwargs)
        finally:
            _PINNED.reset(token)
            _READERS.reset(reader_token)
            readers.close()

    return wrapped


class GenerationStore:
    """Index routing at the owning storage boundary; result fields stay logical."""

    def __init__(self, backend):
        self.backend = backend
        self._methods = {}

    def __getattr__(self, name):
        function = getattr(self.backend, name)
        if name not in _OPERATIONS:
            return function
        if name in self._methods:
            return self._methods[name]
        signature = inspect.signature(function)

        @wraps(function)
        def routed(*args, **kwargs):
            from api.db.db_models import DB, Knowledgebase

            bound = signature.bind(*args, **kwargs)
            indexes = bound.arguments.get(
                "index_name", bound.arguments.get("index_names", "")
            )
            if isinstance(indexes, str) and indexes.startswith("ragflow_doc_meta_"):
                return function(*args, **kwargs)
            id_arguments = {
                key: value
                for key, value in bound.arguments.items()
                if key in _ID_ARGUMENTS
            }
            ids = []
            for value in id_arguments.values():
                ids.extend(value if isinstance(value, list) else [value])
            ids = [item for item in ids if item]
            if not ids:
                return function(*args, **kwargs)
            mutation = name in _MUTATIONS
            pinned = _PINNED.get()
            if (
                not mutation
                and pinned is not None
                and all(item in pinned for item in ids)
            ):
                readers = _READERS.get()
                if readers:
                    readers.check()
                mapping = pinned
                return self._call(function, bound, id_arguments, mapping)
            with (
                mutation_scope(
                    ids if mutation else [], allow_frozen=name == "delete_idx"
                ),
                DB.connection_context(),
                DB.atomic(),
            ):
                rows = Knowledgebase.select(
                    Knowledgebase.id, Knowledgebase.parser_config
                ).where(Knowledgebase.id.in_(ids))
                if mutation:
                    rows = rows.for_update()
                records = list(rows)
                mapping = {
                    row.id: physical_id(row.id, row.parser_config or {})
                    for row in records
                }
                if mutation:
                    for row in records:
                        transition = (row.parser_config or {}).get(TRANSITION, {})
                        if (
                            transition.get("phase") in {"copying", "canceling"}
                            and name != "delete_idx"
                        ):
                            raise RuntimeError(
                                "Embedding index transition is in progress; retry the document mutation after completion."
                            )
                result = self._call(function, bound, id_arguments, mapping)
                if name in {"insert", "update", "delete"}:
                    # Removing/editing a chunk must not leave its previous
                    # content visible through a retained old-model generation.
                    for row in records:
                        condition = bound.arguments.get("condition")
                        if name == "insert":
                            documents = bound.arguments.get(
                                "documents", bound.arguments.get("rows", [])
                            )
                            condition = {
                                "id": [document["id"] for document in documents]
                            }
                        for previous in (
                            (row.parser_config or {})
                            .get(INDEX_STATE, {})
                            .get("history", [])
                        ):
                            if condition and self.backend.index_exist(
                                bound.arguments["index_name"], previous["id"]
                            ):
                                self.backend.delete(
                                    condition,
                                    bound.arguments["index_name"],
                                    previous["id"],
                                )
                if name == "delete_idx":
                    for row in records:
                        for previous in (
                            (row.parser_config or {})
                            .get(INDEX_STATE, {})
                            .get("history", [])
                        ):
                            self.backend.delete_idx(
                                bound.arguments["index_name"], previous["id"]
                            )
                        transition = (row.parser_config or {}).get(TRANSITION, {})
                        if transition.get("index"):
                            self.backend.delete_idx(
                                bound.arguments["index_name"], transition["index"]
                            )
                return result

        self._methods[name] = routed
        return routed

    @staticmethod
    def _call(function, bound, id_arguments, mapping):
        for key, value in id_arguments.items():
            bound.arguments[key] = (
                [mapping.get(item, item) for item in value]
                if isinstance(value, list)
                else mapping.get(value, value)
            )
        return function(*bound.args, **bound.kwargs)
