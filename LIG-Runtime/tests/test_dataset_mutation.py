import asyncio
from types import ModuleType
from unittest.mock import MagicMock

import pytest
from lig_runtime.dataset_mutation import DatasetMutation, DatasetBusy, serialize_dataset_mutation, _HELD


@pytest.fixture
def locks(monkeypatch):
    module = ModuleType("rag.utils.redis_conn")
    module.RedisDistributedLock = MagicMock()
    lease = module.RedisDistributedLock.return_value
    lease.acquire.return_value = True
    lease.refresh.return_value = True
    monkeypatch.setitem(__import__("sys").modules, module.__name__, module)
    monkeypatch.setattr("lig_runtime.dataset_mutation._check_mutable", lambda identity: None)
    return module.RedisDistributedLock, lease


def test_nested_mutations_reuse_one_cross_process_lease(locks):
    factory, lease = locks
    with DatasetMutation("dataset"):
        with DatasetMutation("dataset"):
            assert factory.call_count == 1
            lease.release.assert_not_called()
    lease.release.assert_called_once()
    assert _HELD.get() is None


def test_worker_outliving_request_keeps_lease_until_its_exit(locks):
    _, lease = locks
    outer = DatasetMutation("dataset")
    outer.acquire()
    with outer.bind():
        inner = DatasetMutation("dataset")
        inner.acquire()
        outer.release()
        lease.release.assert_not_called()
        inner.release()
    lease.release.assert_called_once()


def test_frozen_dataset_rejects_before_body_and_releases_lease(locks, monkeypatch):
    _, lease = locks
    def frozen(_identity):
        raise DatasetBusy("copying")
    monkeypatch.setattr("lig_runtime.dataset_mutation._check_mutable", frozen)
    @serialize_dataset_mutation
    def write(dataset_id):
        raise AssertionError("Must not enter mutation body")
    with pytest.raises(DatasetBusy, match="copying"):
        write("dataset")
    lease.release.assert_called_once()


def test_async_mutation_carries_lease_to_threaded_owner(locks):
    factory, lease = locks
    @serialize_dataset_mutation
    def inner(dataset_id):
        assert "dataset" in _HELD.get()
        return 42
    @serialize_dataset_mutation
    async def outer(dataset_id):
        return await asyncio.to_thread(inner, dataset_id)
    assert asyncio.run(outer("dataset")) == 42
    assert factory.call_count == 1
    lease.release.assert_called_once()
