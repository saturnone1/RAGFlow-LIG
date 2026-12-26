# 내 PC OCR — 서버에서 작업을 가져오는 Compose 구성

`deepdoc-cpu`와 `paddleocr-vl` 중 사용할 폴더를 선택합니다. DeepDOC은 RAGFlow 1.0 Go 네이티브 CPU 실행기이며, VL은 GPU VLM과 CPU 전처리를 사용합니다. 서버용 웹·DB·임베딩 모델은 이 폴더에 없습니다.

PC의 IP·수신 포트·장치 인증서·장치 토큰·Keyring·CA 파일을 등록할 필요가 없습니다. 기본 입력은 **서버 주소와 본인 RAGFlow API 키 한 개**입니다. 회사용 예제는 HTTPS 주소를 사용하며 클라이언트는 인증서를 검증하지 않습니다. HTTP도 지원하지만 HTTPS를 끌 필요는 없습니다. 서버가 WSL Kubernetes여도 클라이언트에는 Kubernetes나 k3s가 필요 없습니다. Windows/Linux의 일반 Docker Compose v2에서 같은 파일을 사용합니다. 호스트·방화벽·WSL·인증서 저장소를 변경하는 스크립트는 포함하지 않습니다.

## 1. 이미지와 개인 설정

Docker와 Compose를 먼저 준비합니다. VL은 NVIDIA 드라이버와 Docker GPU 전달도 준비되어 있어야 합니다. 이 폴더에서 실행합니다.

```text
docker load --input images.tar.gz
```

1. 이 폴더에 `state` 폴더를 직접 만듭니다.
2. `client.example.json`을 `state/client.json`으로 복사합니다.
3. `server_url`을 최종 서버 HTTPS 주소로 변경합니다. 회사 기본 예: `https://ragflow.example.internal`. 필요하면 IP·포트나 HTTP 주소도 사용할 수 있습니다.
4. 본인 RAGFlow 계정에서 개인 API 키를 발급하고, 텍스트 편집기로 `state/api-key.txt`에 키 한 줄만 저장합니다. 관리자·팀 공용·타인 키를 넣지 않습니다. 명령줄·Compose·환경변수에 붙여넣지 마십시오.
CA·서버 인증서 파일은 준비하지 않습니다. 이전 설정에 `ca_file` 항목이 남아 있어도 무시하며 파일을 읽지 않습니다. HTTPS 주소를 사용해도 클라이언트는 CA 체인·호스트 이름·유효기간을 검증하지 않습니다. HTTP는 API 키와 PDF를 평문으로 전송하고, 검증하지 않는 HTTPS는 서버 위장을 막지 못합니다. 신뢰하는 폐쇄망 전용 구성입니다. 같은 호스트에서 HTTP→HTTPS로 한 번 전환하면서 경로·쿼리·메서드를 유지하는 리다이렉트는 허용합니다. 다른 호스트/경로로 이동하거나 HTTPS를 HTTP로 낮추는 전환은 차단합니다. POST가 GET으로 바뀌는 301/302 전환은 최종 HTTPS 주소를 직접 입력하십시오. 사용자 API 키와 문서 소유자 검사는 유지됩니다.

`.env.example`을 `.env`로 복사하고 `OCR_PROJECT_NAME`을 본인 전용 이름으로 변경할 수 있습니다. DeepDOC/VL의 기본 프로젝트 이름은 서로 달라 한 구성이 다른 실행기를 교체하지 않습니다. 두 폴더의 프로젝트 이름을 같게 바꾸지 마십시오. 같은 서버 계정·같은 엔진은 한 PC에서만 실행합니다. 다른 PC로 옮길 때는 기존 것을 먼저 중지하십시오. 새 인스턴스로 등록하면 이전 프로세스는 대체 사실을 감지하고 작업을 가져오지 않습니다.

`state/`는 개인 API 키가 있으므로 공유하지 않습니다. 기본 컨테이너 UID/GID는 `10001:10001`입니다. Linux에서는 이 UID가 폴더에 진입하고 파일을 읽을 수 있도록 소유권/권한을 준비하되 다른 사용자에게 키를 공개하지 마십시오. Windows는 본인 계정과 Docker가 파일을 읽도록 ACL을 설정합니다. `state`가 없으면 Compose가 빈 폴더를 대신 만들지 않고 실패합니다.

