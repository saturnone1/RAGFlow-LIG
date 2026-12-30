# 회사 폐쇄망 배포 · 원격 모델 전용

이 배포본은 RAGFlow UI/API/worker, MySQL, Infinity, MinIO, Valkey 및 MCP를 실행합니다. 회사 LLM·임베딩은 원격 API로 연결하고 OCR은 문서 업로더 본인 PC의 Docker에서 실행합니다. 선택형 Qwen·PaddleOCR·VL 이미지나 가중치를 서버 기본 번들에 넣지 않습니다. 공식 기반 이미지에 포함된 파서 자산은 남아 있지만 회사 프로필은 서버 PDF OCR 실행을 차단합니다. 개인 OCR 설치는 `LIG-OCR-Client/README.ko.md`를 따르십시오.

## 1. 서버 설치

인터넷 가능한 빌드 PC에서는 `LIG-Deployment/airgap-export.ps1 -Company -Destination <비어 있는 출력 폴더>`로 회사용 서버 번들을 생성합니다. 이 모드는 반입 파일의 Docker·Kubernetes 기본값을 개인 OCR/회사 원격 모델 전용으로 지정하며 개발 PC의 실행 설정은 변경하지 않습니다. TLS 인증서와 실제 서버 IP는 설치 시 아래 절차로 지정합니다. 기존 개인 OCR 추가 패키지를 다시 반입할 필요는 없습니다.

Docker Desktop의 Linux containers 및 WSL 서비스를 먼저 확인합니다. 회사 관리 서버가 아니어도 됩니다. `ragflow.example.internal`을 SAN에 포함한 개인 원격 PC 인증서도 지원합니다. `New-ServerCertificate.ps1`로 자체 서명 인증서를 만들거나 기존 인증서를 사용합니다. PEM 인증서와 암호화되지 않은 PEM 개인키가 필요합니다. 개인키는 서버에만 보관하며 공개 인증서의 SHA-256을 별도로 확인한 뒤 클라이언트에서 신뢰 등록합니다.

처음 압축을 푼 폴더에서 PowerShell로 실행합니다. bash는 사용하지 않습니다.

```powershell
.\LIG-Deployment\Configure-Company.ps1 -CertificateFile D:\certs\fullchain.pem -PrivateKeyFile D:\certs\privkey.pem
.\install.ps1
```

운영 설정은 `LIG-Deployment/.env.operator`, 인증서는 `LIG-Deployment/tls/`에 저장됩니다. 기존 `.env.lig`와 배포 manifest를 직접 고칠 필요가 없습니다. HTTPS는 호스트 443을 사용합니다. 방화벽에서 필요한 사용자 네트워크에 TCP 443을 허용하고 다른 서비스와 포트가 겹치지 않는지 확인하십시오. 인증서 키 일치·SAN·유효기간을 확인한 뒤 nginx를 시작합니다. CA 체인 신뢰는 클라이언트에서도 필요합니다.

인증서를 아직 준비하지 못했다면 임시 HTTP 설정만 할 수 있습니다. 이것을 HTTPS 완료로 간주하지 마십시오.

```powershell
.\LIG-Deployment\Configure-Company.ps1 -HttpOnly
.\install.ps1
```

기존 설치에는 먼저 `backup.ps1`로 일관된 백업을 만드십시오. 새 번들을 별도 폴더에 준비하고 기존 `.env.secret`·`.env.operator`·TLS 인증서를 안전하게 승계합니다. 같은 Compose 프로젝트명과 기존 데이터 볼륨을 유지하십시오. 데이터 볼륨을 삭제하거나 `down -v`를 실행하지 않습니다. 새 이미지 반입 후 `start.ps1`로 적용합니다. 실패하면 이전 이미지 태그·설정으로 복구하되 DB migration이 포함된 버전 간 복구는 백업 복원 절차를 따릅니다.

