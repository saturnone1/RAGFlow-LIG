# 본인 PC 전용 OCR 클라이언트

회사 반입 시 호스트 제어 스크립트 없이 이미지와 Compose만 사용할 경우 [수동 반입본 안내](../LIG-Release/README.ko.md) 및 [클라이언트 수동 사용법](../LIG-Release/CLIENT.ko.md)을 따릅니다. 아래 설치 스크립트 방식은 기존 별도 운영 경로이며 새 수동 반입본에는 해당 스크립트를 넣지 않습니다.

원격 RAGFlow는 문서 저장·사용자/팀 권한·청킹·임베딩·검색을 담당합니다. 개인 PC의 Docker는 PDF의 OCR·레이아웃·표 분석을 담당합니다. 회사의 대화/임베딩 API는 그대로 사용하며 이 설치에는 임베딩/대화 모델을 포함하지 않습니다.

## 문서와 사용자 분리

회사 모드의 서버는 PDF 기본값이 `내 PC · DeepDOC`이며 서버 DeepDOC을 선택할 수 없습니다. 이 기본값 자체가 개인 PC에 OCR을 자동 설치하거나 장치를 등록하지는 않습니다. 아래 이미지 반입·설치·본인 계정 등록을 완료해야 문서를 처리할 수 있습니다. `서버 · 텍스트 추출 (OCR 없음)`은 텍스트 PDF에서 OCR 없이 본문만 읽는 별도 선택지입니다.

- 원격 서버의 문서 `created_by`, 즉 **업로더 계정**의 장치만 사용합니다. 팀 소유자나 현재 재처리 버튼을 누른 사람의 PC로 바꾸지 않습니다.
- 팀 데이터셋이라도 다른 팀원이 올린 문서는 해당 업로더의 장치가 필요합니다. 자신이 올린 문서를 팀에 공유하면 청킹 결과는 데이터셋의 팀 권한에 따라 공유됩니다.
- 사용자/엔진당 장치 하나를 등록합니다. 같은 공개 인증서의 장치는 다른 계정에 중복 등록할 수 없습니다. 엔진 전환 시 같은 PC의 이전 등록은 교체됩니다.
- PC가 꺼져 있으면 작업 로그에 대기가 표시됩니다. 다른 사용자의 PC/서버 OCR/외부 OCR로 우회하지 않습니다. 대기 중 취소할 수 있습니다.
- 연결이 끊겼다가 같은 OCR 프로세스로 복구되면 조회를 이어갑니다. OCR 컨테이너가 재시작되어 메모리의 작업이 사라졌다면 명확히 실패하고 문서 재처리가 필요합니다. 서버 재시작 시 진행 중인 OCR 결과의 정확한 이어쓰기를 보장하지 않습니다.

## 1. 사전 준비와 이미지 반입

Docker Desktop Linux 컨테이너 또는 Linux Docker Engine/Compose v2를 준비합니다. PaddleOCR-VL은 NVIDIA GPU와 정상적인 NVIDIA Container Toolkit/WSL GPU 전달이 필요합니다. 12 GiB라는 용량만으로 모든 GPU에서 기동/성능을 보장하지 않습니다. DeepDOC은 CPU 설치가 가능하고 GPU 설치는 선택입니다.

기본 UI 이미지 `lig/ragflow-ui:v0.27.2-4`가 있는 빌드 PC에서 이 폴더의 `Build.ps1`로 `lig/ocr-client:v0.27.2-2`를 만듭니다. UI 이미지 빌드 정의(LIG-UI/Dockerfile)와 GPU 이미지(`lig/ragflow-ui-gpu`, `Build.ps1 -DeepDocGPU`) 빌드는 삭제됐으므로 태그 `archive/ragflow-v0.27.2-9a3c29a`에서 복구합니다. PaddleOCR-VL은 기존 LIG 배포의 모델 이미지 준비 기능으로 아래 이미지들을 미리 확보합니다.

