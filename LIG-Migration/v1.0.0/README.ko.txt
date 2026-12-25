RAGFlow 1.0.0 복구·격리 검증 환경
================================

현재 작업 상태와 완료 기준은 RECOVERY-PLAN-20261123.ko.txt가 기준입니다.
이 디렉터리의 Compose는 개발 PC의 격리 검사 전용이며 회사 배포본이 아닙니다.
최종 서버·개인 OCR 반입본은 LIG-Release의 검증을 통과한 뒤 별도로 생성합니다.

2026-11-24 AIS 후속 수정
-----------------------
문서 ingest의 run은 UI에서 문자열로 보내며, 서버 미들웨어는 숫자/문자열 0·1·2를
해석합니다. 중지(2)는 재임베딩의 쓰기 대기와 별도로 처리하되 문서 권한 검사는 유지합니다.
PaddleOCR.local의 요청 형식에 AIS Gateway를 추가했습니다. 일반 회사 PaddleOCR와
PaddleOCRVL을 별도 인스턴스로 등록하고 각각 정확한 URL과 토큰을 저장하십시오.
초기 연결 검증 실패부터 해결하는 변경이며 검증과 Worker가 같은 OCRFile 드라이버를
사용합니다. OCR-GATEWAY-SETTINGS.ko.txt의 AIS 설정을 따릅니다. 개인 Docker 내부 VL은
표준 Paddle 형식이므로 AIS 형식으로 바꾸지 않습니다.
개인 DeepDOC CPU 자원 상한은 LIG-Release/CLIENT.ko.md에 설명한 12 CPU·24GiB입니다.
DeepDOC GPU는 추가하지 않습니다. 회사 PC의 Docker 종료 원인은 아직 미확정입니다.
이 소스 변경은 기존 v1.0.0-lig.20261124-3 이미지/완성 번들에 소급 적용되지 않습니다.
변경된 소스로 이미지를 재빌드·검증하기 전에는 기존 번들로 해결됐다고 판단하지 마십시오.
운영 Kubernetes의 정상 Ingress/TLS overlay 및 다른 namespace는 변경하지 않습니다.

1. 원본과 작업 공간

공식 원본: F:\LIG-RAGFlow-Migration\v1.0.0\ragflow-1.0.0
별도 작업: F:\LIG-RAGFlow-Migration\v1.0.0\work
기존 RAGFlow/ 소스와 기존 0.27.2 운영 볼륨은 변경하지 않습니다.

apply.mjs는 targets.json/patches.json의 공식 v1.0.0 원본 SHA-256을 확인한 뒤
별도 작업 공간에만 변경·명시적 삭제를 적용합니다. overlay는 추가 모듈입니다.
verify-patches.mjs로 원본 재적용 결과와 검사한 작업본을 비교합니다.
브랜드 로컬 자산은 LIG-UI/overlay의 로고·영상·폰트를 재사용합니다.
이미지는 변경된 Go 바이너리, web/dist, conf/models 카탈로그를 함께 반영합니다.

2. 실행 구조와 검사 환경

RAGFlow 1.0.0은 Go API/ingestor, MySQL, Infinity, Kvrocks, NATS, MinIO를 사용합니다.
서버의 LLM·임베딩·reranker·사내 OCR은 외부 API이며 해당 모델을 서버에서 실행하지 않습니다.
개인 OCR은 별도의 클라이언트 Compose입니다. 설치·Windows/WSL·방화벽·인증서 저장소를
자동 제어하는 스크립트는 회사 반입본에 포함하지 않습니다.

