# LIG AI Knowledge Hub — 서버/클라이언트 분리 반입본

> 이 패키징 도구(build_release.py, artifacts.json 등)는 v1.0.0 전용이며 LIG-Migration/v1.0.0 전체를 입력으로 씁니다. 해당 디렉터리는 삭제됐으므로 git 태그 `release/ragflow-v1.0.0-lig-canonical`을 체크아웃해 사용하십시오.

반입 버전: **v1.0.0-lig.20261124-4**. RAGFlow 1.0.0 Go 기반입니다. 현재 소스·이미지 ID·검사 로그가 일치하는 검증 기록이 없으면 패키징을 거부합니다. 실제 검사 범위와 결과는 server/verification/artifacts.json, server/verification/RECOVERY-RESULT.ko.md 및 REVIEW-20261124-4.ko.txt에서 확인합니다. 회사 k3s에서 실행 시험을 마친 운영 인증본이라는 뜻은 아닙니다.

이번 반입본에는 데이터셋 저장 중 편집 잠금, 모델 목록 오류·재시도 안내, 사용자 접근 불가 화면, 문서 시각 통일과 느린 모델 응답의 제한 경로 수정이 포함됩니다. JSON·SSE 190초 지연 응답 수신 및 실제 브라우저 장애 시험을 통과했습니다. 변경 없는 C# MCP·VL 추론/전처리 이미지는 검증한 기존 태그를 유지하고, Go 바이너리를 공유하는 서버·개인 OCR 실행기는 -4로 통일합니다.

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

## 개발 PC의 패키징

저장소 루트에서 PyYAML이 있는 개발용 Python으로 실행합니다.

```text
python LIG-Release/build_release.py --output F:/LIG-RAGFlow-Releases/LIG-v1.0.0-20261124-4
```

release.json의 이미지들을 먼저 별도 환경에서 빌드·검증합니다. artifacts.json은 현재 소스 해시, 이미지 ID, 바이너리/DeepDOC 가중치 해시, Go·프런트·이미지 실행 검사 로그와 연결됩니다. 소스·태그·로그가 이후 바뀌면 재검사 없이 패키징할 수 없습니다. 패키징 중 이미지를 덮어 빌드하지 않습니다. 패키징 도구 자체는 반입하지 않습니다. 출력은 소스 밖의 새 폴더여야 합니다. 완료 manifest가 없는 폴더는 불완전한 출력입니다.

중단된 자체 출력에만 --resume을 지정할 수 있습니다. 완료 manifest가 있으면 덮어쓰지 않으며, 재사용 아카이브도 전체 CRC·이미지 ID를 재검사합니다. 새 설정 파일을 재생성하고 실제 입력 소스 해시를 다시 기록합니다. 불완전한 .partial 출력은 다시 만듭니다.

Windows에서 신규 Docker save 전에 시스템 드라이브 여유 공간을 검사합니다. 출력 파일을 F:에 쓰더라도 Docker는 C:의 가상 디스크에 원시 계층을 임시 저장할 수 있습니다. 공간이 부족하면 내보내기를 시작하지 않습니다. 기존 검증 아카이브 재사용은 원시 계층을 다시 생성하지 않습니다.