재실행 시 `.env.operator`를 자동으로 덮어쓰지 않습니다. 운영자가 해당 파일을 수정한 뒤 `start.ps1`로 컨테이너를 재생성하면 API와 worker에 동일한 환경 설정이 적용됩니다. UI 모델/데이터셋 저장은 공유 DB에서 다음 요청·작업에 적용되며, 실행 중 문서는 큐 등록 당시 설정을 유지합니다.

## 2. 클라이언트 접속 이름 등록

각 Windows 클라이언트에서 관리자 PowerShell을 열고 실행합니다. 아래 IP는 예시이며 실제 RAGFlow 서버 IP로 바꾸십시오. 모델 gateway IP를 RAGFlow 서버 IP로 사용하면 안 됩니다.

```powershell
.\Client-Access\Set-RagflowHosts.ps1 -ServerIP 192.0.2.10 -WhatIf
.\Client-Access\Set-RagflowHosts.ps1 -ServerIP 192.0.2.10
```

이 스크립트는 클라이언트의 hosts에 정적 이름 매핑을 기록합니다. DNS 서버 자체를 생성하는 것은 아닙니다. 백업을 남기며 충돌하는 기존 항목은 자동 덮어쓰지 않습니다. 제거는 `-Remove`입니다. 도메인 DNS에 이미 등록했다면 hosts 수정은 필요 없습니다.

브라우저 주소는 **https://ragflow.example.internal** 입니다. `Client-Access/Install-RagflowCertificate.ps1 -CertificateFile <서버 공개 인증서> -ExpectedSha256 <서버에서 확인한 SHA-256>`로 신뢰 등록합니다. 기관 CA라면 해당 루트를 등록합니다. hosts 등록만으로 인증서 신뢰가 생기지 않습니다. 기본 공식 MCP의 HTTPS 경로는 `/mcp`입니다. LIG 관리 MCP는 기존 42306 `/mcp` 경로를 유지하며 별도 공개 시 인증·TLS 프록시를 구성하십시오.

RAGFlow 컨테이너에서 모델 gateway 이름도 해석되어야 합니다. 클라이언트 hosts는 Docker 내부로 전파되지 않습니다. 회사 DNS가 Docker에서 동작하지 않으면 운영 서버의 Docker DNS 또는 명시적인 Compose `extra_hosts`를 구성하고 API·worker 양쪽에서 확인하십시오. gateway IP를 소스에 하드코딩하지 않습니다.

## 3. 사용자·팀과 회사 모델 등록

웹 회원가입은 일반 사용자·개인 팀을 만드는 절차입니다. 첫 가입자가 시스템 관리자가 된다고 가정하지 마십시오. 팀 소유자가 이미 가입한 사용자를 멤버로 추가할 수 있으며 외부 이메일 발송은 필요하지 않습니다. 시스템 관리자 초기화는 별도 운영 절차입니다. 기존 계정의 관리자 승격을 자동으로 수행하지 않습니다.

모델 등록은 해당 팀 소유자의 개인 API 키로 수행합니다. 공유 gateway 키·임베딩 키·개인 RAGFlow API 키를 혼용하지 마십시오.

```powershell
.\LIG-Deployment\Register-CompanyModels.ps1 -BaseUrl https://ragflow.example.internal -SetDefaults
```

세 종류 키를 숨김 입력으로 받으며 스크립트나 이미지에 저장하지 않습니다. 키는 RAGFlow 모델 인스턴스에 저장되므로 DB 백업은 비밀 데이터로 관리하십시오. 기존 동명 인스턴스는 보존합니다. 연결 오류가 나면 UI에서 저장값을 검토하며 임의 모델로 fallback하지 않습니다. 사내 endpoint가 HTTP인 경우 gateway까지의 트래픽은 TLS가 아니므로 신뢰된 사내 네트워크에서 사용하십시오.