이 폴더의 테스트 Compose는 고정 테스트 암호, 격리 네트워크, localhost 진입점,
HTTP fixture 등을 사용합니다. ALLOW_ANY_HOST도 이 격리 검사에만 허용한 값입니다.
테스트 Compose나 테스트 계정의 API 키를 운영 환경에 복사하지 마십시오.
검사 스택을 실행한 경우에만 웹 주소 http://127.0.0.1:42481을 사용할 수 있습니다.
개인 OCR 통합 검사는 protocol 2로 대체했습니다. test-pull-ingestion.mjs는 암호 PDF부터
색인까지, test-settings-propagation.mjs는 재시작 없는 설정 적용, test-pull-offline.mjs는
오프라인 PC의 worker 슬롯 반환·다른 엔진 처리·취소 완료를 검사합니다.
test-recovery-documents.mjs --reuse와 test-recovery-search.mjs --after-restart로
동일 공개 자료의 원본·암호 상태·색인 보존을 확인합니다. LIG_TEST_PROJECT와 LIG_TEST_STATE로
격리 스택/시험 상태 폴더를 지정해야 합니다. 상태 폴더에는 시험 API 키가 있으므로 반입하지 않습니다.
이전 성공 기록을 현재 구현의 성공 근거로 재사용하지 않습니다.

3. 개인 OCR: 본인 API 키로 서버에서 작업 가져오기

프로토콜 2의 pull 방식만 사용합니다. 클라이언트가 서버 HTTP/HTTPS 주소와 본인 RAGFlow
API 키로 등록하고 작업을 가져옵니다. PC의 인바운드 포트·고정 IP·장치 인증서·
개인키·별도 장치 토큰·OCR Deployment Keyring은 필요하지 않습니다.

HTTPS 강제와 CA·호스트 이름·유효기간 검증은 사용자의 요청으로 제거했습니다.
기본 HTTP 서버에는 인증서가 필요하지 않습니다. API 키·문서가 평문으로 전송될 수
있으므로 신뢰하는 폐쇄망에서만 사용합니다. 사용자 API 키·문서 소유자 검사는 유지합니다.
사내 DNS를 사용할 수 있고, 필요 시 클라이언트 Compose의 선택적 호스트 매핑을 사용합니다.
Windows 호스트의 hosts나 신뢰 저장소를 자동 변경하지 않습니다.

클라이언트 종류는 CPU DeepDOC와 GPU PaddleOCR-VL입니다. 새 구성에 Python GPU DeepDOC는
포함하지 않습니다. 엔진 등록은 서로 구분하며 문서 최초 업로더의 PC만 사용합니다.
팀 문서를 실행하는 다른 계정의 PC로 우회하거나 다른 사용자의 OCR 장치를 공유하지 않습니다.

PC가 꺼져 있으면 작업은 대기하고 실행 슬롯을 반환합니다. 서버·PC 재시작이나 연결 장애가
나도 DB에 기록한 작업을 새 lease로 가져옵니다. 완료한 OCR 결과는 임베딩·색인이 끝났다는
의미가 아닙니다. UI의 연결 확인은 엔진 준비 상태이며 문서 OCR 성공을 대신하지 않습니다.

UI에서 장치 등록을 해제하려면 먼저 해당 PC의 OCR Compose를 중지합니다.
실행 중인 클라이언트는 본인 API 키로 다시 등록합니다. 실제 접속 권한을 철회하려면
RAGFlow에서 그 개인 API 키를 삭제합니다. 웹 로그아웃 자체가 API 키 삭제는 아닙니다.

PDF 구간별 입력과 결과는 공유 저장소에 두고 DB에 소유자·문서 실행·lease를 결합합니다.
업로드 전 intent 기록과 주기 정리로 저장/DB/삭제 장애 뒤의 잔여 파일을 회수합니다.
정상 결과와 실행 중인 업로드는 유지합니다. 문서 페이지 수·처리 시간 상한은 추가하지 않습니다.

4. PDF 비밀번호와 사내 모델

