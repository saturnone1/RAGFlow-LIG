# LIG RAGFlow 경량 배포

이 구성은 공식 RAGFlow `v0.27.2`를 수정하지 않고 Windows 노트북과 에어갭 환경에서 관리하기 위한 오버레이입니다. 특정 PDF에 종속되지 않으며, 문서 저장·파싱·청킹·검색은 RAGFlow가 담당합니다.

## 선택한 구성

- 문서 엔진: Elasticsearch 대신 Infinity
- 실행 장치: 로컬 기본 CPU, 에어갭 번들은 NVIDIA DeepDoc GPU 설치도 지원
- GPU 런타임: DeepDOC용 CUDA 12.8·cuDNN 9 RAGFlow 이미지와 선택형 PaddleOCR-VL VLM
- 한국어 OCR: `korean_PP-OCRv5_mobile_rec` 모델을 포함한 CPU PaddleOCR 서비스 선택 실행
- 내부 서비스: RAGFlow, 한국어 PaddleOCR, LIG 관리 MCP, Infinity, MySQL, MinIO, Valkey
- 온라인 임베딩 선택지: NVIDIA 공개 API의 `nvidia/llama-nemotron-embed-vl-1b-v2`
- 선택 설치 임베딩: TEI CPU 기반 `Qwen/Qwen3-Embedding-0.6B`(1024차원, 모델과 런타임을 별도 에어갭 아카이브에 포함)
- 제외: Kibana, Sandbox, 별도 Docling 서비스
- 네트워크: 웹 UI·REST API·공식 MCP·LIG 관리 MCP만 `0.0.0.0`에 공개하고 DB·Redis·MinIO·Infinity·OCR 상태 포트는 `127.0.0.1` 유지
- 포트 블록: 다른 로컬 MCP 서버와 분리한 `42300`~`42318`
- 웹 UI: `http://127.0.0.1:42300`
- REST API: `http://127.0.0.1:42301`
- 공식 MCP: `http://127.0.0.1:42303/mcp`
- LIG 관리 MCP: `http://127.0.0.1:42306/mcp`
- 한국어 PaddleOCR 상태: `http://127.0.0.1:42316/health`
- 선택형 Qwen3 임베딩 상태: `http://127.0.0.1:42317/health`
- 선택형 PaddleOCR-VL 상태: `http://127.0.0.1:42318/health`
- 로그: 컨테이너마다 최대 20 MiB 파일 3개
- 동시 처리: CPU·GPU 모두 기본 task executor 3개와 worker당 task/parser 슬롯 1개. 작업은 거부하지 않고 대기시키며, 실제 메모리·VRAM 사용량에 따라 운영자가 worker 수를 조정
- 취소·장애 복구: 협력 가능한 파서는 즉시 중단하고, 네이티브/외부 파서가 취소를 무시하면 격리된 task executor 프로세스만 5초 후 재기동합니다. 컨테이너 교체로 이전 consumer에 남은 Redis pending 메시지는 5분 유휴 후 현재 worker가 자동 인계하며, 갱신형 task lease로 중복 실행을 막습니다.
- 자원: Compose에서 컨테이너별 CPU·시스템 RAM 상한을 두지 않으며, upstream Infinity의 RAM 상한도 LIG 오버레이에서 해제. Docker Engine 또는 서버 운영 정책의 전체 자원 범위를 사용

전체 호스트 포트 배치는 다음과 같습니다. 컨테이너 내부 기본 포트는 바꾸지 않고 Windows 호스트에 공개되는 포트만 정렬했습니다.

| 포트 | 서비스 |
| --- | --- |
| `42300` | LIG 웹 UI |
| `42301` | RAGFlow REST API |
| `42302` | RAGFlow Admin API |
| `42303` | RAGFlow 공식 MCP |
| `42304` | Go Admin |
| `42305` | Go HTTP |
| `42306` | LIG 관리 MCP |
| `42307` | LIG 웹 HTTPS |
| `42308` | MySQL |
| `42309` | MinIO API |
| `42310` | MinIO Console |
| `42311` | Valkey/Redis |
| `42312` | Infinity Thrift |
| `42313` | Infinity HTTP |
| `42314` | Infinity PostgreSQL 호환 포트 |
| `42316` | 한국어 PaddleOCR API |
| `42317` | 선택형 Qwen3 임베딩 API |
| `42318` | 선택형 PaddleOCR-VL 호환 API |

`LIG-Deployment/.env.lig`는 upstream 기본값을 덮어쓰고, `LIG-Deployment/docker-compose.lig.yml`은 로그 크기 상한과 LIG 서비스 구성을 추가합니다. 문서 암호 처리와 OCR/청킹 보강이 적용된 경로를 기본 사용하도록 `API_PROXY_SCHEME=python`을 설정합니다. upstream의 Go/Hybrid 모드를 명시적으로 선택하는 기능은 막지 않지만, 그 경로에서는 LIG 문서 암호와 OCR 보강 전체가 적용되지 않습니다. 컨테이너별 CPU·시스템 RAM 상한은 두지 않습니다. 로그 회전 상한은 디스크 고갈 방지 설정이므로 유지합니다. 공식 소스와 Compose는 `RAGFlow/` 아래에 원본 그대로 유지되며, 데이터는 named volume에 저장되므로 컨테이너를 다시 만들어도 유지됩니다.

## 실행

PowerShell에서 다음 명령을 사용합니다.

```powershell
cd LIG-Deployment
Copy-Item .env.secret.example .env.secret
.\lig-ragflow.ps1 config
.\lig-ragflow.ps1 pull
.\lig-ragflow.ps1 build
.\verify-cpu-images.ps1
.\lig-ragflow.ps1 start
```