`company-models.json`이 주소·정확한 served ID·용도·문맥 상한의 기준입니다. Gemma 3개, 코드용 Qwen 3개, 사내 Qwen3-Embedding-8B를 등록합니다. 회사 일반 OCR과 VL은 모두 기본 비활성입니다. 기존에 등록한 회사 OCR 인스턴스는 자동 삭제하지 않습니다. 개인 OCR은 회사 모델 프로필이 아닌 사용자 전용 장치 등록 API를 사용합니다.

일반 RAG 기본값은 Gemma think_off, 임베딩은 사내 경로형 ID·4096차원입니다. 코드용 Qwen은 앱에서 명시적으로 선택합니다. 사내 8B 질의에만 Instruct/Query 접두어를 한 번 추가하며 문서 청크에는 붙이지 않습니다. 서버가 자체적으로 같은 접두어를 넣는 경우 먼저 정책을 맞추십시오. 기존 벡터와 다른 모델을 섞지 않습니다. 임베딩 모델 변경 시 기존 검색을 유지하며 새 색인을 만든 뒤 전환합니다.

서버가 질의 instruction을 이미 적용한다면 `.env.operator`에 `LIG_QWEN_QUERY_INSTRUCTION=`를 추가해 클라이언트 접두어를 끄고 `start.ps1`로 API·worker에 함께 적용하십시오. 값을 지정하면 그 문장이 기본 과제 설명을 대신해 `Instruct: <값>` 줄과 `Query:<질의>` 줄로 전송됩니다. 변수를 아예 두지 않으면 모델 카드의 기본 지시문을 사용합니다. 이 설정은 모델 이름에 `Qwen3-Embedding`이 들어간 임베딩의 질의에만 적용되며, 값을 바꿔도 문서를 다시 색인할 필요는 없습니다. Kubernetes에서는 `config.extraEnv`에 같은 변수를 넣습니다. 서버 내부 정책은 이 PC에서 확인하지 못했으므로 중복 적용 여부는 회사 인수 시험에서 확인해야 합니다.

## 4. OCR와 성능

회사 프로필(`LIG_CLIENT_OCR_ONLY=true`)의 기본 PDF 파서는 **내 PC · DeepDOC**입니다. UI는 서버 운영 정책을 조회해 서버 DeepDOC 및 사용할 수 없는 서버 OCR 선택지를 표시하지 않습니다. 개인 PC OCR 두 종류와 **서버 · 텍스트 추출 (OCR 없음)**을 구분해 표시합니다. OCR 정책 조회가 실패하면 서버 OCR 선택지를 임의로 제공하지 않습니다.

신규 데이터셋과 문서 설정의 기본값은 API에서도 개인 DeepDOC으로 저장합니다. 기존 `DeepDOC` 설정은 회사 모드에서 열거나 저장할 때 개인 DeepDOC으로 바뀌며, 기존 설정으로 큐에 남은 PDF도 처리 시 업로더 본인의 개인 DeepDOC 경로를 사용합니다. 기존 색인·청크는 삭제하거나 자동 재처리하지 않습니다. 기존 설정 화면이 변경됨 상태라면 저장하여 DB에도 새 선택값을 기록하십시오. `내 PC · PaddleOCR-VL`과 텍스트 추출을 명시적으로 선택한 설정은 유지합니다.

개인 PC OCR은 문서 업로더의 계정에 등록한 PC로 선택 페이지 범위만 HTTPS 전송합니다. OCR·레이아웃·표 분석은 클라이언트에서 실행하고 결과를 서버로 받아 청킹·회사 임베딩·색인을 수행합니다. 다른 사용자의 PC나 서버 로컬 OCR로 우회하지 않습니다. 업로더를 확인할 수 없는 에이전트 임시 첨부 화면에서는 개인 OCR을 제공하지 않고 OCR 없는 텍스트 추출만 선택할 수 있습니다. 스캔 PDF는 데이터셋에서 개인 OCR로 처리한 후 검색하십시오.