| 선택 | 반입할 이미지 |
|---|---|
| DeepDOC CPU | `lig/ocr-client:v0.27.2-2` |
| DeepDOC GPU | `lig/ocr-client-gpu:v0.27.2-2` |
| PaddleOCR-VL | CPU 클라이언트 이미지 + `lig/paddleocr-vl-vlm:1.6-2` + `lig/paddleocr-vl-pipeline-cpu:1.6-1` |

이미지는 `docker save --output ocr-images.tar <해당 이미지들>`로 저장하고 폐쇄망 PC에서 `docker load --input ocr-images.tar`로 반입합니다. 이 폴더의 공개 파일도 복사합니다. **다른 PC의 `state/`, `.env`, 인증서 개인키, 장치 토큰은 복사하지 마십시오.** 이미지에 모델과 필수 의존성이 미리 포함되어 있어야 하며 클라이언트는 Hugging Face 오프라인 모드로 실행합니다. 원격 서버 기본 번들에는 이 모델 이미지를 섞지 않습니다.

원본 저장소가 있는 빌드 PC에서는 `Export.ps1 -Engine paddleocr-vl -Destination D:\OCR-Client` 또는 `Export.ps1 -Engine deepdoc -Destination D:\OCR-Client`로 해당 엔진 이미지와 공개 설치 도구만 묶을 수 있습니다. DeepDOC GPU는 `-DeepDocGPU`를 추가합니다. 출력 폴더는 비어 있어야 합니다. 이미지는 비압축 tar 임시 파일 없이 `ocr-images.tar.gz`로 직접 압축합니다. 반입 후 `Import.ps1`이 이미지 아카이브의 SHA-256을 확인하고 가져옵니다. Docker는 압축된 아카이브를 직접 읽습니다. 이 과정은 운영 서버 기본 번들과 분리되어 있으며 개인 `state/`는 포함하지 않습니다.

## 2. 원격 개인 서버의 인증서 신뢰

사내 CA가 필수는 아닙니다. 원격 PC에서 `LIG-Deployment/New-ServerCertificate.ps1`로 `ragflow.mits3.internal`용 인증서를 만들거나 운영자가 보유한 SAN 일치 인증서를 사용합니다. 서버에 `Configure-Company.ps1 -CertificateFile <tls.crt> -PrivateKeyFile <tls.key>`로 적용합니다. 개인키는 서버에만 보관합니다.

클라이언트에 **공개 인증서 `tls.crt`와 별도로 확인한 인증서 DER SHA-256**만 전달합니다.

```powershell
.\Client-Access\Install-RagflowCertificate.ps1 -CertificateFile .\server-public.crt -ExpectedSha256 '<서버에서 확인한 SHA-256>'
# hosts 수정만 관리자 권한이 필요합니다.
.\Client-Access\Set-RagflowHosts.ps1 -ServerIP 192.168.0.11
```

인증서는 현재 Windows 사용자의 Root 저장소에 설치됩니다. 회사 관리 서버가 아닌 개인 원격 서버도 동일합니다. 인증서 검증을 끄는 옵션은 없습니다. 기존 기관 CA를 쓴다면 루트 인증서의 SHA-256으로 루트를 신뢰 등록하고 서버에는 전체 체인을 설정하십시오. SAN에 없는 IP로 접속하면 실패하는 것이 정상입니다.

## 3. 본인 PC 설치

PC에 고정 LAN IP/DHCP 예약을 설정합니다. 원격 서버에서 이 IP의 TCP 42320에 연결할 수 있어야 합니다. 브라우저의 localhost를 사용하지 않습니다.

```powershell
# 둘 중 하나만 선택합니다. ServerIP 지정 시 방화벽 설정 때문에 관리자 권한이 필요합니다.
.\Install.ps1 -Engine paddleocr-vl -ClientIP 192.168.0.25 -ServerIP 192.168.0.11
.\Install.ps1 -Engine deepdoc -ClientIP 192.168.0.25 -ServerIP 192.168.0.11
# DeepDOC CUDA 이미지도 반입한 경우
.\Install.ps1 -Engine deepdoc -DeepDocGPU -ClientIP 192.168.0.25 -ServerIP 192.168.0.11
```