`config`는 문서 암호 키와 OCR 내부 통신 토큰만 생성합니다. MCP 인증 정보는 서버에 만들지 않으며 각 클라이언트가 개인 RAGFlow API 키를 Bearer로 전달합니다. `verify-cpu-images.ps1`은 별도 테스트 패키지를 설치하지 않고 빌드된 이미지 안에서 암호 PDF의 실제 본문 보존, 일반 문서의 잔존 암호 제거, 청킹 방식 변경 시 봉인 암호 승계, OCR/청킹 런타임 패치 포함, 한국어 PP-OCRv5 모델 메타데이터와 대형 페이지 축소 계산, MCP .NET 런타임을 검사합니다.

`lig/ragflow-ui`·`lig/ragflow-ui-gpu` 이미지의 빌드 정의(LIG-UI/Dockerfile, Dockerfile.gpu)와 `ui-build`·`gpu-build` 동작은 삭제됐습니다. 이미지는 기존 빌드나 에어갭 번들에서 반입하고, 새로 빌드해야 하면 태그 `archive/ragflow-v0.27.2-9a3c29a`에서 복구합니다.

RAGFlow UI에서 **설정 → 모델 공급자 → NVIDIA**를 열어 다음 임베딩 모델을 등록하고 기본 Embedding 모델로 지정합니다.

- API base: `https://integrate.api.nvidia.com/v1/embeddings`
- 모델명: `nvidia/llama-nemotron-embed-vl-1b-v2`
- 모델 유형: `Embedding`
- 최대 토큰: `10240`

NVIDIA API 키는 Compose 파일이나 저장소에 기록하지 않고 RAGFlow UI의 공급자 자격증명에만 입력합니다. NVIDIA 공개 API를 사용하려면 RAGFlow 컨테이너에서 `integrate.api.nvidia.com`으로 HTTPS 통신할 수 있어야 합니다.

로컬 Qwen3 임베딩은 기본 설치와 별도로 다음 명령으로 빌드하고 시작합니다. 기본 `start`는 이 선택 서비스를 자동으로 추가하지 않습니다.

```powershell
.\lig-ragflow.ps1 embedding-build
.\lig-ragflow.ps1 embedding-start
.\lig-ragflow.ps1 embedding-test
```

RAGFlow에는 공급자 `HuggingFace`, 모델명 `Qwen/Qwen3-Embedding-0.6B`, Base URL `http://qwen3-embedding:8080`, 유형 `Embedding`, 최대 토큰 `2048`로 등록합니다. Docker 호스트에서 직접 시험할 때만 `http://127.0.0.1:42317`을 사용합니다. CPU 추론의 공급자 요청 제한시간은 300초이며 `.env.lig`의 `EMBEDDING_BATCH_SIZE=4`를 사용합니다. 임베딩 처리량은 이 값이 아니라 `MAX_CONCURRENT_EMBEDDERS=4`가 결정합니다. 12코어 호스트에서 요청 16건 기준 동시성 1이 80.94초, 4가 11.36초입니다. 4는 `--max-batch-requests`와 같은 값이라 TEI가 배치를 즉시 채우는 지점이고, 6(11.35초)은 이득이 없으며 8(12.59초)은 오히려 느려집니다. `EMBEDDING_BATCH_SIZE`와 `qwen3-embedding-tei`의 `--max-batch-tokens 2048`은 올려도 처리량이 늘지 않고 기동 시 메모리만 커집니다(2048에서 3.3GB, 8192에서 15.3GB). TEI의 `--max-concurrent-requests 8`도 올리면 전 구간이 절반 속도가 됩니다. 모두 그대로 두십시오. `EMBEDDING_MAX_CONCURRENT_REQUESTS=6`은 어댑터가 문서 처리와 사용자 검색 질의를 동시에 넘길 수 있게 해 검색이 처리 중인 배치 뒤에서 대기하지 않게 하고, `HUGGINGFACE_EMBEDDING_MAX_RETRIES=0`은 문서 처리 중 일시적인 TEI 재기동에도 제한 횟수 없이 재연결합니다. 대화 검색은 `HUGGINGFACE_EMBEDDING_QUERY_MAX_RETRIES=3`으로 무한 대기하지 않고 명시적인 장애를 반환합니다. 이 값들은 CPU·RAM 사용량이나 문서 전체 크기의 상한이 아닙니다.

상태와 로그는 다음처럼 확인합니다.

```powershell
.\lig-ragflow.ps1 status
.\lig-ragflow.ps1 diagnostics
.\lig-ragflow.ps1 recovery-test
.\lig-ragflow.ps1 logs
```

`diagnostics`는 비밀값을 출력하지 않고 UI·API·두 MCP의 정확한 주소와 MCP initialize 결과, Compose 서비스 상태, 의존성 health, Redis stream의 길이·pending·lag·consumer 수, task executor heartbeat, 컨테이너 CPU·메모리·I/O 스냅숏, 최근 문서 처리 소요시간과 오류를 JSON으로 출력합니다. heartbeat의 `GroupPending`은 consumer group 전체의 미승인 작업 수이고 `GroupLag`는 아직 어느 worker에도 전달되지 않은 작업 수입니다. 최근 30분 이내 종료된 컨테이너도 남을 수 있으므로 `CurrentContainer=true`와 `CurrentTaskExecutorHeartbeatCount`를 현재 worker 수 기준으로 사용합니다. 장애나 장시간 처리 분석 시 결과를 파일로 보관할 수 있습니다.

시작할 때 `ragflow-migrate`가 DB 초기화와 모델 공급자 마이그레이션을 한 번만 수행하고 성공한 뒤 API와 worker가 시작됩니다. 각 컨테이너가 동시에 스키마를 변경하지 않습니다. `recovery-test`는 운영자가 명시적으로 실행할 때만 worker와 Infinity를 순서대로 재시작하고 migration 종료 코드와 API 의존성 상태를 확인하므로 실행 중 처리가 잠시 멈춥니다.

```powershell
.\lig-ragflow.ps1 diagnostics > diagnostics.json
```