## 2. 실행과 DNS

서버 DNS가 해석되면 기본 Compose만 사용합니다.

```text
docker compose up -d
docker compose ps
docker compose logs --tail 100
```

DNS가 없다면 `server_url`에 서버 IP·포트를 직접 입력하거나 `.env`의 `RAGFLOW_SERVER_HOST`와 `RAGFLOW_SERVER_IP`를 실제 서버 이름/IP로 바꾸고 아래처럼 실행합니다. 이 매핑은 **OCR 컨테이너 내부에서만** 적용되며 호스트의 hosts 파일을 수정하지 않습니다.

```text
docker compose -f compose.yaml -f compose.hosts.yaml up -d
```

이후 stop/start/logs에도 같은 `-f` 조합을 사용합니다. 예시 IP `192.0.2.10`은 문서용이며 실제 접속 주소가 아닙니다.

DeepDOC은 컨테이너 하나, VL은 Go 실행기·GPU VLM·CPU 전처리의 세 컨테이너입니다. VL의 전처리/API에는 GPU를 노출하지 않습니다. `pull_policy: never`로 반입된 이미지와 모델만 사용합니다. 동시에 여러 구성을 실행한다면 CPU/RAM과 GPU VRAM을 직접 측정하여 판단하십시오.

RAGFlow UI에서 `내 PC · DeepDOC` 또는 `내 PC · PaddleOCR-VL`을 선택하고 저장합니다. 별도 장치 등록 명령은 없습니다. 로그의 `connected`는 계정 연결, `ready`는 로컬 OCR 준비 상태입니다. 계정 연결만으로 문서 인식까지 성공했다는 의미는 아닙니다.

## 3. 처리 설정

`state/client.json`을 바꾸면 OCR 실행기를 재시작합니다. 본인 PC의 처리 방식이며 서버 모델 설정이 아닙니다.

DeepDOC CPU의 초기 자원 설정은 회사 PC(i7-14700K, 시스템 RAM 64GB) 기준입니다. `compose.yaml`의 `ocr` 서비스는 `cpus: 12`, `mem_limit: 24g`로 CPU 12개 분량과 시스템 RAM 24GiB를 상한으로 사용합니다. CPU 지정은 물리 코어 고정이나 독점 할당이 아니라 실행 시간 quota입니다. `client.example.json`의 `cpu_cores`도 12로 맞춥니다. 기존 `state/client.json`은 자동으로 덮어쓰지 않으므로 해당 값을 직접 12로 바꿉니다. 동시 추론 1, 동시 페이지 2, DPI 144는 유지합니다. 이 설정은 GPU VRAM 12GB와 무관하며 서버와 PaddleOCR-VL에는 적용하지 않습니다.

24GiB는 예약 메모리가 아니라 컨테이너 전체 사용량의 상한입니다. 네이티브 메모리와 `/tmp`의 tmpfs도 포함되며, Windows/Docker/WSL의 실제 가용 RAM이 더 작으면 그 제약을 먼저 받습니다. 메모리 상한 초과는 OOM 종료를 일으킬 수 있으므로 기존 중지 원인이 해결됐다고 간주하지 않습니다. 대상 PC에서 종료 상태와 최대 메모리를 확인한 뒤 조정합니다. CPU 상한을 바꾸면 `cpu_cores`도 함께 맞춥니다. Compose 상한 변경은 `docker compose up -d --force-recreate ocr`로 적용하며, 이 명령은 기존 클라이언트의 작업 완료 또는 취소 후 실행합니다. 기존 DeepDOC GPU 변형은 추가하지 않습니다.

