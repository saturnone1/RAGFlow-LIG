# 서버 — RAGFlow 1.0.0 / 기존 k3s에 수동 배포

웹·Go API·admin·worker·LIG MCP와 MySQL/Kvrocks/NATS/MinIO/Infinity입니다. 서버 OCR·대화·임베딩 모델은 포함하지 않습니다. 최초 PDF 기본값은 내 PC · DeepDOC이며 서버 OCR로 자동 우회하지 않습니다.

## 기존 데이터가 있는 경우 먼저 중지

아래는 **새 namespace/PVC에 설치하는 절차**입니다. 기존 0.27.2 환경에 바로 적용하지 마십시오. MySQL·MinIO·Infinity를 일관되게 백업하고 원래 암호화 키·세션 키를 보관한 뒤 별도 복원본에서 마이그레이션을 확인해야 합니다. NATS/Kvrocks는 새 구성입니다. 운영 데이터 이전 자동화는 포함하지 않습니다. 기존 namespace 이름이 겹치면 YAML 전체의 namespace와 DNS/Service 이름을 일관되게 변경하십시오.

새 설치는 문서용 암호화 키·Keyring을 별도로 생성하지 않습니다. 서버가 공통 키를 Kvrocks에 한 번 생성·영구 저장하고 API/admin/worker가 공유합니다. **Kvrocks는 이 키의 보관소이므로 임의 초기화하거나 캐시 정리 대상으로 취급하지 마십시오.** MySQL의 암호화된 PDF 비밀번호와 함께 Kvrocks도 백업/복원해야 합니다. 키를 유실하면 저장된 비밀번호를 읽을 수 없습니다. 기존 배포에서 `DOCUMENT_PASSWORD_KEY`(또는 이전 `LIG_DOCUMENT_PASSWORD_KEY`), `RAGFLOW_SECRET_KEY`, 이전 키 목록 또는 `LIG_PDF_PASSWORD_KEY`를 사용했다면 원래 Secret 값을 보존하여 전달하십시오. `--migrate` 실행 시 기존 `lig_document_secret` 테이블 기록은 공통 `document_secret` 테이블로 자동 복사됩니다. 새 키 자동 생성이 기존 키를 복원해 주지는 않습니다.

## 1. 이미지와 사전 조건

기존 WSL/k3s가 실행 중이어야 합니다. 설치·재시작 스크립트는 없습니다. 모든 이미지가 linux/amd64이며 Infinity x64-v3 명령어 지원도 확인하십시오. 기존 StorageClass local-path를 확인하고 다르면 YAML을 수정합니다. PVC 요청은 합계 270Gi입니다. 디스크 요청이지 RAM 제한이 아닙니다.

```text
sudo k3s ctr images import /실제경로/server/images.tar.gz
sudo k3s ctr images list
kubectl get storageclass
```

모든 노드에 반입하거나 기존 레지스트리를 사용합니다. YAML imagePullPolicy는 Never이므로 레지스트리 사용 시 직접 IfNotPresent와 이미지 경로를 조정하십시오. Docker load만으로 k3s containerd에 반입되지는 않습니다.

CPU/RAM 상한, 호스트 포트 예약, WSL 설정은 지정하지 않습니다. 서비스는 ClusterIP입니다. 기본 API/admin/worker는 각 1 Pod이며 작업 동시 수와 page_concurrency는 service_conf.yaml에서 조절합니다. 모델은 없지만 서버의 청킹·색인은 자원을 사용합니다.

## 2. Secret을 별도 안전한 위치에 준비

secrets.example.yaml을 안전한 경로로 복사하고 REPLACE_로 시작하는 모든 값을 바꾸십시오. 실제 Secret은 반입본에 없습니다.

- MYSQL_ROOT_PASSWORD와 service_conf.yaml의 mysql.password는 같아야 합니다.
- MINIO_ROOT_USER/PASSWORD와 minio.user/password는 같아야 합니다.
- kvrocks.conf의 requirepass와 kvrocks.password는 같아야 합니다. 공백 없는 긴 비밀번호를 사용하십시오.
- 새 설치에서는 DOCUMENT_PASSWORD_KEY(이전 LIG_DOCUMENT_PASSWORD_KEY 호환)와 RAGFLOW_SECRET_KEY를 직접 만들거나 입력하지 않습니다. 공통 키가 Kvrocks에 자동 생성되며 API/admin/worker가 공유합니다.
- 기존 데이터 이전 시에만 원래 문서 암호화 키·공통 키를 같은 이름으로 보존합니다. 새 키로 교체하지 마십시오.
- Secret 안 service_conf.yaml은 API/admin/worker/마이그레이션이 공유하는 유일한 서버 설정 파일입니다.