표준 열기 비밀번호가 있는 PDF와 권한 제한 PDF를 처리합니다. 사내 DRM SDK는 대상이 아닙니다.
원본 PDF는 보존하고, 올바른 비밀번호로 복호화한 내용을 파서에 전달합니다.
암호는 문서에 결합한 암호화 레코드로 보관하며 브라우저 저장소/모델 캐시/로그에 기록하지 않습니다.
신규 배포에서는 공유 서버 키를 자동 사용합니다. 기존 전용 문서 키나 이전 키로 저장한 자료가
있다면 해당 키와 지속 Kvrocks 데이터를 보존해야 합니다. 임의 삭제·새 키 대체는 금지합니다.

사내 PaddleOCR/PaddleOCR-VL은 각각 공급자 인스턴스에 실제 POST 주소와 Bearer 키를 등록합니다.
설정한 정확한 주소에 요청하며 /v2/ocr/jobs 같은 경로를 추측해 덧붙이지 않습니다.
PDF 직접 입력/페이지 이미지, JSON/multipart, 요청 템플릿 및 결과 경로는
OCR-GATEWAY-SETTINGS.ko.txt를 따릅니다. 내부 vLLM 사용 여부와 외부 OCR API 규격은 별개입니다.
LLM·임베딩·reranker는 각각 별도로 연결·검증합니다. 코드/HTTP fixture 성공을 사내 모델의
실제 추론 성공으로 표시하지 않습니다.

5. 사용자·팀과 데이터 보존

개인 데이터셋은 소유자만, 팀 공유는 해당 팀 가입자가 읽기·사용할 수 있습니다.
설정·공유·삭제는 소유자가 관리합니다. 기존 가입자의 이메일을 팀에 추가하면 즉시 멤버가
되며 이메일 발송/수락은 필요하지 않습니다. 공식 MCP와 MCP-LIG도 각자의 API 키를 사용합니다.

설정 저장은 데이터셋과 새 작업에 반영합니다. 기존 문서의 개별 설정은 기존 문서에 적용
확인으로 변경하며, 실행 중 작업/기존 청크를 임의로 덮어쓰거나 삭제하지 않습니다.
임베딩 변경 시 기존 검색을 유지한 채 새 색인 완성 후 전환하는 기능은 복구 계획서의
잔여 구현·검증 항목입니다. 현재 구현이 완료됐다고 간주하지 않습니다.

이전 검사에서 생성한 SQL/MinIO/Infinity 스냅샷은 과거 시점의 민감 자료입니다.
Git/외부 업로드/새 반입본에 넣지 않습니다. 실제 운영 전환은 쓰기를 중지한 동일 시점의
DB·공유 키 저장소·객체·검색 색인을 보존한 뒤 수행해야 합니다.

6. 검증 및 최종 산출물

2026-11-24 브라우저 결함 수정과 느린 모델 응답의 제한 경로는
tests/BROWSER-FIX-20261124.txt에 정리했습니다. 모델 검증/검색 UI는 일반 300초
요청 제한 대신 서버 모델 deadline을 사용하고, 공식 MCP 검색은 20분 예산입니다.
외부 앱(Log Analyzer 등)의 자체 deadline은 해당 앱에서 별도로 설정해야 합니다.

Go는 build.sh가 설정하는 CGO/네이티브 의존성으로 검사·빌드합니다.
프런트는 type-check, 변경 파일 lint/format, 전체 Jest, production Vite 빌드를 검사합니다.
PDF 비밀번호, 사내 OCR HTTP 규격, 사용자/팀/MCP, 개인 OCR 재시작/취소, 실제 UI 흐름은
각각 별도 검증하며 무거운 모델 추론은 실행하지 않습니다.

이전 review/validation 보고서는 해당 날짜의 기록입니다. 현재 결과와 남은 일은
RECOVERY-PLAN-20261123.ko.txt에서 확인하십시오. 최종 artifacts.json이 없거나 소스·
이미지·바이너리·UI·공급자 카탈로그·검사 로그가 다르면 LIG-Release는 패키징을 거부합니다.
서버 Kubernetes YAML, 클라이언트별 Compose, 설명서와 검증 근거를 분리하여 제공합니다.
