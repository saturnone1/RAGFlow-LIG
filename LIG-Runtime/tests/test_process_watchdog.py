from unittest.mock import MagicMock, patch

from lig_runtime.process_watchdog import responsive


def test_unknown_child_is_not_restarted():
    assert responsive(["nginx"], 100)


def test_missing_worker_heartbeat_is_unresponsive():
    with patch("lig_runtime.process_watchdog.Path.read_bytes", side_effect=OSError):
        assert not responsive(["python", "rag/svr/task_executor.py"], 100)


def test_api_probe_does_not_depend_on_database_health():
    response = MagicMock()
    response.status = 200
    response.read.return_value = b"pong"
    with patch("lig_runtime.process_watchdog.urlopen") as request:
        request.return_value.__enter__.return_value = response
        assert responsive(["python", "api/ragflow_server.py"], 100)
        assert request.call_args.args[0].endswith("/system/ping")


def test_hung_api_probe_is_unresponsive():
    with patch("lig_runtime.process_watchdog.urlopen", side_effect=TimeoutError):
        assert not responsive(["python", "api/ragflow_server.py"], 100)