일관된 named volume 백업과 무결성 검증 복원은 다음 스크립트를 사용합니다. 백업은 서비스를 잠시 정지한 뒤 MySQL·MinIO·Infinity·Redis를 같은 시점으로 보관하고, 기존에 실행 중이던 선택 서비스도 다시 시작합니다. 백업에는 `.env.secret`이 포함될 수 있으므로 암호화 저장소에 보관합니다.

```powershell
.\backup-ragflow.ps1
.\restore-ragflow.ps1 -Source "C:\Backup\20260828-120000" -ConfirmRestore
```

## 문서 처리 구조와 튜닝

지원 확장자×청킹 방식의 전체 표, HWP/HWPX 변환 손실, 파일 열기 암호 제외 범위와 키 회전·복구 절차는 [DOCUMENT-COMPATIBILITY.ko.md](DOCUMENT-COMPATIBILITY.ko.md)를 기준으로 합니다.

기본 문서 등록 경로는 다음과 같습니다.

```text
업로드 → Redis 작업 큐 → RAGFlow task executor
       → 내장 DeepDoc 파서/OCR → 청킹 → 외부 임베딩 → Infinity 인덱싱
```

데이터셋 설정 저장은 DB의 데이터셋 값과 기존 문서가 소유한 파서 설정을 한 트랜잭션으로 갱신합니다. UI는 저장 완료 후 서버 값을 다시 읽은 뒤 `모든 worker에 반영됨`을 표시합니다. 임베딩 모델·청킹 방식·파서 설정을 바꾸고 이미 처리된 문서가 있으면 저장과 별개로 기존 문서 재처리가 필요하다고 표시하며, PaddleOCR 계열을 선택하면 해당 선택 서비스가 실행 중이어야 함을 함께 안내합니다.

upstream Compose의 `deepdoc` 서비스는 선택 프로파일입니다. 현재 LIG 기본 프로파일에는 포함하지 않으며, task executor 프로세스가 RAGFlow 이미지 안의 DeepDoc 모듈을 직접 호출합니다. `DEEPDOC_URL`을 사용한 독립 서비스 운영을 검증하지 않은 상태에서 `deepdoc` 프로파일만 켜도 ingestion이 자동 분리되지는 않습니다.

한국어 스캔 PDF용 `paddleocr-cpu`는 임베딩 서비스처럼 선택 실행합니다. 기본 `start`에는 포함되지 않으며 필요할 때 `paddleocr-start`, 확인은 `paddleocr-test`, 중지는 `paddleocr-stop`을 사용합니다. 일반 PP-OCRv5는 CPU에서만 실행되어 선택형 PaddleOCR-VL VLM과 VRAM을 다투지 않습니다. 한국어·영어·숫자를 지원하는 모델은 이미지에 선탑재하므로 에어갭에서도 추가 다운로드가 없습니다. 업로드 원본과 페이지별 JSONL 결과는 임시 디스크에 순차 기록하고 작업 만료 후 삭제하므로 대형 PDF 전체를 Python 메모리에 유지하지 않습니다. 데이터셋 언어를 `Korean`, 청킹 방식을 `Naive`, PDF 파서를 `paddleocr-from-env`로 선택하기 전에 서비스를 시작하십시오. RAGFlow는 PDF를 데이터셋의 `task_page_size` 또는 전역 `PDF_TASK_PAGE_SIZE` 단위로 나누고, PaddleOCR에는 `PADDLEOCR_TASK_PAGE_SIZE` 상한을 추가 적용합니다. 각 작업은 해당 페이지만 새 PDF로 구성해 OCR 서비스에 전송하므로 전체 원본을 작업마다 반복 처리하지 않습니다. 텍스트 선택과 복사가 정상인 PDF는 OCR 없이 `Plain Text`가 더 빠르고 정확합니다.

**파일 열기 암호**를 설정한 PDF, Word(`.docx`/`.doc`), Excel(`.xlsx`/`.xls`), PowerPoint(`.pptx`/`.ppt`) 및 HWPX는 업로드 창에서 파일별 비밀번호를 입력할 수 있습니다. 업로드 단계에서 암호를 검증한 뒤 원본 암호화 문서는 그대로 저장하고, 비밀번호는 `.env.secret`의 `LIG_DOCUMENT_PASSWORD_KEY`로 AES-256-GCM 암호화해 문서 설정에 보관합니다. 작업자는 파싱 직전에 메모리에서 문서를 복호화해 기존 파서로 전달합니다. HWPX는 한컴의 AES-256-CBC/PBKDF2 형식을 복호화하고 XML 본문을 텍스트로 변환하며, 일반 HWP 5와 HWPX도 텍스트 문서로 처리합니다. 잘못된 암호는 업로드 오류로 바로 표시되며, 문서의 청킹 방식 설정에서 새 암호를 저장하고 재실행할 수도 있습니다.

암호 PDF 처리 기록이 `OCR started`까지 진행됐다면 입력한 파일 열기 암호는 이미 검증된 것입니다. 권한 제한 PDF에 소유자 암호가 필요한 경우에는 OCR 전에 별도 오류로 중단됩니다. 현재 이미지는 Adobe 계열 암호 PDF를 복호화할 때 암호화된 문서 카탈로그를 복제하지 않고 각 페이지를 새 비암호 PDF로 재구성하여, 페이지 수만 남고 OCR 본문이 비는 문제를 방지합니다.

암호화된 바이너리 HWP는 검증된 공개 복호화 구현이 없어 현재 명시적으로 거부하며 HWPX 또는 DOCX로 다시 저장해야 합니다. HWP 배포용 문서, PDF 권한 제한, Office 편집·시트 보호처럼 열람이 아니라 사용 권한을 제한하는 문서는 우회하지 않습니다. Microsoft IRM/MIP/AIP, FASOO 등 계정·인증서·권한 서버 기반 DRM도 대상이 아닙니다. 레거시 `.xls`와 `.ppt`의 오래된 암호 규격은 복호화 라이브러리의 실험적·부분 지원 범위에 따라 거부될 수 있습니다.