```text
kubectl create namespace lig-ragflow
kubectl apply -f /안전한경로/실제-secrets.yaml
kubectl apply -f infrastructure.yaml
kubectl get pods,pvc -n lig-ragflow
```

namespace가 이미 있으면 생성하지 않습니다. MySQL, Kvrocks, NATS, MinIO, Infinity가 준비될 때까지 확인합니다. MySQL은 PVC의 초기 데이터베이스 이름 rag_flow를 생성합니다. 기존 PVC에 비밀번호 환경변수를 바꾸는 것만으로 DB 계정 비밀번호가 변경되지는 않습니다.

NATS는 전용 내부 큐입니다. NetworkPolicy가 저장소/admin Pod의 인바운드를 같은 namespace의 RAGFlow Pod로 제한합니다. 클러스터 CNI의 NetworkPolicy 지원을 확인하십시오. DB/캐시/큐/관리 포트를 NodePort나 Ingress로 공개하지 마십시오.

## 3. 명시적 DB 마이그레이션과 앱 실행

```text
kubectl apply -f migrate.yaml
kubectl wait -n lig-ragflow --for=condition=complete job/lig-ragflow-migrate-v1 --timeout=900s
kubectl logs -n lig-ragflow job/lig-ragflow-migrate-v1
kubectl apply -k .
kubectl get pods,pvc,svc -n lig-ragflow
```

마이그레이션이 실패하면 앱 배포로 넘어가지 마십시오. Job에는 API/worker와 동일한 이미지·Secret·키를 사용합니다. kubectl delete namespace, PVC 삭제, delete -f ragflow.yaml은 업데이트 방법이 아닙니다.

설정 Secret의 파일은 subPath 마운트이므로 서버 설정 파일 자체를 바꿨을 때는 API/admin/worker와 Kvrocks의 해당 Pod를 운영자가 갱신해야 합니다. 반면 UI의 모델/데이터셋/사용자 설정은 공유 DB를 통해 전달되며 컨테이너 재기동으로 반영하는 구조가 아닙니다. 실행 중 문서의 처리 단계는 임의로 소급 변경하지 않습니다.

## 4. 외부 주소 — 인증서 없는 HTTP 기본값

기본 YAML만으로 외부 접속은 열리지 않습니다. 기존 Ingress Controller와 네트워크/방화벽에서 HTTP 80 접근을 준비하십시오. 인증서·CA·TLS Secret 생성은 필요 없습니다.

- 웹: http://ragflow.example.internal
- 자체 MCP: http://ragflow-mcp.example.internal/mcp
- 공식 MCP: 웹 도메인의 /api/v1/mcp
- DNS 또는 각 클라이언트의 hosts에서 두 도메인을 실제 원격 Windows 서버 IP/Ingress 주소로 매핑합니다. localhost/Pod IP를 다른 PC의 주소로 사용하지 않습니다.

두 Ingress는 `spec.ingressClassName: nginx`를 명시합니다. k3s에 Traefik이 같이 있어도 기본 Ingress class에 맡기지 않습니다. NGINX Controller가 설치되어 있고 class 이름이 `nginx`인지 확인하십시오. 다른 이름이면 이 파일의 class만 실제 이름에 맞춥니다. Traefik/NGINX Controller를 설치·삭제하거나 전역 기본 class를 변경하지 않습니다. HTTP→HTTPS 강제 전환은 두 redirect annotation을 false로 설정했습니다.

```text
kubectl apply -f access/ingress.yaml
```

### 회사 운영 환경: 기존 NGINX edge와 HTTPS 유지

인수인계된 회사 환경은 이미 HTTPS가 정상인 별도 NGINX edge를 사용합니다. 이 환경에서는 위 HTTP 파일 대신 **`access/ingress-company.yaml` 하나만** 적용합니다. 두 파일을 동시에 적용하거나 `access/` 디렉터리 전체를 일괄 적용하지 마십시오.

