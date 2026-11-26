"""Serialize dataset mutations against a rolling index's snapshot boundary."""

import asyncio
import inspect
import threading
from contextlib import ExitStack, contextmanager
from contextvars import ContextVar
from functools import wraps

_HELD = ContextVar("lig_dataset_mutations", default=None)


class DatasetBusy(RuntimeError):
    pass


class _LeaseState:
    def __init__(self, identity):
        from rag.utils.redis_conn import RedisDistributedLock

        self.lease = RedisDistributedLock(
            f"lig:dataset-mutation:{identity}", timeout=180, blocking_timeout=10
        )
        if not self.lease.acquire():
            raise DatasetBusy(
                "Another dataset mutation is still running; retry shortly."
            )
        self.references = 1
        self.lock = threading.Lock()
        self.stop = threading.Event()
        self.lost = threading.Event()
        self.thread = threading.Thread(target=self._heartbeat, daemon=True)
        self.thread.start()

    def _heartbeat(self):
        while not self.stop.wait(30):
            if not self.lease.refresh():
                self.lost.set()
                return

    def borrow(self):
        with self.lock:
            if self.references == 0 or self.lost.is_set():
                raise DatasetBusy(
                    "Dataset mutation ownership was lost; retry the operation."
                )
            self.references += 1

    def release(self):
        with self.lock:
            self.references -= 1
            final = self.references == 0
        if final:
            self.stop.set()
            self.thread.join(timeout=5)
            self.lease.release()


def _check_mutable(identity):
    from api.db.db_models import DB, Knowledgebase

    def check():
        row = (
            Knowledgebase.select(Knowledgebase.id, Knowledgebase.parser_config)
            .where(Knowledgebase.id == identity)
            .first()
        )
        if row and (row.parser_config or {}).get("_lig_embedding_transition", {}).get(
            "phase"
        ) in {"copying", "canceling"}:
            raise DatasetBusy(
                "Embedding index transition is copying chunks. Existing search remains available; retry this mutation after completion."
            )

    if DB.is_closed():
        with DB.connection_context():
            check()
    else:
        check()


class DatasetMutation:
    def __init__(self, identity, *, allow_frozen=False):
        self.identity = identity
        self.allow_frozen = allow_frozen
        self.state = None

    def acquire(self):
        existing = (_HELD.get() or {}).get(self.identity)
        if existing:
            existing.borrow()
            self.state = existing
        else:
            self.state = _LeaseState(self.identity)
        try:
            if not self.allow_frozen:
                _check_mutable(self.identity)
        except BaseException:
            self.release()
            raise

    @contextmanager
    def bind(self):
        token = _HELD.set({**(_HELD.get() or {}), self.identity: self.state})
        try:
            yield
        finally:
            _HELD.reset(token)

    def release(self):
        if self.state:
            self.state.release()
            self.state = None

    def __enter__(self):
        self.acquire()
        self.binding = self.bind()
        self.binding.__enter__()
        return self

    def __exit__(self, *exc):
        self.binding.__exit__(*exc)
        self.release()


@contextmanager
def mutation_scope(identities, *, allow_frozen=False):
    with ExitStack() as scopes:
        for identity in sorted(set(identities)):
            scopes.enter_context(DatasetMutation(identity, allow_frozen=allow_frozen))
        yield


def serialize_dataset_mutation(function):
    signature = inspect.signature(function)

    def identity(args, kwargs):
        bound = signature.bind(*args, **kwargs).arguments
        if bound.get("dataset_id"):
            return bound["dataset_id"]
        kb = bound.get("kb")
        if kb is not None:
            return kb.get("id") if isinstance(kb, dict) else kb.id
        doc = bound.get("doc")
        if doc is not None:
            return doc.get("kb_id") if isinstance(doc, dict) else doc.kb_id
        if bound.get("document_id"):
            from api.db.db_models import Document

            row = Document.get_or_none(id=bound["document_id"])
            return row.kb_id if row else None
        return None

    if inspect.iscoroutinefunction(function):

        @wraps(function)
        async def asynchronous(*args, **kwargs):
            key = identity(args, kwargs)
            if not key:
                return await function(*args, **kwargs)
            tenant_id = signature.bind(*args, **kwargs).arguments.get("tenant_id")
            if tenant_id:
                from api.db.services.knowledgebase_service import KnowledgebaseService

                accessible = await asyncio.to_thread(
                    KnowledgebaseService.accessible, kb_id=key, user_id=tenant_id
                )
                if not accessible:
                    return await function(*args, **kwargs)
            gate = DatasetMutation(key)
            try:
                await asyncio.to_thread(gate.acquire)
            except DatasetBusy as error:
                from api.utils.api_utils import get_error_data_result

                return get_error_data_result(message=str(error))
            try:
                with gate.bind():
                    return await function(*args, **kwargs)
            finally:
                await asyncio.shield(asyncio.to_thread(gate.release))

        return asynchronous

    @wraps(function)
    def synchronous(*args, **kwargs):
        key = identity(args, kwargs)
        if not key:
            return function(*args, **kwargs)
        with DatasetMutation(key):
            return function(*args, **kwargs)

    return synchronous