`LIG_DOCUMENT_PASSWORD_KEY`는 최초 `config`/`start` 또는 에어갭 반입 때 자동 생성됩니다. 기존 `LIG_PDF_PASSWORD_KEY`가 있으면 같은 키 값을 새 이름으로 자동 이전하여 저장된 PDF 암호를 계속 사용할 수 있습니다. 이 값을 잃거나 바꾸면 기존에 저장한 문서 비밀번호를 해제할 수 없으므로 `.env.secret`을 운영 백업에 포함하되 Git이나 에어갭 배포 묶음에는 넣지 마십시오. 비밀번호 평문과 내부 암호문은 API 응답 및 진단 출력에 포함되지 않습니다. 운영 중 키는 `rotate-document-password-key.ps1 audit|rotate`로 감사·회전하며, 회전 전 백업과 DB를 같은 복구 시점으로 관리합니다.

DeepDOC는 삭제하지 않습니다. DeepDOC는 OCR뿐 아니라 레이아웃, 표, 좌표와 이미지 영역을 처리하며 영어·중국어 문서 및 복잡한 편집 문서에서 여전히 별도 가치가 있습니다. 한국어 스캔 문서에서는 DeepDOC 문자 사전에 한글이 없어 PaddleOCR를 사용합니다.

### 선택 설치: PaddleOCR-VL-1.6

최신 복합 문서 파서인 `PaddleOCR-VL-1.6`도 기존 PaddleOCR과 함께 사용할 수 있습니다. 공식 오프라인 pipeline 이미지의 모델 자산을 보존하면서 GPU PaddlePaddle만 동일 버전 CPU 런타임으로 교체한 LIG pipeline 이미지, 공식 vLLM 이미지, LIG 비동기 호환 게이트웨이의 세 컨테이너로 실행합니다. 원본 이미지의 표시 용량이 각각 약 10 GB와 15 GB이므로 기본 배포 용량을 늘리지 않도록 선택 설치로 분리했습니다.

```powershell
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-pull
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-build
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-start
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-test
```

RAGFlow의 **데이터셋 설정 → PDF 파서**에서 `PaddleOCR`를 고르면 실행 중인 선택 서비스에 따라 `paddleocr-from-env`와 `paddleocr-vl-from-env`가 각각 표시됩니다. 일반 한국어 OCR은 `paddleocr-start` 후 `paddleocr-from-env`, 복잡한 표·수식·차트·레이아웃과 다국어 문서는 `paddleocr-vl-start` 후 `paddleocr-vl-from-env`를 선택하십시오. 둘은 RAGFlow가 지원하는 같은 `PaddleOCR` 공급자 엔진을 사용하지만 모델 인스턴스, 내부 URL, Bearer 토큰과 알고리즘은 서로 분리되어 있습니다. 설정 화면에서 공급자를 수동으로 다시 추가할 필요가 없습니다. 기존 설치는 컨테이너를 새 이미지로 재생성한 뒤 최대 30초 안에 실행 중인 프로파일 인스턴스를 자동 생성하거나 활성화합니다.

상태 확인과 중지는 다음과 같습니다.

```powershell
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-status
pwsh LIG-Deployment/lig-ragflow.ps1 paddleocr-vl-stop
```

`paddleocr-vl-start`는 시작 전에 GPU 이름·총 VRAM·사용/여유 VRAM을 출력하고 NVIDIA 컨테이너 접근이 안 되면 즉시 중단합니다. 모델 목록을 열 때 VL gateway의 `/health`를 확인해 정상일 때만 `paddleocr-vl-from-env`를 활성화하며, `paddleocr-vl-stop` 또는 기동 실패 상태에서는 자동으로 비활성화합니다. 따라서 실행되지 않는 VL 모델을 선택해 문서 처리 단계에서 뒤늦게 실패하지 않습니다. `paddleocr-vl-status`는 세 서비스 상태, 현재 VLM 설정, VRAM 사용량과 최근 KV cache/OOM 오류를 보여줍니다. `paddleocr-vl-test`는 VLM, CPU pipeline, gateway를 순서대로 검사해 실패 계층을 구분합니다. `config`는 CPU/GPU 프로필의 일반 PP-OCRv5 장치, VL pipeline CPU, VL VLM GPU와 Infinity 무상한 구성을 자동 검증합니다.

12 GiB GPU용 VL 기본값은 일반 PP-OCRv5와 레이아웃 파이프라인을 CPU에서 실행하고 0.9B VLM만 GPU에서 실행합니다. DeepDOC도 GPU를 사용하므로 두 GPU 경로를 동시에 처리하면 VRAM 경합이 생길 수 있습니다. 공식 이미지의 vLLM 기본값 대신 `gpu-memory-utilization=0.60`, eager 모드, API server 1개, 최대 batch tokens 16,384를 적용해 `No available memory for the cache blocks` 기동 실패와 불필요한 CUDA graph/대형 배치 예약을 줄입니다. `PADDLEOCR_VL_GPU_MEMORY_UTILIZATION`이 너무 낮으면 cache block을 만들 수 없고 너무 높으면 DeepDOC가 사용할 VRAM이 줄어듭니다. `paddleocr-vl-status`는 현재 VRAM과 최근 KV cache/OOM 오류를 함께 표시합니다.

API와 문서 작업기는 별도 컨테이너로 실행됩니다. 문서 작업기가 재시작되어도 웹/API와 데이터베이스가 함께 내려가지 않으며, 동일 작업에는 Redis lease를 사용해 중복 OCR을 막습니다. 기본값은 worker 3개와 worker당 task/parser 슬롯 1개이므로 페이지 범위 작업을 총 3개까지 병렬 처리하며, 선택 실행한 PaddleOCR도 이 구조를 사용합니다. `TASK_EXECUTOR_WORKERS=3`, `MAX_CONCURRENT_TASKS=3`, `MAX_CONCURRENT_CHUNK_BUILDERS=3`으로 모두 올리면 총 3개가 아니라 최대 9개 파서가 열리므로 그렇게 설정하지 마십시오. worker마다 파서 모델 메모리가 중복됩니다.