최초에 이 PC 전용 IP SAN 인증서/개인키/무작위 토큰을 `state/`에 생성합니다. Windows ACL은 본인과 SYSTEM만 허용합니다. 다른 서비스/볼륨은 삭제하지 않습니다. 모델이 준비되기까지 시간이 걸립니다. `docker compose --profile paddleocr-vl logs --tail 100`으로 확인합니다. 기존 서버 OCR용 gateway 이미지는 필요하지 않습니다. Linux에서는 같은 Compose 파일을 사용하고 `docker run --rm --mount type=bind,source=<state 절대경로>,target=/state --entrypoint /ragflow/.venv/bin/python lig/ocr-client:v0.27.2-2 /opt/lig-ocr-client/certificates.py --host <PC IP>`로 인증서를 생성한 뒤 `.env`에 `OCR_ENGINE`을 지정합니다. PowerShell 7을 설치하면 동일 설치 스크립트도 사용할 수 있으나 Windows 방화벽/인증서 저장소 스크립트는 Windows 전용입니다.

## 4. 본인 계정에 등록하고 UI 선택

```powershell
.\Register.ps1 -ClientIP 192.168.0.25 -ServerUrl https://ragflow.mits3.internal
```

**본인 RAGFlow 계정의 API 키**를 숨김 입력합니다. 팀장/관리자/공용 키를 사용하지 마십시오. 서버가 HTTPS 인증서·토큰·실제 엔진과 준비 상태를 확인한 뒤 등록합니다. 공개 인증서와 장치 토큰은 서버 DB에서 암호화 보관되고 API·worker 컨테이너 전체에 공유됩니다. 공개 조회 API는 주소/토큰/개인키를 반환하지 않습니다.

데이터셋 설정의 PDF 파서에서 `내 PC · PaddleOCR-VL` 또는 `내 PC · DeepDOC`을 선택하고 저장합니다. 장치 등록 여부와 `연결 확인` 버튼이 표시됩니다. PDF 처리 후 청킹·회사 임베딩·색인은 원격 서버에서 계속 실행됩니다. 청크 좌표·표·이미지를 유지하기 위해 분석 페이지 이미지도 서버로 반환하므로 LAN 전송량은 텍스트만 반환하는 OCR보다 큽니다.

## 운영·갱신·해제

