from lig_runtime import model_lifecycle


def test_gpu_parser_recycles_only_after_all_tasks_finish(monkeypatch):
    model_lifecycle._GPU_DEEPDOC_USED.clear()
    monkeypatch.setenv("DEVICE", "gpu")
    model_lifecycle.mark_deepdoc_models()
    assert not model_lifecycle.recycle_idle_gpu_executor(1)
    assert model_lifecycle.recycle_idle_gpu_executor(0)
    model_lifecycle._GPU_DEEPDOC_USED.clear()


def test_cpu_parser_keeps_its_warm_cache(monkeypatch):
    model_lifecycle._GPU_DEEPDOC_USED.clear()
    monkeypatch.setenv("DEVICE", "cpu")
    model_lifecycle.mark_deepdoc_models()
    assert not model_lifecycle.recycle_idle_gpu_executor(0)