선택형 Qwen3 TEI CPU 서비스는 현재 설정에서 유휴 메모리 약 1.5 GiB를 추가로 사용합니다. Docker VM 메모리가 부족하면 `TASK_EXECUTOR_WORKERS=1`로 낮추거나 임베딩 서비스를 별도 서버에서 운영하십시오. Compose는 시스템 RAM 상한을 강제로 설정하지 않습니다.

```dotenv
TASK_EXECUTOR_WORKERS=3
MAX_CONCURRENT_TASKS=1
MAX_CONCURRENT_CHUNK_BUILDERS=1
PDF_TASK_PAGE_SIZE=40
ADAPTIVE_PDF_TASK_PAGE_SIZE=false
```

문서 bulk와 thread pool은 RAGFlow upstream 기본값을 사용합니다. 로컬 Qwen3 CPU 경로의 공급자 요청 제한시간은 300초이고 embedding batch는 4입니다. 요청 단위 조정이며 자원 상한은 아닙니다. `.env.lig` 변경은 `stop` 후 `start`로 반영되며, `config`와 `start`가 값을 검증합니다. 데이터셋 화면에서 저장한 파서와 OCR 모델 설정은 공유 DB의 데이터셋 및 기존 문서 설정에 즉시 함께 기록되어 모든 task executor가 같은 값을 읽습니다. 대기 중인 작업과 이후 재실행은 새 값을 사용하며, 이미 파싱 중인 작업은 중간에 URL이나 파서를 바꾸어 결과가 섞이지 않도록 시작 시점 설정을 끝까지 유지합니다. 환경변수는 누락된 로컬 모델을 최초 생성할 때만 쓰며 이후 UI에서 저장한 URL·토큰·알고리즘·API 방식을 덮어쓰지 않습니다. 저장 성공 표시는 최신 데이터셋 상세정보를 다시 받은 뒤 나타납니다. 진행 로그 필드는 LONGTEXT로 확장되어 기본적으로 문서별 최근 4 MiB, task별 최근 256 KiB를 표시합니다.

사내 원격 PaddleX/PaddleOCR 서빙 주소를 직접 등록할 때는 `API 방식`을 사용합니다. `자동`은 번들 내부 `paddleocr`/`paddleocr-vl` 주소에는 RAGFlow Job API를, 그 밖의 주소에는 페이지 이미지를 Base64 JSON으로 보내는 PaddleX API를 선택합니다. 주소 형태가 자동 판별과 다르면 `RAGFlow Job API` 또는 `PaddleX Image API`로 명시하십시오. 이미지 API 동시 요청 수와 PDF 렌더링 DPI는 데이터셋 설정과 모델 공급자 설정에서 변경할 수 있으며, DPI는 번들 Job API에도 같은 작업 단위로 전달됩니다. 기본 144 DPI는 MIL-STD-2525C의 본문·기호표·혼합 페이지를 144/180/216/240/300 DPI로 비교했을 때 평균 단어 F1이 가장 높고 300 DPI 대비 픽셀량이 약 23%여서 선택했습니다. 아주 작은 글자의 검출량이 부족한 스캔 문서만 216 DPI를 먼저 시험하십시오.

`diagnostics`의 `PaddleOcrEffectiveMaxDirectRequests`는 `task executor 수 × worker당 실제 parser 슬롯 × 페이지 동시 요청 수`로 계산한 원격 OCR의 실효 최대 동시 요청입니다. 기본값은 `3 × 1 × 8 = 24`입니다. 자원 상한을 강제하지 않으며, 원격 서버 처리량에 맞게 프로파일별 `이미지 API 동시 요청` 값을 조정하는 판단 자료로 사용합니다.

모델 공급자 화면의 PaddleOCR 프로파일은 서로 독립된 인스턴스입니다. `paddleocr-from-env`는 일반 PP-OCRv5, `paddleocr-vl-from-env`는 PaddleOCR-VL이며 사용자가 추가한 사내 원격 프로파일은 입력한 인스턴스 이름으로 별도 보존됩니다. 모델 목록을 열 때 두 번들 프로파일을 각각 관리하고, URL·토큰·알고리즘을 인스턴스 ID 기준으로 조회하므로 첫 번째 PaddleOCR 모델이 임의로 선택되지 않습니다. 과거 자동 생성된 `paddleocr-from-env(숫자)` 중 URL과 알고리즘이 정식 프로파일과 같은 항목은 데이터셋·문서 참조를 정식 이름으로 트랜잭션 마이그레이션한 뒤 비활성화합니다. 이미 비활성화된 항목에는 반복 UPDATE를 하지 않습니다. 데이터셋에서 특정 프로파일을 선택하면 그 전체 모델 식별자가 작업에 저장됩니다.

PaddleX의 `/ocr`와 `/layout-parsing` endpoint는 PDF 파일 자체가 아니라 이미지 입력을 받습니다. `PaddleX Image API` 경로는 PDF를 기본 144 DPI로 렌더링하고 `이미지 API 동시 요청` 수만큼만 메모리에 올려 페이지 순서를 유지한 채 결과를 합칩니다. PDF 헤더 앞에 불필요한 바이트가 붙은 파일도 첫 1,024바이트와 pypdf 판별을 통해 PDF로 처리합니다. 따라서 원격 PaddleX에서 PDF가 거부되는 문제를 단순 재시도가 아니라 입력 형식 변환으로 해결합니다.

Infinity에는 컨테이너 CPU·메모리 상한을 두지 않습니다. `config`가 최종 Compose 결과에 상한이 남아 있으면 시작 전에 실패합니다. LIG 런타임은 문자열 Bash 명령이나 `eval` 없이 Python/실행 파일 인자 배열로 서비스를 시작합니다. 초기 병목 판단 순서는 다음과 같습니다.

