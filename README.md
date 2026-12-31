# RAGFlow-LIG

[한국어](README.ko.md) · **English**

> Customization and deployment workspace for [RAGFlow](https://github.com/infiniflow/ragflow) v1.1.0: Korean UI, air-gapped packaging, split server/client OCR, and a management MCP adapter.

![Upstream](https://img.shields.io/badge/upstream-RAGFlow%20v1.1.0-blue)
![Languages](https://img.shields.io/badge/code-Go%20%7C%20Python%20%7C%20TypeScript-informational)
![Deploy](https://img.shields.io/badge/deploy-Docker%20Compose%20%7C%20Helm%20(k3s)-success)
![Upstream license](https://img.shields.io/badge/RAGFlow%20license-Apache--2.0-green)

This repository keeps the upstream RAGFlow source under `RAGFlow/` and layers LIG-specific changes and deployment tooling beside it. The goal is a RAG platform that can be installed in a closed (air-gapped) network, with heavy document OCR running on the uploader's own PC.

## Highlights

- **Upstream kept isolated** — `RAGFlow/` is RAGFlow v1.1.0 (commit `43ee1ef`) with LIG changes; the deployment overlay never edits it in place.
- **Air-gapped deployment** — Docker Compose overlay (`LIG-Deployment/`) and a Helm chart (`LIG-Kubernetes/`) with export/import scripts for offline image transfer.
- **Server/client split** — the server runs web, API, admin, workers and MCP on Kubernetes; OCR (DeepDOC CPU or PaddleOCR-VL) runs in a plain Docker Compose stack on the user's PC and pulls that user's own jobs.
- **Management MCP** — `RAGFlow-MCP-LIG/` exposes admin tools; search uses the official RAGFlow MCP.
- **Korean localization** — Korean home page, template translations and Asia/Seoul default time zone (`LIG-UI/`).
- **Optional components** — Korean PaddleOCR service (`LIG-PaddleOCR/`), CPU embedding adapter based on Qwen3-Embedding-0.6B (`LIG-Embedding/`).

## Architecture

```mermaid
flowchart LR
  user[Browser / MCP client] --> web[Web UI + REST API]
  subgraph Server["Server (Kubernetes / k3s or Compose)"]
    web --> ragflow[RAGFlow Go server<br/>+ ingestor]
    ragflow --> infinity[(Infinity)]
    ragflow --> mysql[(MySQL)]
    ragflow --> minio[(MinIO)]
    ragflow --> queue[(Kvrocks / NATS JetStream)]
    mcp[LIG management MCP] --> ragflow
  end
  subgraph PC["Uploader PC (Docker Compose)"]
    ocr[DeepDOC CPU / PaddleOCR-VL]
  end
  ocr -- fetches own jobs --> ragflow
  ragflow -. remote chat / embedding API .-> models[(Model APIs)]
```

## Repository layout

| Path | Purpose |
|---|---|
| `RAGFlow/` | Upstream RAGFlow v1.1.0 source with LIG changes |
| `RAGFlow-MCP-LIG/` | LIG management MCP adapter |
| `LIG-Deployment/` | Docker Compose overlay, env files, air-gap and backup scripts |
| `LIG-Kubernetes/` | Helm chart (`lig-ragflow`, appVersion v1.1.0) |
| `LIG-Release/` | Hand-carry deployment guides (server / client / MCP client) |
| `LIG-OCR-Client/` | Personal-PC OCR client stack |
| `LIG-PaddleOCR/`, `LIG-PaddleOCR-VL/`, `LIG-Embedding/` | Optional OCR and embedding runtimes |
| `LIG-UI/` | Korean UI overlay and assets |
| `LIG-Migration/` | Per-version migration notes |

## Branch layout

- `upstream` — mirror of official [infiniflow/ragflow](https://github.com/infiniflow/ragflow) `main` (no direct commits or LIG changes; used to pull official updates).
- `improve` — upstream improvement layer (general fixes and upstream PR candidates, maintained as an ancestor of `main`).
- `main` — canonical LIG product branch (`RAGFlow/` subtree + LIG-specific tooling, PR required).
- For version snapshots (`base/v1.1.0`, `lig/v1.1.0`, tag `archive/improve-v1.1.0`) and workflows, see [`LIG-Migration/v1.1.0/BRANCHES.ko.md`](LIG-Migration/v1.1.0/BRANCHES.ko.md).

## Quick start

All documentation is in Korean. The local Compose flow:

```powershell
# Windows PowerShell, from the repository root
./LIG-Deployment/lig-ragflow.ps1 diagnostics   # collect a redacted operational report
```

Then follow [`LIG-Deployment/README.ko.md`](LIG-Deployment/README.ko.md) for the full Compose workflow (build, start, models, backup/restore). For a server install on Kubernetes use [`LIG-Release/SERVER.ko.md`](LIG-Release/SERVER.ko.md) and [`LIG-Kubernetes/README.ko.md`](LIG-Kubernetes/README.ko.md); for a personal OCR client see [`LIG-Release/CLIENT.ko.md`](LIG-Release/CLIENT.ko.md); for MCP clients see [`LIG-Release/MCP-CLIENT.ko.md`](LIG-Release/MCP-CLIENT.ko.md).

Do not overwrite an existing 0.27.x database or volume with the new manifests; take a full backup and run the separate migration checks first. Real secrets, tokens, certificates and API keys are never part of the repository — use the `*.example.yaml` templates.

## Requirements

- Server: Kubernetes (k3s) or Docker Compose; the Go server targets Go 1.27 and the Python side Python 3.13 (see `RAGFlow/go.mod` and `RAGFlow/pyproject.toml`).
- Client OCR: Docker; PaddleOCR-VL additionally needs an NVIDIA GPU.
- Chat and embedding models are not bundled; register your own API endpoints.
- Network: designed for trusted, closed networks — it does not enforce HTTPS or certificate validation on the OCR client link.

## License and provenance

- `RAGFlow/` is derived from [infiniflow/ragflow](https://github.com/infiniflow/ragflow), licensed under **Apache License 2.0** (`RAGFlow/LICENSE`).
- The repository root has no LICENSE file; the LIG-specific files outside `RAGFlow/` therefore carry no declared license. Add one if you intend to allow reuse.
- Model weights and third-party runtimes keep their own licenses (see `LIG-PaddleOCR/MODEL-ASSETS.md` and `LIG-Embedding/ASSET-MANIFEST.md`).
