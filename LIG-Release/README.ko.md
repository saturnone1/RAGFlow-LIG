# LIG AI Knowledge Hub — 서버/클라이언트 분리 반입본

> v1.0.0 패키징 도구(build_release.py, artifacts.json, release.json 등)는 삭제했습니다. 도구와 LIG-Migration/v1.0.0 전체는 git 태그 `release/ragflow-v1.0.0-lig-canonical`에서 복구하십시오. 이 폴더에는 반입 안내 문서만 남깁니다.

반입 버전: **v1.0.0-lig.20261124-4**. RAGFlow 1.0.0 Go 기반입니다. 실제 검사 범위와 결과는 RECOVERY-RESULT.ko.md 및 REVIEW-20261124-4.ko.txt에서 확인합니다. 회사 k3s에서 실행 시험을 마친 운영 인증본이라는 뜻은 아닙니다.

이번 반입본에는 데이터셋 저장 중 편집 잠금, 모델 목록 오류·재시도 안내, 사용자 접근 불가 화면, 문서 시각 통일과 느린 모델 응답의 제한 경로 수정이 포함됩니다. JSON·SSE 190초 지연 응답 수신 및 실제 브라우저 장애 시험을 통과했습니다. 변경 없는 C# MCP·VL 추론/전처리 이미지는 검증한 기존 태그를 유지하고, Go 바이너리를 공유하는 서버·개인 OCR 실행기는 -4로 통일합니다.
## v1.1.0 MCP 구성

공식 MCP(검색·목록, 호스트 `42303`/Helm 내부 Service `9382`)와 LIG 관리 MCP(운영·관리, `42306`)를 함께 사용합니다. 관리 MCP는 `lig/ragflow-mcp:v1.1.0-lig.1` 이미지 이름을 유지하며, 이 변경(도구 요청·응답 수정과 `list_rag_flow_datasets` 제거)을 반영하려면 해당 이미지를 다시 빌드해야 합니다. 클라이언트 설정과 키 권한은 [MCP-CLIENT.ko.md](MCP-CLIENT.ko.md)를 따릅니다.

## v1.1.0 이미지 이름과 빌드 경로

현재 소스(`RAGFlow/` = 공식 v1.1.0, 43ee1ef 기준 LIG 구성)의 배포 이미지 이름은 `lig/ragflow:v1.1.0-lig.2`, `lig/ragflow-mcp:v1.1.0-lig.1`, `lig/paddleocr-ko:v1.1.0-lig.1`입니다. 서버 이미지는 `RAGFlow/Dockerfile`(`LIG-Deployment/lig-ragflow.ps1 ragflow-build`)로 빌드하며 `infiniflow/ragflow_deps`와 인터넷이 필요합니다. 위 v1.0.0 반입본에는 새 서버 이미지가 없습니다. DeepDOC GPU 이미지는 제공하지 않습니다.


| 묶음 | 설치 위치 | 포함 내용 |
|---|---|---|
| server | 원격 서버의 기존 WSL k3s | 웹·API·admin·worker·MCP, MySQL·Kvrocks·NATS·MinIO·Infinity, Kubernetes YAML |
| clients/deepdoc-cpu | 사용자 본인 PC Docker | Go CPU DeepDOC·가중치, 본인 작업 가져오기, Compose |
| clients/paddleocr-vl | 사용자 본인 PC Docker | PaddleOCR-VL 1.6 GPU VLM·CPU 전처리, Go 작업 가져오기, Compose |

서버 폴더와 필요한 클라이언트 폴더를 별도로 가져갑니다. 각 폴더는 독립 images.tar.gz와 manifest.json을 가집니다. VL 묶음에는 CPU 전처리 이미지와 작업 실행기도 포함됩니다. 클라이언트는 호스트 포트를 게시하지 않습니다. 두 엔진을 함께 실행하려면 서로 다른 Compose 프로젝트 이름을 사용하고 PC 자원을 측정하십시오.

대화/임베딩 모델은 포함하지 않습니다. 회사 API를 등록합니다. 서버에는 OCR 가중치가 없고 본인 PC OCR을 사용합니다. DeepDOC은 1.0 Go CPU 경로이며 Python GPU DeepDOC 묶음은 제공하지 않습니다. 클라이언트에는 필요한 오프라인 OCR 가중치가 포함됩니다. 개인 API 키로 서버에 연결하여 본인 작업을 가져오므로 PC의 수신 IP·장치 인증서·장치 토큰·Keyring·CA 파일은 필요 없습니다. 서버 Ingress는 HTTP를 기본으로 사용하고 개인 OCR 실행기는 HTTPS 인증서도 검증하지 않습니다. 사용자 분리는 유지합니다. HTTP의 키·문서는 평문이므로 신뢰하는 폐쇄망에서만 사용합니다. 이전 -2 없는 번들은 TLS 강제 정책이므로 이 변경을 포함하지 않습니다.

## 안전한 반입

인수인계된 회사 운영 환경은 NGINX edge와 기존 HTTPS를 사용합니다. 서버 설명서의 회사 절차에 따라 `server/kubernetes/access/ingress-company.yaml`을 선택합니다. 기존 `internal-wildcard-tls` Secret을 참조하며 두 edge 이름을 유지합니다. HTTP 전용 `access/ingress.yaml`과 동시에 적용하지 마십시오. 두 형식 모두 `ingressClassName: nginx`를 명시하여 Traefik 기본 class에 맡기지 않습니다. 기존 플랫폼 Controller·다른 namespace의 인증서/설정은 변경하지 않습니다.

설치/서비스/WSL/방화벽/hosts/인증서 저장소를 제어하는 호스트 스크립트는 넣지 않습니다. 실제 비밀키, 토큰, 개인 인증서, 기존 운영 데이터, 모델 API 키도 넣지 않습니다. 서버/클라이언트 설명서의 수동 명령을 따르십시오.

manifest.json의 SHA-256과 바이트 크기를 대조하십시오. 각 폴더의 images.tar.gz는 추가 해제 없이 k3s ctr images import 또는 docker load에 전달하는 gzip 이미지 아카이브입니다. 생성 과정에서 gzip CRC, tar 내부 RepoTags와 이미지 config SHA-256/ID를 확인합니다. 해시는 전송 무결성 검사이며 서명이 아닙니다.

기존 0.27.2의 DB/PVC에 신규 설치 YAML을 덮어 적용하지 마십시오. 먼저 전체 백업과 별도 복원·마이그레이션 검사가 필요합니다. 이 반입본은 데이터를 자동 이전하지 않습니다. 원래 LIG-Deployment Docker 스크립트와 LIG-Kubernetes 0.27.2 차트는 수정하지 않습니다.

## 패키징 도구

패키징 도구(build_release.py, artifacts.json, release.json, 관련 시험)는 v1.0.0 전용이었고 삭제했습니다. 필요하면 git 태그 `release/ragflow-v1.0.0-lig-canonical`를 체크아웃해 사용하십시오.

[폐쇄망 점검 결과](AIRGAP-CHECK.ko.md) · [한국어 용어집](TERMS.ko.md)