내부 PaddleOCR의 문서 크기와 페이지 수는 기본적으로 제한하지 않습니다. RAGFlow는 DeepDOC, Plain Text, Docling을 비롯해 페이지 분할이 가능한 모든 PDF 파서를 기본 `PDF_TASK_PAGE_SIZE=40`에 따라 40쪽 작업으로 나눕니다. 데이터셋의 `task_page_size`가 있으면 전역값보다 우선하며, PaddleOCR에는 `PADDLEOCR_TASK_PAGE_SIZE=40` 전송 상한이 추가 적용됩니다. `One`, 지식 그래프 및 목차 추출처럼 전체 문서 문맥이 필요한 모드는 페이지를 분할하지 않습니다. 기본 `ADAPTIVE_PDF_TASK_PAGE_SIZE=false`이므로 시스템 RAM에 따라 40쪽이 더 작게 바뀌지 않습니다. 메모리 적응 축소가 필요한 장비에서만 이를 `true`로 변경하십시오. OCR 서비스는 페이지를 한 장씩 렌더링하며 큰 페이지는 현재 메모리 예산에 맞게 축소하고, OCR 큐가 차면 거부하지 않고 순서를 기다립니다. `MAX_CONTENT_LENGTH`, `LIG_DOCUMENT_MAX_BYTES`, `PADDLEOCR_MAX_UPLOAD_BYTES`, `PADDLEOCR_MAX_PDF_PAGES`의 `0`은 무제한입니다. 완료·실패 결과만 TTL 후 삭제하고 실행 중 작업은 정리하지 않습니다. 일반 PaddleOCR 토큰, VL 토큰, 공식 MCP 서버 키와 문서 암호화 키는 최초 실행 때 각각 생성해 `%LOCALAPPDATA%\LIG-RAGFlow\.env.secret`에도 보존합니다.

1. `diagnostics`의 task executor heartbeat 수가 설정값과 일치하는지 확인합니다.
2. UI의 문서 처리 상세에서 현재 단계와 실제 `process_duration`을 확인합니다.
3. 진단 결과의 `RecentStageTimings`에서 `Chunk doc`, `Indexing doc`, 전체 `Done` 소요시간을 비교합니다.
4. `ContainerStats`의 CPU·메모리·Block I/O와 `Health`의 응답시간을 함께 봅니다.

현재 v0.27.2 프런트엔드는 자체적으로 잔여시간을 계산하지 않습니다. API의 진행률, `progress_msg`, 시작 시각과 실제 경과시간을 표시하므로 “7시간” 같은 값이 보이면 해당 화면·API 응답을 먼저 확인해야 합니다. 초기 일부 페이지를 근거로 한 임의 ETA 보정 로직은 추가하지 않았습니다.

문서 유형별 권장 파서 정책은 다음과 같습니다.

| 문서 유형 | 우선 전략 |
| --- | --- |
| 텍스트 선택이 가능한 일반 PDF | 일반 파서로 시작하고 결과 품질 확인 |
| 스캔 PDF | OCR이 포함된 DeepDoc 경로 사용 |
| 표·다단 편집이 중요한 PDF | 레이아웃·표 분석을 켜고 샘플 품질/시간 비교 |
| 복잡한 보고서·논문 | Docling/MinerU를 별도 검증한 후 데이터셋 단위 선택 |
| 이미지·도면 의미 분석 | VLM을 명시적으로 등록하고 필요한 데이터셋에만 적용 |

파서나 embedding 모델을 바꾸면 기존 벡터와 새 벡터를 섞지 마십시오. embedding 차원과 의미 공간이 달라질 수 있으므로 해당 데이터셋은 재인덱싱하거나 새 데이터셋으로 검증해야 합니다.

이 배포는 Infinity를 사용하므로 Elasticsearch heap/health 명령은 적용 대상이 아닙니다. 외부 NVIDIA embedding은 온라인 환경용이고, 폐쇄망에서는 번들의 선택형 Qwen3 TEI 또는 사내 embedding endpoint를 등록합니다. 생성 LLM과 embedding 모델의 역할은 서로 대체되지 않습니다.

`stop`은 컨테이너와 네트워크만 제거하며 데이터 볼륨은 삭제하지 않습니다.

```powershell
.\lig-ragflow.ps1 stop
```

## 디스크 기준

공식 50 GB 권장은 이미지, 검색 엔진, 모델, 문서 증가분까지 여유 있게 포함한 운영 기준입니다. 기본 RAGFlow 설치와 선택형 Qwen3 이미지 아카이브는 분리되어 있으며, Qwen3 모델 이미지는 로컬 Docker에 약 1.18 GB를 추가합니다. 스크립트는 pull/start 전에 C 드라이브 여유 공간 20 GiB를 검사합니다. 문서 원본, 파싱 결과, 인덱스는 계속 증가하므로 `lig-ragflow.ps1 status`의 Docker 사용량을 정기적으로 확인해야 합니다.

Windows의 Docker VHDX는 내부 데이터를 지워도 파일 크기가 즉시 줄지 않습니다. 실제 C 드라이브 공간 회수에는 Docker 종료 후 관리자 권한으로 VHDX 최적화가 별도로 필요합니다.

## 모델과 에어갭

온라인 환경의 기본 구성은 NVIDIA 공개 API의 `nvidia/llama-nemotron-embed-vl-1b-v2`를 사용하므로 로컬 임베딩 모델 메모리가 필요하지 않습니다. RAGFlow의 NVIDIA 드라이버는 문서 인덱싱에는 `input_type=passage`, 검색 질의에는 `input_type=query`를 사용하고 긴 입력은 끝부분을 잘라 요청합니다.

RAGFlow 기본 이미지는 임베딩 모델을 포함하지 않습니다. 이 배포는 Apache-2.0의 `Qwen/Qwen3-Embedding-0.6B`를 커밋 `97b0c614be4d77ee51c0cef4e5f07c00f9eb65b3`으로 고정하고 TEI `cpu-1.9` 이미지에 포함합니다. 모델은 100개 이상 언어와 1024차원 벡터를 지원합니다. 운영 설정은 RAGFlow 청크 처리에 맞춰 요청당 최대 2,048 토큰으로 자동 절단하며, 검색 질의에만 Qwen 권장 instruction을 붙이고 문서 청크는 원문 그대로 임베딩합니다.