- 서버 `.env.operator`의 `LIG_CLIENT_OCR_ONLY=true`는 PDF의 서버 로컬 OCR 사용을 차단합니다. 개인 OCR 또는 `Plain Text`를 명시적으로 선택하십시오. 일반 Docker 배포는 이 정책을 자동 강제하지 않습니다.
- 개인 OCR은 문서 업로더가 확인되는 데이터셋 문서 처리 경로에서 지원합니다. 에이전트의 일회성 첨부/파서 노드에는 개인 OCR 선택지를 표시하지 않습니다. 회사 전용 정책에서는 이 경로의 서버 DeepDOC 모델 적재도 차단하므로, 먼저 데이터셋에서 처리한 뒤 에이전트/MCP가 해당 지식을 검색하도록 구성하십시오.
- `LIG_CLIENT_OCR_NETWORKS`를 실제 클라이언트 대역으로 줄이는 것을 권장합니다. 기본은 RFC1918 3개 대역입니다. 등록 주소는 HTTPS·IP 리터럴·42320 포트만 허용하며 DNS 재바인딩/프록시/리다이렉트를 사용하지 않습니다.
- Kubernetes에서도 같은 DB의 장치 설정과 공개 인증서를 사용합니다. Pod→개인 PC TCP 42320 라우팅과 방화벽의 **실제 송신 IP(SNAT 포함)**를 허용해야 합니다. 서버가 보는 PC와 연결되는 네트워크가 다르면 연결되지 않습니다.
- `OCR_WORKERS`는 클라이언트 `.env`에서 조정합니다. CPU/RAM 상한은 설정하지 않습니다. 동시 수를 늘리면 모델이 여러 개 적재되어 GPU OOM이 발생할 수 있으므로 측정 후 조정합니다.
- 오프라인 PC를 기다리는 작업도 서버 작업 실행기 슬롯을 사용합니다. 실행기가 모두 대기하면 다른 문서의 큐 처리도 늦어집니다. 장시간 자리를 비울 때는 해당 작업을 취소하거나 개인 OCR PC를 계속 실행하십시오.
- PaddleOCR-VL의 VLM만 GPU를 사용합니다. CPU 전처리 컨테이너에는 GPU를 노출하지 않습니다. DeepDOC GPU와 VL은 설치 스크립트로 동시에 시작하지 않습니다.
- IP 변경/인증서 만료(기본 1년)/토큰 유출 시 OCR을 종료하고 기존 `state/`를 본인만 접근 가능한 별도 위치에 보관한 뒤 새 `state/`로 재설치·재등록합니다. 등록은 기존 개인 장치를 대체합니다. 기존 개인키를 타인에게 주지 마십시오.
- `Stop.ps1`은 개인 OCR만 종료합니다. 등록 해제는 본인 인증으로 `DELETE /v1/client_ocr/devices/deepdoc` 또는 `/paddleocr-vl`을 호출합니다. 실행 중 서버는 등록 변경을 확인하면 처리를 중단합니다.
- 다시 시작할 때는 `Start.ps1`을 사용하십시오. 설치 시 저장한 GPU 선택과 VL 프로필을 유지하고 인증서·개인키·SAN·토큰을 검사합니다. 수동 `docker compose up`은 GPU override를 누락할 수 있습니다.
- 설치 폴더와 사용자 식별자로 개인 Compose 프로젝트 이름을 만들고 `.env`의 `OCR_PROJECT_NAME`에 보관합니다. 다른 사용자/다른 폴더의 OCR 컨테이너를 임의 종료하지 않습니다. 같은 PC에서 42320을 다른 설치가 점유했다면 기존 설치를 확인해야 하며 강제로 빼앗지 않습니다. `.env`가 없는 상태에서 `Stop.ps1`은 종료 대상을 추측하지 않습니다.
- `state/`에 인증서·개인키·토큰 일부만 남았거나 키/SAN/유효기간이 맞지 않으면 설치를 중단하고 기존 실행 컨테이너를 종료하지 않습니다. 해당 PC의 IPv4 고정 주소를 사용하십시오.
- 원격 서버를 신뢰 해제하려면 `Install-RagflowCertificate.ps1 ... -Remove`, hosts 해제는 `Set-RagflowHosts.ps1 -Remove`를 사용합니다.
- 장치 등록 암호화는 Redis 로그인 키가 아니라 서버의 영구 `LIG_DOCUMENT_PASSWORD_KEY` 키링에서 용도를 분리해 파생한 키를 사용합니다. 서버 `.env.secret`/Kubernetes Secret을 DB 백업과 함께 보존하십시오. 키 교체 시 이전 키를 키링에 보존해야 기존 장치 등록도 읽을 수 있습니다.
- 이 구성은 HTTP OCR API이지 임의 셸 실행 서비스가 아닙니다. 설치/런타임에 bash, `sh -c`, 원격 명령문을 사용하지 않습니다.

인수 시험: 본인 문서 성공 → 다른 계정 장치 미노출/미사용 → 본인 PC 종료 시 대기/취소 → 재시작 시 명확한 재처리 안내 → 팀 문서별 업로더 장치 사용 → 잘못된 인증서 거부 → 한글·표·스캔 PDF 품질을 확인하십시오. 실제 사내 PDF와 NVIDIA GPU에서의 품질·VRAM 검증은 대상 PC에서 별도로 필요합니다.
