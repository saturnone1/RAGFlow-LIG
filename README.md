# RAG-LIG workspace

## 회사용 수동 배포 반입본

별도 환경에서 검증한 v1.0.0 Go 서버 이미지 + Kubernetes YAML과 개인 OCR 이미지 + Compose를 분리해 제공합니다. 시스템 서비스·WSL·방화벽을 제어하는 설치 스크립트는 반입본에 포함하지 않습니다. 배포 버전·설치·검증 범위는 [LIG-Release/README.ko.md](LIG-Release/README.ko.md)를 참고하십시오. 기존 0.27.2 Docker Compose/차트와 원본 폴더는 별도로 보존하며 운영 데이터를 자동 이전하지 않습니다.

1.0 패키징 도구는 삭제했으며 태그 `release/ragflow-v1.0.0-lig-canonical`에서 복구합니다. 기능별 변경과 검증의 경계는 [복구·검증 정리](LIG-Release/RECOVERY-RESULT.ko.md), 실제 반입 완료 여부는 각 묶음의 manifest.json을 기준으로 확인합니다.

- 서버: 기존 **Windows WSL의 Kubernetes/k3s**에 이미지와 YAML을 반입합니다. 서버에서 Docker를 함께 운영할 필요가 없습니다. [서버 안내](LIG-Release/SERVER.ko.md)
- 개인 OCR: 본인 PC의 **일반 Docker Compose**로 실행합니다. 서버 HTTP/HTTPS 주소와 본인 API 키만 설정합니다. HTTPS 강제·CA 파일·인증서 검증은 없으며 사용자 권한 검사는 유지합니다. 신뢰하는 폐쇄망 전용입니다. [클라이언트 안내](LIG-Release/CLIENT.ko.md)
- 연결: 클라이언트가 서버에 접속해 본인 작업을 가져옵니다. PC 수신 포트, IP 등록, 장치별 인증서·토큰·Keyring은 필요 없습니다. 팀에 문서를 공유해도 다른 사람의 개인 OCR로 실행되지 않습니다.

- `RAGFlow/`: RAGFlow v1.1.0 (43ee1ef) with LIG changes; see LIG-Migration/v1.1.0
- `RAGFlow-MCP-LIG/`: LIG management MCP adapter (admin tools only; search uses the official RAGFlow MCP, enabled in the Compose and Helm deployments). Client setup for both: [`LIG-Release/MCP-CLIENT.ko.md`](LIG-Release/MCP-CLIENT.ko.md)
- `LIG-Deployment/`: local Docker Compose overlay, environment files, and air-gap scripts

RAGFlow is started from `LIG-Deployment/lig-ragflow.ps1` while the upstream source remains isolated under `RAGFlow/`.

Deployment, document-processing architecture, parser policy, worker tuning, and diagnostics are documented in [`LIG-Deployment/README.ko.md`](LIG-Deployment/README.ko.md). Run `./LIG-Deployment/lig-ragflow.ps1 diagnostics` to collect a redacted operational report.
# 개인 PC OCR

회사 임베딩·대화 모델은 원격 API로 사용하고, PaddleOCR-VL/DeepDOC은 문서 업로더 본인 PC에서 실행합니다. 현재 1.0용 설치·연결 방법은 [LIG-Release/CLIENT.ko.md](LIG-Release/CLIENT.ko.md), 모델·이미지 구성은 [LIG-Release/OCR-RUNTIMES.ko.txt](LIG-Release/OCR-RUNTIMES.ko.txt)를 참고하십시오. 현재 DeepDOC은 Go CPU 경로입니다.