에어갭 반입 폴더의 기본 런타임 아카이브에는 RAGFlow, UI, MCP, Infinity, MySQL, MinIO, Valkey만 들어갑니다. 임베딩 모델과 일반 PaddleOCR 및 PaddleOCR-VL 이미지는 기본 아카이브에서 모두 제외하고, 각각 `-IncludeEmbedding`, `-IncludePaddleOcr`, `-IncludePaddleOcrVl`로 만드는 독립 추가 아카이브에만 넣습니다. CUDA 12.8 DeepDOC용 RAGFlow 이미지는 `-IncludeGpu`를 지정한 경우 기본 런타임 아카이브에 함께 들어갑니다.

온라인 PC에서 먼저 `build`를 완료한 뒤 반입 묶음을 만듭니다. GPU를 동봉할 때만 `-IncludeGpu`, 임베딩을 동봉할 때만 `embedding-build`와 `-IncludeEmbedding`이 필요합니다. 일반 PaddleOCR은 `-IncludePaddleOcr`, PaddleOCR-VL은 `paddleocr-vl-build` 후 `-IncludePaddleOcrVl`로 추가합니다. 결과 폴더에는 기본 런타임과 선택 패키지가 서로 다른 gzip 아카이브로 생성되며, 기본 `install.ps1`/`install-gpu.ps1`은 추가 아카이브를 로드하지 않습니다. 원본 Git 저장소는 폐쇄망 PC에 필요하지 않고 `.env.secret`은 보안상 묶음에 포함하지 않습니다.
내보내기 대상은 기존 파일이나 비밀값이 섞이지 않은 빈 폴더여야 합니다.

```powershell
.\airgap-export.ps1 -Destination D:\LIG-RAGFlow-Airgap `
  -IncludeGpu -IncludeEmbedding -IncludePaddleOcr -IncludePaddleOcrVl
```

생성된 `D:\LIG-RAGFlow-Airgap` 폴더 전체를 폐쇄망 PC로 복사한 후 Docker Desktop을 시작하고 다음 한 줄로 설치합니다.

```powershell
cd D:\LIG-RAGFlow-Airgap
.\install.ps1
```

NVIDIA GPU 장비에는 다음 설치 스크립트를 사용합니다. CUDA 접근이 확인되지 않으면 설치가 즉시 실패합니다.

```powershell
.\install-gpu.ps1
```

이후 CPU 장비는 `start.ps1`, GPU 장비는 `start-gpu.ps1`로 시작합니다. GPU 진단은 `diagnostics-gpu.ps1`을 사용합니다.

폐쇄망 장비에 사내 임베딩 서버가 없다면 기본 설치 후 다음 스크립트를 한 번 더 실행합니다. 이후 재부팅 시 컨테이너의 `unless-stopped` 정책으로 자동 시작되며, 수동 시작·중지·검증 스크립트도 함께 제공됩니다.

```powershell
.\install-embedding-cpu.ps1
.\test-embedding.ps1
```

폐쇄망 내부 vLLM을 사용할 때는 RAGFlow에 vLLM의 OpenAI 호환 base URL과 모델명을 등록합니다. vLLM이 Docker 호스트에서 실행되면 `http://host.docker.internal:<port>/v1`, 별도 폐쇄망 서버라면 `http://<internal-vllm-host>:<port>/v1` 형태를 사용합니다. RAGFlow 컨테이너 내부의 `127.0.0.1`은 vLLM 호스트가 아니므로 base URL로 사용하지 않습니다.

## MCP 범위

RAGFlow 기본 MCP는 검색과 데이터셋·채팅 목록 조회에 집중합니다. 이 Compose는 공식 MCP `http://<RAG-PC-IP>:42303/mcp`와 LIG 관리 MCP `http://<RAG-PC-IP>:42306/mcp`를 RAGFlow와 함께 시작합니다. 두 MCP 모두 클라이언트가 보낸 `Authorization: Bearer <개인 RAGFlow API 키>`를 RAGFlow API에 그대로 전달합니다. 따라서 Web UI와 동일한 테넌트 권한이 적용되며 다른 사용자의 비공개 데이터셋은 조회하거나 수정할 수 없습니다. API 키는 Web UI의 개인 설정 API 메뉴에서 사용자별로 발급하십시오. 기존 배포가 만들었던 첫 테넌트 공용 MCP 키는 마이그레이션 컨테이너가 자동 폐기합니다.

폐쇄망 팀 구성은 이메일 초대를 사용하지 않습니다. 사용자가 초기 가입 화면에서 사내 계정을 먼저 만든 뒤 팀 소유자가 `개인 설정 → 팀 → 멤버 추가`에서 그 계정의 이메일을 입력합니다. 등록된 활성 계정이면 수락 대기 없이 즉시 일반 팀원으로 추가되며 메일 서버나 외부 링크가 필요하지 않습니다. 데이터셋 권한을 `team`으로 바꾸면 추가된 팀원은 자신의 Web UI 세션과 개인 API 키를 사용하는 MCP에서 같은 데이터셋을 볼 수 있습니다. `me` 데이터셋은 계속 소유자에게만 보입니다.

`9382`는 RAGFlow 컨테이너 내부 MCP 포트이며 이 배포의 Windows 호스트 접속 포트가 아닙니다. REST API는 `http://127.0.0.1:42301/api/v1/...`에 호출합니다. `42300`은 웹 UI이므로 `http://127.0.0.1:42300/api/v1/chat` 같은 호출은 404가 정상이며, RAGFlow에는 범용 `/api/v1/chat` 단일 엔드포인트가 없습니다. MCP 클라이언트에는 REST API 주소가 아니라 위 `/mcp` 주소를 등록하십시오.