회사 파일은 `lig-ragflow-web-edge`, `lig-ragflow-mcp-edge` 이름과 두 도메인을 사용하며, `lig-ragflow` namespace에 이미 준비된 `internal-wildcard-tls` Secret을 참조합니다. 인증서를 생성하거나 다른 namespace의 Secret을 변경·삭제하지 않습니다. 개인 OCR의 HTTPS 인증서 검증 해제와 브라우저용 서버 인증서 구성은 서로 다른 사항입니다. 정상인 서버 인증서를 제거하지 마십시오.

브라우저에서 `Kubernetes Ingress Controller Fake Certificate` 또는 유사한 기본 인증서가 보이면 HTTPS를 끄거나 개인 OCR의 CA 옵션을 바꾸는 것으로 해결되지 않습니다. 요청 host/SNI와 Ingress의 host·class·TLS Secret 연결이 맞는지 확인해야 합니다. 정상 서버 인증서가 반환되더라도 브라우저의 사내 루트 CA 신뢰는 별도 사항이며, 개인 OCR의 검증 생략이 브라우저 설정을 변경하지 않습니다. 회사 클라이언트 예제의 `server_url`은 HTTPS이며 HTTP도 계속 지원합니다.

```text
kubectl get ingressclass nginx
kubectl get secret internal-wildcard-tls -n lig-ragflow
kubectl get ingress -n lig-ragflow
kubectl diff -f access/ingress-company.yaml
kubectl apply -f access/ingress-company.yaml
```

`diff`는 차이가 있으면 종료 코드 1을 반환할 수 있습니다. 기존 edge의 추가 annotation·TLS Secret 이름 등 회사별 설정을 확인하고 필요한 값을 YAML에 보존한 뒤 적용합니다. Secret이 없으면 먼저 운영자가 승인된 서버 인증서를 해당 namespace에 준비해야 하며, Secret 없이 적용하면 NGINX의 기본 인증서로 HTTPS 오류가 재발할 수 있습니다. 과거 Traefik용 리소스나 같은 host의 중복 Ingress는 목록으로 확인하되 자동 삭제하지 않습니다. xwiki/docs/platform 및 Controller 설정은 이 파일의 대상이 아닙니다.

- 회사 웹: `https://ragflow.example.internal`
- 회사 자체 MCP: `https://ragflow-mcp.example.internal/mcp`

서버 이미지와 무관한 Ingress 설정이므로 위 변경에 이미지 재빌드는 필요 없습니다. ConfigMap의 Web NGINX 설정까지 바꿨다면 이 namespace의 `lig-ragflow-web` Deployment만 갱신하여 subPath 마운트를 다시 읽힙니다. 운영 클러스터 적용·재시작은 이 문서 생성만으로 자동 실행되지 않습니다.

HTTP 기본 구성을 사용할 때 브라우저와 OCR 클라이언트에 인증서를 설치하지 않습니다. 개인 OCR 실행기는 HTTPS 주소도 인증서 검증 없이 연결하지만, 브라우저의 HTTPS 인증서 경고를 서버 코드가 없앨 수는 없습니다. 회사 HTTPS 구성은 기존 서버 인증서와 브라우저의 신뢰 구성을 유지합니다. 인증서 없이 사용할 때는 HTTP 주소를 사용하십시오. HTTP에서는 로그인 정보·API 키·문서가 평문으로 전송됩니다. 이 배포는 신뢰하는 폐쇄망 전용입니다. WSL NAT 주소 변경 시 기존 Windows 전달 대상도 운영자가 확인합니다. 호스트/DNS 자동 변경 스크립트는 없습니다.

Web NGINX는 API 주소를 시작할 때 한 번만 고정하지 않고 DNS로 다시 조회합니다. 기본값은 k3s의 `kube-dns.kube-system.svc.cluster.local`, API는 `lig-ragflow-api.lig-ragflow.svc.cluster.local`입니다. namespace·cluster domain·DNS Service 이름을 변경했다면 ConfigMap의 `nginx.conf` 안 두 주소도 맞추십시오. CoreDNS Service의 주소 변경 후에는 Web도 재시작합니다.

배포 기본값은 `MAX_DOCUMENT_UPLOAD_SIZE=0`, `MAX_MULTIPART_CONTENT_LENGTH=0`으로 파일당/요청당 업로드 상한을 끕니다. Ingress와 별도 Web NGINX(`LIG-Release/nginx.conf`)도 본문 상한을 두지 않습니다(`client_max_body_size 0`). 참고로 컨테이너 내장 `RAGFlow/docker/nginx/nginx.conf`(Docker Compose/Helm 기본)는 업스트림 기본값 `client_max_body_size 1024M`을 유지하므로 1 GiB 초과 업로드가 필요하면 NGINX 설정을 `client_max_body_size 0`으로 마운트하거나 오버라이드하십시오. 파일은 여전히 서버 RAM·임시 디스크·MinIO 공간을 사용하므로 큰 파일의 자원을 확인하십시오. 운영자가 필요하면 위 환경변수에 양의 바이트 수를 명시할 수 있습니다. 이 설정은 일반 JSON·웹훅·인증 요청의 보호 정책을 해제하지 않습니다.

