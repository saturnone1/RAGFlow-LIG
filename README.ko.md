# RAGFlow-LIG

**한국어** · [English](README.md)

> [RAGFlow](https://github.com/infiniflow/ragflow) v1.1.0 기반 사내 지식 허브 저장소입니다. 한국어 UI, 폐쇄망 반입 구성, 서버/클라이언트 분리 OCR, 관리용 MCP 어댑터를 포함합니다.

![Upstream](https://img.shields.io/badge/upstream-RAGFlow%20v1.1.0-blue)
![Languages](https://img.shields.io/badge/code-Go%20%7C%20Python%20%7C%20TypeScript-informational)
![Deploy](https://img.shields.io/badge/deploy-Docker%20Compose%20%7C%20Helm%20(k3s)-success)
![Upstream license](https://img.shields.io/badge/RAGFlow%20license-Apache--2.0-green)

공식 RAGFlow 소스는 `RAGFlow/`에 그대로 두고, LIG 전용 변경과 배포 도구를 옆에 얹는 구조입니다. 폐쇄망에 설치할 수 있는 RAG 플랫폼을 목표로 하며, 무거운 문서 OCR은 업로더 본인 PC에서 실행합니다.

## 주요 기능

- **원본 분리 유지** — `RAGFlow/`는 RAGFlow v1.1.0(커밋 `43ee1ef`)에 LIG 변경을 적용한 소스이며, 배포 오버레이가 이를 직접 수정하지 않습니다.
- **폐쇄망 배포** — Docker Compose 오버레이(`LIG-Deployment/`)와 Helm 차트(`LIG-Kubernetes/`), 오프라인 이미지 반출·반입 스크립트.
- **서버/클라이언트 분리** — 서버는 웹·API·관리·워커·MCP를 Kubernetes에서 실행하고, OCR(DeepDOC CPU 또는 PaddleOCR-VL)은 사용자 PC의 일반 Docker Compose에서 본인 작업만 가져와 처리합니다.
- **관리 MCP** — `RAGFlow-MCP-LIG/`가 관리 도구를 제공하고, 검색은 공식 RAGFlow MCP를 사용합니다.
- **한국어화** — 한국어 홈 화면, 템플릿 번역, Asia/Seoul 기본 시간대(`LIG-UI/`).
- **선택 구성요소** — 한국어 PaddleOCR 서비스(`LIG-PaddleOCR/`), Qwen3-Embedding-0.6B 기반 CPU 임베딩 어댑터(`LIG-Embedding/`).

## 구조

```mermaid
flowchart LR
  user[브라우저 / MCP 클라이언트] --> web[웹 UI + REST API]
  subgraph Server["서버 (Kubernetes/k3s 또는 Compose)"]
    web --> ragflow[RAGFlow Go 서버<br/>+ ingestor]
    ragflow --> infinity[(Infinity)]
    ragflow --> mysql[(MySQL)]
    ragflow --> minio[(MinIO)]
    ragflow --> queue[(Kvrocks / NATS JetStream)]
    mcp[LIG 관리 MCP] --> ragflow
  end
  subgraph PC["업로더 PC (Docker Compose)"]
    ocr[DeepDOC CPU / PaddleOCR-VL]
  end
  ocr -- 본인 작업 가져오기 --> ragflow
  ragflow -. 원격 대화·임베딩 API .-> models[(모델 API)]
```

## 디렉터리

| 경로 | 설명 |
|---|---|
| `RAGFlow/` | LIG 변경이 적용된 RAGFlow v1.1.0 소스 |
| `RAGFlow-MCP-LIG/` | LIG 관리 MCP 어댑터 |
| `LIG-Deployment/` | Compose 오버레이, 환경 파일, 폐쇄망·백업 스크립트 |
| `LIG-Kubernetes/` | Helm 차트 (`lig-ragflow`, appVersion v1.1.0) |
| `LIG-Release/` | 수동 반입 안내(서버·클라이언트·MCP 클라이언트) |
| `LIG-OCR-Client/` | 개인 PC OCR 클라이언트 |
| `LIG-PaddleOCR/`, `LIG-PaddleOCR-VL/`, `LIG-Embedding/` | 선택형 OCR·임베딩 런타임 |
| `LIG-UI/` | 한국어 UI 오버레이와 자산 |
| `LIG-Migration/` | 버전별 마이그레이션 기록 |

## 브랜치 구조

- `upstream` — 공식 [infiniflow/ragflow](https://github.com/infiniflow/ragflow) `main` 미러(직접 수정·LIG 변경 금지, 공식 업데이트 수신 전용).
- `improve` — 업스트림 개선 계층(범용 수정·업스트림 PR 후보, `main`의 조상 관계 유지).
- `main` — LIG 제품 정본(`RAGFlow/` 서브트리 + LIG 전용 구성, PR 필수).
- 버전 스냅샷(`base/v1.1.0`, `lig/v1.1.0`, 태그 `archive/improve-v1.1.0`)과 상세 작업 흐름은 [`LIG-Migration/v1.1.0/BRANCHES.ko.md`](LIG-Migration/v1.1.0/BRANCHES.ko.md)를 참고하십시오.

## 빠른 시작

```powershell
# Windows PowerShell, 저장소 루트에서
./LIG-Deployment/lig-ragflow.ps1 diagnostics   # 비밀값을 가린 운영 점검 보고서 수집
```

이후 빌드·기동·모델 등록·백업/복원은 [`LIG-Deployment/README.ko.md`](LIG-Deployment/README.ko.md)를 따릅니다. Kubernetes 서버 설치는 [`LIG-Release/SERVER.ko.md`](LIG-Release/SERVER.ko.md)와 [`LIG-Kubernetes/README.ko.md`](LIG-Kubernetes/README.ko.md), 개인 OCR 클라이언트는 [`LIG-Release/CLIENT.ko.md`](LIG-Release/CLIENT.ko.md), MCP 클라이언트 설정은 [`LIG-Release/MCP-CLIENT.ko.md`](LIG-Release/MCP-CLIENT.ko.md)를 참고하십시오.

기존 0.27.x의 DB/볼륨 위에 새 YAML을 덮어 적용하지 마십시오. 먼저 전체 백업과 별도 마이그레이션 검사가 필요합니다. 실제 비밀키·토큰·인증서·API 키는 저장소에 없으며 `*.example.yaml` 템플릿을 사용합니다.

## 요구 환경

- 서버: Kubernetes(k3s) 또는 Docker Compose. Go 서버는 Go 1.27, Python 쪽은 Python 3.13 기준(`RAGFlow/go.mod`, `RAGFlow/pyproject.toml`).
- 클라이언트 OCR: Docker. PaddleOCR-VL은 NVIDIA GPU가 추가로 필요합니다.
- 대화·임베딩 모델은 포함되지 않으며 사용자의 API 엔드포인트를 등록합니다.
- 네트워크: 신뢰하는 폐쇄망 전용 설계로, OCR 클라이언트 연결에 HTTPS 강제나 인증서 검증을 두지 않습니다.

## 라이선스 및 출처

- `RAGFlow/`는 [infiniflow/ragflow](https://github.com/infiniflow/ragflow)에서 파생되었으며 **Apache License 2.0**(`RAGFlow/LICENSE`)을 따릅니다.
- 저장소 루트에는 LICENSE 파일이 없어, `RAGFlow/` 밖의 LIG 고유 파일은 라이선스가 선언되어 있지 않습니다. 재사용을 허용하려면 소유자가 라이선스를 추가해야 합니다.
- 모델 가중치와 서드파티 런타임은 각자의 라이선스를 따릅니다(`LIG-PaddleOCR/MODEL-ASSETS.md`, `LIG-Embedding/ASSET-MANIFEST.md` 참고).