관리 MCP의 파일 작업은 사용자별로 분리됩니다. `rag_flow_file_workspace`가 반환한 계정 전용 폴더에 파일을 넣고 상대 파일명을 전달하십시오. Compose에서는 `LIG-Deployment/mcp-files` 아래에 계정 ID 해시별 폴더가 생성됩니다. 다른 사용자의 폴더, 상위 경로, 심볼릭 링크와 junction을 통한 파일 접근은 거부합니다.

데이터셋 카드와 설정 화면에는 소유자, 개인/팀 공개 범위, 소유자 여부를 표시합니다. 자신의 팀 공유 데이터셋 설정에는 공유 멤버도 표시됩니다. 팀은 계정 소유자의 공간이며 가입한 다른 팀의 개인 데이터셋은 보이지 않습니다. 데이터셋의 공개 범위·파서·모델 설정 변경과 전체 데이터셋 삭제는 소유자만 수행합니다. 공유 문서의 조회·검색·등록·재처리 등은 팀 멤버 권한으로 수행하며, 멤버 제거 후에는 새 API/MCP 요청에서 해당 팀 접근을 잃습니다.

## v0.27.2 업그레이드와 복구

공식 원본은 v0.27.2 태그로 갱신하고 LIG 보강은 빌드 이미지에만 적용합니다. 단일 마이그레이션 컨테이너가 기존 모델 공급자 초기화 다음에 공식 `model_type_merge`와 `tenant_model_id_migration`을 실행하고 성공 시 DB 버전을 v0.27.2로 기록합니다. API와 작업기는 이 완료 조건을 기다립니다. 변환된 모델·DB·Infinity 데이터는 이전 이미지 태그만 지정해 역변환할 수 없으므로 업그레이드 전 일관된 볼륨 백업으로 복구합니다.

Windows에서 `Wsl/0x80070422`가 발생하면 `WSLService`의 시작 유형이 Disabled인지 확인하십시오. Docker Desktop의 WSL 엔진은 이 서비스를 필요로 합니다. 서비스 시작 유형을 Manual로 복구하고 Docker Desktop을 실행해야 합니다. 기존 이미지 시작은 디스크 공간 부족 경고를 표시하지만 이미지 다운로드·빌드용 여유 공간 기준으로 차단하지 않습니다.

## 설정과 임베딩 모델 전환

파서 설정은 공유 DB에 저장되며 새 문서 실행부터 적용됩니다. 이미 큐에 등록된 페이지 작업은 같은 문서 실행의 설정 스냅샷을 공유합니다. 처리 도중 저장한다고 한 문서의 앞·뒤 페이지에 서로 다른 파서 설정을 섞지 않습니다. 기존 청크에 새 파서 설정을 적용하려면 재처리하십시오.

Python API + Infinity 구성에서 데이터셋 임베딩 모델을 변경하면 기존 검색을 유지하며 별도의 새 색인을 생성합니다. 기존 작업이 끝나면 저장된 청크를 재임베딩하므로 PDF OCR을 다시 수행하지 않습니다. 수동 청크, 청크 ID, 내용, 이미지 참조와 메타데이터를 유지합니다. 새 색인의 검증이 끝난 뒤 모델과 색인 참조를 같은 DB 트랜잭션으로 전환합니다. 실패하면 기존 모델·색인을 유지하고 설정 화면에 실패 상태가 표시됩니다. 대상 모델을 다시 선택해 저장하면 재시도할 수 있습니다.

색인 복사 중에는 원본이 바뀌지 않도록 문서·청크 수정 및 재처리를 잠시 거부하며 검색은 계속 가능합니다. 설정 화면에서 전환을 취소할 수 있습니다. API/MCP에서는 소유자의 개인 키로 `DELETE /api/v1/datasets/<dataset-id>/embedding-transition`을 호출합니다. 팀원은 취소할 수 없습니다. 서비스 재시작 후에는 DB 체크포인트와 Redis 잠금을 확인해 이어서 처리합니다.

전환이 끝날 때까지 기존 임베딩 서버와 모델 프로파일을 유지하십시오. 사용 중인 모델 프로파일의 서버 주소·모델 실체를 덮어쓰는 대신 새 프로파일을 등록해 전환하십시오. 전환 중에는 새 색인만큼 디스크 여유가 추가로 필요합니다. 이전 색인은 진행 중인 기존 모델 요청을 위해 보존되며 데이터셋 삭제 시 함께 정리됩니다. 백업에는 MySQL과 Infinity를 함께 포함해야 합니다. 다른 문서 엔진 및 Go/Hybrid 실행 경로에서는 이 전환 기능을 지원하지 않으며 안전하지 않은 변경을 거부합니다.

## 운영 진단과 GPU 캐시

`pwsh LIG-Deployment/performance-report.ps1`은 RAG 컨테이너의 CPU·시스템 RAM·GPU VRAM과 자원 상한 설정을 읽기 전용으로 출력합니다. worker 수나 자원 상한을 자동으로 변경하지 않습니다. GPU DeepDoc을 사용한 작업기는 처리 중인 작업이 없는 유휴 상태에서 재기동해 GPU 모델 캐시를 반환합니다. CPU 작업기는 모델 캐시를 유지합니다. 이것은 GPU 작업기 수를 1로 강제하는 정책이 아니며, 동시에 실행 중인 GPU 작업의 최대 VRAM 수요까지 없애지는 않습니다.

내부 감독기는 최신 heartbeat가 없는 작업기와 응답하지 않는 API 프로세스를 개별적으로 재기동하고 네이티브 파서 자식 프로세스도 함께 종료합니다. API 자체 liveness와 DB·Redis·Infinity의 readiness는 구분하므로 의존 서비스 장애만으로 API를 반복 재시작하지 않습니다. Docker/WSL 엔진·디스크 자체의 장애는 이 프로세스 복구 범위 밖입니다.