전송 경로는 `NGINX Ingress → Web NGINX → Go API`이며, 두 프록시 모두 요청/응답 버퍼링을 끄고 upstream 읽기/쓰기 유휴 타임아웃을 3600초로 맞춥니다. Ingress의 `proxy-body-size: "0"`과 Web의 `client_max_body_size 0`은 요청 본문 설정입니다. 응답은 버퍼 크기를 전체 파일 크기 제한으로 취급하지 않고 스트리밍합니다. 3600초는 전체 작업 완료 제한이나 용량 무제한 보장이 아니며, 실제 저장공간·API별 응답 제한·클라이언트 타임아웃은 별개입니다. 특히 Log Analyzer 자체의 요청 타임아웃은 이 설정으로 바뀌지 않습니다.

## 5. 사내 모델과 본인 PC OCR

사내 대화/임베딩 API를 UI에서 등록합니다. ALLOW_ANY_HOST=true는 사내 사설 IP의 모델/MCP API 접속을 위한 옵션입니다. 따라서 신뢰된 사내 사용자/네트워크에서 운영하고 외부에 무인증으로 노출하지 마십시오. 개인 OCR의 계정·작업 소유자 검증은 이 옵션으로 해제되지 않습니다. 모델이 사설 CA라면 Pod에도 CA 신뢰를 별도 준비하십시오. 회사 PaddleOCR/PaddleOCR-VL 설정은 동봉된 OCR-GATEWAY-SETTINGS.ko.txt를 확인하십시오.

개인 OCR은 본인 PC에서 서버 HTTP 또는 검증 없는 HTTPS로 연결하여 작업을 가져옵니다. 서버에서 PC로 역방향 연결하거나 TCP 42320을 열 필요가 없습니다. 각 PC는 서버 URL과 본인 개인 API 키 파일만 준비합니다. CA·장치별 인증서·토큰·Keyring을 생성하지 않습니다. 팀 문서라도 최초 업로더의 OCR만 사용합니다. 사용자 PC가 꺼져 있으면 재시도/대기하며 서버 OCR로 전환하지 않습니다. 사용자/작업 소유자 권한 검사는 유지됩니다.

LIG MCP와 공식 MCP 모두 호출자의 RAGFlow Bearer API 키를 전달하십시오. 공용 관리자 키를 배포 파일에 넣지 않습니다. 시스템 RAM/VRAM 상한은 없지만 작업 동시 수 증가는 별도 측정이 필요합니다.

자체 MCP의 `rag_flow_file_workspace`는 계정별 파일 작업 폴더를 반환합니다. 기본 이미지의 `/app/mcp-files`는 비관리자 `app` 계정이 쓰도록 준비되어 있으며, 별도 볼륨이 없으면 컨테이너 교체 시 사라지는 임시 업로드 공간입니다. RAGFlow에 이미 업로드된 원본은 MinIO에 보존됩니다. 작업 공간도 영구 보존하려면 `RAGFLOW_FILES_ROOT`에 별도 볼륨과 해당 UID/GID 권한을 준비합니다. 반환된 본인 폴더 안의 상대 파일명을 사용하며 공용 상위 폴더를 다른 계정과 공유하지 않습니다.

### 임베딩 모델 변경

임베딩 모델 전환(그림자 색인) 기능은 제거했으며 공식 RAGFlow v1.1.0과 같이 동작합니다. 청크가 있는 데이터셋에서 모델을 바꾸면 화면이 먼저 새 모델과 기존 벡터의 유사도를 검사하고, 맞지 않으면 바꾸지 않습니다. 맞지 않는 모델로 옮기려면 새 데이터셋을 만들어 문서를 다시 처리하십시오. 저장된 청크를 자동으로 재임베딩하지 않으며, 전환 진행 표시·취소, 전환 중 쓰기 대기, 사용 중인 모델의 삭제 차단도 없습니다.

#### (a) 배포 전 확인 쿼리·절차

