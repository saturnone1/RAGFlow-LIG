from lig_runtime.task_snapshot import apply_snapshot


def test_run_snapshot_overrides_current_settings_not_identity():
    task = {"id": "a", "tenant_id": "owner", "parser_config": {"dpi": 72}, "embd_id": "new"}
    snapshot = {"tenant_id": "other", "parser_config": {"dpi": 144}, "embd_id": "old"}
    apply_snapshot(task, snapshot)
    snapshot["parser_config"]["dpi"] = 10
    assert task == {"id": "a", "tenant_id": "owner", "parser_config": {"dpi": 144}, "embd_id": "old"}


def test_message_without_snapshot_preserves_current_settings():
    task = {"embd_id": "current"}
    apply_snapshot(task, None)
    assert task == {"embd_id": "current"}