### 서버 DeepDOC 제거 범위

서버 OCR 실행 및 UI 선택은 차단하지만 `deepdoc/` 전체를 삭제하지는 않습니다. DOCX·텍스트·표 파서, PDF 텍스트 추출 및 개인 OCR 결과의 좌표·이미지 처리도 이 패키지를 참조합니다. 이 코드를 삭제하면 OCR과 무관한 기능까지 손상됩니다. OCR 모델 가중치만 분리한 회사 전용 경량 이미지는 별도 작업이 필요합니다. 개인 OCR 클라이언트도 현재 서버 UI 이미지를 기반으로 하므로 공통 기반에서 모델을 삭제해서는 안 됩니다. 또한 기존 Docker 레이어의 모델 파일을 후속 레이어에서 삭제하는 것만으로는 반입 이미지 용량이 줄지 않습니다.

초기 구성은 worker 3, task/chunk-builder 각 1, 작업당 이미지 2, PDF 범위 40쪽, DPI 144, 임베딩 batch 8·병렬도 4입니다. 이 값은 측정 시작점이며 최적값 보장은 아닙니다. CPU/RAM 상한을 새로 걸지 않습니다. 이미지 2개는 실행기 3개 기준 최대 약 6개이며 별도 어댑터 상한은 없습니다. 서버가 느리면 병렬 증가가 처리량을 높이는지 실제 측정합니다.

본인 PC가 오프라인이면 대기 로그를 남기고 취소를 확인합니다. 인증서/엔진 불일치는 오류로 표시하며 검증을 끄지 않습니다. OCR 컨테이너 재시작으로 진행 중 작업이 사라졌다면 문서 재처리가 필요합니다. 취소 신호를 무시하는 네이티브 연산은 이미 시작된 구간까지 실행될 수 있지만 결과는 폐기됩니다.

텍스트 선택 가능한 PDF는 Plain Text를 명시적으로 선택하면 OCR 왕복을 피할 수 있습니다. 스캔 문서는 본인 PC OCR로 처리하십시오. 클라이언트 동시 작업 수는 `OCR_WORKERS`로 조정합니다. 서버/클라이언트 CPU·RAM 자원 상한은 추가하지 않습니다. 자동 질문/키워드 생성은 청크마다 LLM 비용을 추가합니다.

모델 목록은 등록된 DB 설정만 조회하며 원격 OCR health/등록 검증을 기다리지 않습니다. UI 캐시는 사용자 범위로 분리하고 저장 시 무효화합니다. 서비스 상태는 `status.ps1`, 자원 사용량은 `performance-report.ps1`, 상세 로그는 `logs.ps1`로 확인합니다. 내부 선택형 OCR을 추가했다면 명시적 프로필 동기화가 필요하며 회사 프로필에서는 자동 등록하지 않습니다.

## 5. Kubernetes

기존 Chart와 `values-company.yaml`을 함께 사용합니다. Ingress controller와 `ragflow-company-tls` TLS Secret을 운영 환경에서 준비하십시오. Ingress의 실제 외부 IP를 클라이언트 hosts에 등록합니다. 모델·OCR Pod는 기본 비활성입니다. Secret·인증서·영구 볼륨은 번들에 포함하지 않습니다. Docker와 Kubernetes를 동시에 같은 DB·Infinity 데이터 디렉터리에 직접 연결하지 마십시오.

## 6. 검증 범위

로컬 모의 API·한글 합성 PDF·지연·빈 응답·좌표 오류·인증 전달·설정 우선순위·HTTPS 인증서·권한 및 재시작을 검사합니다. 실제 사내 endpoint 접근과 VL 품질은 폐쇄망 인수 시험으로 남습니다. 짧은 Gemma 및 임베딩 성공 기록만으로 긴 문서·동시 사용자 성능을 보장하지 않습니다.