**이 버전으로 올리기 전에** MySQL에서 `LIG-Migration/v1.1.0/q1-predeploy-check.sql` 또는 아래 읽기 전용 질의를 실행하십시오. 모델을 전환한 적이 있는 데이터셋은 이 버전이 읽지 않는 세대별 색인 표(`ragflow_<tenant>_g<hex>_<dataset>`)에 최신 벡터가 있어, 그대로 올리면 기본 표(`ragflow_<tenant>_<dataset>`)를 읽게 되어 검색 결과가 비거나 전환 전 내용으로 돌아갑니다.

```sql
SELECT id, name, tenant_id, embd_id, index_generation FROM knowledgebase WHERE index_generation > 0;
SELECT id, dataset_id, phase, target_embedding_id, target_generation FROM lig_embedding_migration WHERE phase IN ('waiting', 'building');
```

Infinity에 세대별 표(`_g<hex>_`)가 남아 있는지도 HTTP API(`GET http://<infinity>:23820/databases/default_db/tables`)로 읽기 전용 확인할 수 있습니다. 두 MySQL 질의가 모두 비어 있거나 해당 표·열이 없다고 나오면 업그레이드 영향이 없습니다.

#### (b) 진행 중 전환 취소 및 `index_generation > 0` 데이터셋 재처리

1. **진행 중 전환(`phase IN ('waiting', 'building')`)이 있는 경우**: 새 버전으로 올리기 전에 기존 버전(`v1.1.0-lig.4` 이하)에서 데이터셋 설정 화면의 전환 취소 버튼으로 먼저 취소하고, 재조회 시 0건인지 확인하십시오.
2. **`index_generation > 0` 데이터셋이 있는 경우**: 업그레이드 전에 해당 데이터셋 ID 목록을 기록해 두고, 새 버전 배포 후 데이터셋의 문서를 다시 처리(재파싱)해 기본 표(`ragflow_<tenant>_<dataset>`)를 최신 임베딩 모델로 채운 뒤 검색 결과를 확인하십시오.

#### (c) Q1 잔여 스키마 및 세대별 표 정리 (선택, 백업 후 수동 실행)

기존 DB에 남는 `lig_embedding_migration`, `lig_dataset_mutation` 표와 `knowledgebase.index_generation` 열은 새 버전에서 사용하지 않으며 안전을 위해 서버가 자동으로 지우지 않습니다. 업그레이드·재처리·검색 검증을 모두 마친 뒤 정리하려면 다음 순서를 따르십시오.

1. **백업**: MySQL(`mysqldump --single-transaction rag_flow`)과 Infinity 데이터 디렉터리/PVC를 먼저 백업합니다.
2. **MySQL 정리**: `LIG-Migration/v1.1.0/q1-cleanup.sql`을 실행해 `lig_embedding_migration`, `lig_dataset_mutation` 테이블과 `knowledgebase.index_generation` 컬럼을 제거합니다.
3. **Infinity 세대별 표 정리**: 위 HTTP 조회에서 확인된 `ragflow_<tenant>_g<hex>_<dataset>` 표는 기본 표 재구축 및 검색 검증이 끝난 뒤에만 Infinity에서 삭제(`DELETE /databases/default_db/tables/<table_name>`)하십시오.
4. **롤백**: `v1.1.0-lig.4` 이하로 되돌려야 하면 정리 직전 백업한 MySQL 덤프와 Infinity 데이터를 함께 복원하십시오.

## 인수 확인과 백업

반입본에 동봉된 verification/artifacts.json(패키징 도구는 태그 `release/ragflow-v1.0.0-lig-canonical`에서 복구)에서 현재 빌드에 대한 검사 범위를 확인하십시오. 과거 빌드의 계정·MCP·자료 조회 검사를 새 이미지의 검증으로 재사용하지 않습니다. 로컬 HTTP 모의 서버 검사는 실제 사내 모델 추론과 회사 k3s 저장소/Ingress/인증서·GPU 실행 검증을 대신하지 않습니다.

회사에서 로그인 → 모델 목록 → 본인 OCR 문서 → 검색/대화 → 다른 계정·팀 분리 → MCP → 유지보수 재시작 후 데이터/큐 확인 순서로 시험하십시오. DB·MinIO·Infinity·Kvrocks·NATS·실제 Secret/TLS 키를 별도 백업합니다. DB 마이그레이션 후 이미지 태그만 되돌리는 것으로 데이터가 롤백되지 않습니다.
