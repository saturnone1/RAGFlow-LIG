"""Personal OCR pull clients. Generated files never control the host system."""

import json
from pathlib import Path

import yaml


def render(images, destination, engine):
    if engine not in {"deepdoc", "paddleocr-vl"}:
        raise ValueError("Personal OCR engine must be deepdoc or paddleocr-vl")
    destination = Path(destination)
    destination.mkdir(parents=True, exist_ok=True)
    ocr = {
        "image": images["deepdoc" if engine == "deepdoc" else "runner"],
        "pull_policy": "never",
        "command": ["--personal-ocr", "--config", "/state/client.json"],
        "volumes": [{"type": "bind", "source": "./state", "target": "/state", "read_only": True,
                     "bind": {"create_host_path": False}}],
        "read_only": True,
        "tmpfs": ["/tmp:mode=1777"],
        "security_opt": ["no-new-privileges:true"],
        "cap_drop": ["ALL"],
        "stop_grace_period": "15s",
        "restart": "unless-stopped",
        "networks": ["ocr"],
    }
    if engine == "deepdoc":
        ocr.update({"cpus": 12, "mem_limit": "24g"})
    services = {"ocr": ocr}
    if engine == "paddleocr-vl":
        services["paddleocr-vl-vlm"] = {
            "image": images["vlm"], "pull_policy": "never",
            "environment": {
                "PADDLEOCR_VL_GPU_MEMORY_UTILIZATION": "${PADDLEOCR_VL_GPU_MEMORY_UTILIZATION:-0.60}",
                "PADDLEOCR_VL_MAX_MODEL_LEN": "${PADDLEOCR_VL_MAX_MODEL_LEN:-16384}",
                "PADDLEOCR_VL_MAX_NUM_BATCHED_TOKENS": "${PADDLEOCR_VL_MAX_NUM_BATCHED_TOKENS:-16384}",
                "PADDLEOCR_VL_MAX_NUM_SEQS": "${PADDLEOCR_VL_MAX_NUM_SEQS:-8}",
                "PADDLEOCR_VL_API_SERVER_COUNT": "1",
                "HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1",
            },
            "gpus": "all", "shm_size": "64gb",
            "healthcheck": {"test": ["CMD", "curl", "-f", "http://127.0.0.1:8080/health"],
                            "interval": "15s", "timeout": "5s", "retries": 40, "start_period": "300s"},
            "restart": "unless-stopped",
            "networks": {"ocr": {"aliases": ["paddleocr-vlm-server"]}},
        }
        services["paddleocr-vl-api"] = {
            "image": images["pipeline"], "pull_policy": "never",
            "environment": {"VLM_BACKEND": "vllm", "PADDLEOCR_VL_PIPELINE_DEVICE": "cpu",
                            "HF_HUB_OFFLINE": "1", "TRANSFORMERS_OFFLINE": "1"},
            "depends_on": {"paddleocr-vl-vlm": {"condition": "service_healthy"}},
            "shm_size": "64gb", "restart": "unless-stopped", "networks": ["ocr"],
        }
    project_name = "lig-personal-" + engine
    compose = {"name": "${OCR_PROJECT_NAME:-" + project_name + "}", "services": services, "networks": {"ocr": {}}}
    (destination / "compose.yaml").write_text(yaml.safe_dump(compose, allow_unicode=True, sort_keys=False), encoding="utf-8")
    hosts = {"services": {"ocr": {"extra_hosts": [
        "${RAGFLOW_SERVER_HOST:-ragflow.mits3.internal}:${RAGFLOW_SERVER_IP:?RAGFLOW_SERVER_IP must be set}"
    ]}}}
    (destination / "compose.hosts.yaml").write_text(yaml.safe_dump(hosts, sort_keys=False), encoding="utf-8")
    config = {"server_url": "https://ragflow.mits3.internal", "api_key_file": "api-key.txt",
              "engine": engine, "name": "내 PC OCR",
              "dpi": 144, "cpu_cores": 0, "inference_concurrency": 1, "page_concurrency": 2}
    if engine == "deepdoc":
        config["cpu_cores"] = 12
        config["model_dir"] = "/models/deepdoc"
    else:
        config["paddle_url"] = "http://paddleocr-vl-api:8080/layout-parsing"
    (destination / "client.example.json").write_text(json.dumps(config, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (destination / ".env.example").write_text(
        "# Compose는 이 프로젝트만 실행합니다. 호스트 설정은 변경하지 않습니다.\n"
        f"OCR_PROJECT_NAME={project_name}-myname\n"
        "# DNS가 없을 때만 compose.hosts.yaml을 추가하고 아래 값을 변경합니다.\n"
        "RAGFLOW_SERVER_HOST=ragflow.mits3.internal\nRAGFLOW_SERVER_IP=192.0.2.10\n"
        "# PaddleOCR-VL만 사용: 다른 GPU 프로세스와 실제 VRAM을 확인하고 조정합니다.\n"
        "PADDLEOCR_VL_GPU_MEMORY_UTILIZATION=0.60\nPADDLEOCR_VL_MAX_MODEL_LEN=16384\n"
        "PADDLEOCR_VL_MAX_NUM_BATCHED_TOKENS=16384\nPADDLEOCR_VL_MAX_NUM_SEQS=8\n", encoding="utf-8")