| 항목 | 의미 |
|---|---|
| `server_url` | RAGFlow HTTP/HTTPS 원점. IP·포트도 가능. `/v1` 같은 경로는 붙이지 않음 |
| `api_key_file` | 개인 API 키 파일. 상대 경로는 client.json 폴더 기준 |
| `engine` | 폴더에 맞게 `deepdoc` 또는 `paddleocr-vl` |
| `name` | 본인 PC의 표시 이름 |
| `dpi` | PDF 해상도. 기본 144는 선명도·전송량·연산량의 절충값. 작은 글자는 높여 비교 |
| `cpu_cores` | DeepDOC 추론 CPU 예산. 새 예제 기본 12, 0은 전체 코어 활용. 컨테이너 CPU 상한과 함께 조정 |
| `inference_concurrency` | DeepDOC 동시 추론 수. 기본 1. 늘리면 작업 메모리도 증가 |
| `page_concurrency` | DeepDOC 동시 페이지 수. 기본 2. 품질·메모리를 측정하여 조정 |
| `model_dir` | DeepDOC 이미지 내부 가중치 경로. 보통 변경하지 않음 |
| `paddle_url` | VL 폴더 내부 CPU 전처리 URL. 회사 OCR 공급자 URL과 다름 |

VL GPU 설정은 `.env`에서 변경합니다. `GPU_MEMORY_UTILIZATION=0.60`, `MAX_MODEL_LEN=16384`, `MAX_NUM_BATCHED_TOKENS=16384`, `MAX_NUM_SEQS=8`은 초기 추론 설정이며 PC RAM/CPU 상한이 아닙니다. 실제 GPU·다른 프로세스의 VRAM에 따라 기동 여부가 달라집니다. `No available memory for the cache blocks`가 나오면 GPU 점유와 컨텍스트·동시 수를 함께 확인합니다. 무작정 메모리 비율만 높이지 마십시오. 변경 후 `docker compose up -d --force-recreate`로 VL 서비스를 재생성합니다. 실제 GPU 추론 성능은 대상 PC에서 확인해야 합니다.

## 4. 중지·재시작·해제

```text
docker compose stop
docker compose start
```

가능하면 처리 완료/취소 후 중지합니다. 강제 종료로 유실된 lease는 서버가 회수하며 업로드 원본은 삭제되지 않습니다. 팀 문서도 **최초 업로더의 클라이언트**에 배정되므로 해당 PC가 켜져 있어야 합니다. 팀 공용 키로 모든 사용자의 OCR을 대신 처리하는 구조가 아닙니다.

개인 API 키를 취소하거나 계정을 비활성화/삭제하면 연결이 차단됩니다. 웹 로그아웃만으로 개인 API 키가 폐기되지는 않습니다. 키를 교체했다면 파일을 바꾸고 재시작합니다. OCR 설정 화면에서 장치를 해제하거나 다른 인스턴스로 교체한 뒤에는 기존 프로세스가 자동으로 등록을 되찾지 않습니다.

`restart_required` 로그가 나오면 실행기가 수동 재시작을 기다리는 상태입니다. Docker의 자동 재시작으로 등록을 되찾지 않도록 컨테이너는 계속 Up일 수 있지만 작업을 처리하지 않습니다. 설정/키 문제를 고친 뒤 `docker compose restart ocr`로 다시 연결합니다. 이때 별도 장치 키는 만들지 않습니다. 등록 해제만으로 VL의 별도 GPU 서비스 컨테이너까지 중지되지는 않으므로 GPU 메모리도 비우려면 전체 `docker compose stop`을 실행하십시오.

일시적인 404·503·네트워크 단절은 자동 재시도합니다. 장치 등록 해제/교체, 잘못된 API 키·권한, 프로토콜 불일치는 사용자가 확인하도록 수동 재시작 상태로 남깁니다. OCR 엔진이 중단되면 준비 상태를 내리고 작업을 대기열에 돌려보내며, 엔진 복구를 확인한 뒤 다시 처리합니다. 읽을 수 없는 PDF나 잘못된 결과는 문서 실패로 구분합니다. 표시 이름은 한글을 포함해 128글자까지 사용할 수 있습니다.

데이터 흐름: `PC → 서버 HTTP/HTTPS 작업 조회 → 본인 PDF 다운로드 → PC OCR → 결과 제출 → 서버 청킹·회사 임베딩·색인`. 서버에서 PC로의 역방향 연결이나 TCP 42320 방화벽 개방은 필요 없습니다.
