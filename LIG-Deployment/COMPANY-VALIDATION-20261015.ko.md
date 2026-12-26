> 이 문서는 날짜가 붙은 과거 기록이며 내용은 당시 사실 그대로입니다. 현재 기준 버전은 v1.1.0입니다.

# 회사 원격 모델 전용 개선 검증 · 2026-10-15

## 구현

- CPU 런타임 `lig/ragflow-ui:v0.27.2-2`로 통합. 공식 v0.27.2 소스는 수정하지 않고 해시 고정된 런타임 40개·UI 34개 파일 패치 및 별도 모듈로 빌드.
- 회사 OCR image/data 계약, 저장 URL 별칭 우선, endpoint가 바뀌면 이전 토큰 미전달, 환경 내부 토큰의 원격 fallback 차단. 회사 모드는 명시적으로 선택하며 VL의 미확인 계약을 추측하지 않음.
- OCR 요청별 병렬도 2·DPI 144, 연결 10초/응답 0=무제한. 검증에는 별도 유한 대기와 합성 이미지의 실제 텍스트 확인을 사용. Job API/일반 PaddleX도 유지.
- 모델 목록 GET에서 환경 OCR 등록·health 요청 제거. 내부 프로필은 migration 시 명시 동기화하며 회사 프로필에서는 비활성화. UI는 계정별 캐시, 저장 무효화, 기존 목록 유지 갱신. 해시 자산 캐시 및 HTML no-store.
- 사내 Qwen3 8B 경로형 ID·4096차원·응답 count/index 검사, query/document 분리. 서버 지시문 중복 방지용 `LIG_QWEN_QUERY_INSTRUCTION` 운영 설정 제공. OpenAI 호환 서버에 OpenAI 전용 8191토큰 제한을 중복 적용하지 않음.
- 회사 모델 registry·키 숨김 입력 등록·기존 인스턴스 보존·선택적 기본값 지정. 모델 타입 문자열 정규화. 생성 검증은 reasoning을 최종 답변으로 오인하지 않고 스트림을 닫음.
- 운영값 `.env.operator`와 배포 원본 분리. API/worker/Compose에서 동일 운영값 적용. 백업·복원에 운영 설정 및 TLS 자료 포함(비공개 백업).
- HTTPS `ragflow.example.internal`, 인증서 SAN·유효기간·개인키 검사, 클라이언트 hosts의 백업·충돌 검사·인코딩 보존·WhatIf. 실제 hosts/CA 저장소는 개발 PC에서 변경하지 않음.
- classic/containerd 간 `.Id` 종류 차이를 피하도록 플랫폼·RootFS diff ID·실행 설정 해시로 이미지 내용 검사. archive SHA-256 검사는 그대로 유지. 선택형 추가 패키지에도 동일 내용 검사 적용.
- Docker와 Helm 회사 프로필 모두 모델 서비스 기본 비활성. CPU/RAM 상한 추가 없음. 외부 모델로 자동 fallback하지 않음.

## 확인한 결과

- production Vite 빌드, UI 테스트 16개·검사 스크립트 테스트 1개 통과. TypeScript는 공식 기준선 215개 오류 대비 신규 오류 없음(커스텀 결과 214개). upstream 오류 전체를 해결했다는 뜻은 아님.
- 런타임 테스트 128개 통과. 한글 OCR 변환·잘못된 좌표/계약·URL/토큰 우선순위·4096차원·지시문·합성 PDF 실제 렌더링·TLS·기존 문서/큐/색인 회귀 포함.
- Windows PowerShell 5.1 및 PowerShell 7에서 hosts 검사 통과. 회사 설정/등록 스크립트는 모의 API로 registry·별도 자격증명·모델 타입·기존 설정 보존 검사.
- 기존 UTF-8 무BOM 실행 스크립트의 Windows PowerShell 5.1 구문 오류를 재현하고 배포 스크립트를 UTF-8 BOM으로 정리. 실제 5.1 Compose config·회사 설정·모델 등록 검사 통과.
- 독립 nginx 컨테이너에서 해당 DNS 이름의 시험 인증서를 검증하며 HTTPS 200 및 HTML no-store 확인. 시험 인증서는 폐기하며 번들에 포함하지 않음.
- 실제 API: 3개 합성 계정의 개인/팀 데이터셋·소유자 필터·설정·멤버 제거, 두 MCP의 동시 호출 및 세션 재사용 권한 분리 통과.
- 공식 MCP는 `Host: ragflow.example.internal`로 nginx의 `/mcp` 경로를 통과한 도구 호출까지 확인. TLS 종료를 Ingress에서 수행해도 같은 경로를 제공함.
- 일반 텍스트·PDF·암호화 PDF → OCR/청킹 → 로컬 시험 임베딩 → Infinity 검색 통과. 시험 데이터/계정은 정리함. 이는 회사 원격 모델을 이 PC에서 실행했다는 뜻이 아님.
- 기존 검색 유지·수동 청크 보존·1024→8차원 shadow index 전환, 실패 시 기존 모델/검색 보존 통과(별도 시험 모델).
- 격리 worker 하나를 정지시킨 watchdog 시험에서 해당 worker만 교체되고 나머지 실행기는 유지됨을 확인.
- 모델 목록 내부 HTTP 조회는 5회 표본에서 약 4~34ms. 소규모 합성 계정·컨테이너 내부 측정이며 회사 브라우저 전체 로딩 시간이나 동시 부하 보장 수치가 아님.
- 기본·전체 선택형 Helm 계약 및 회사 프로필 렌더링 검사 통과. 실제 Kubernetes 설치는 수행하지 않음.
- 공식 원본 5977개 파일 대조 결과 차이 없음. Docker는 비활성 WSLService를 Manual/Running으로 복구해 정상 기동. 데이터 볼륨 초기화 없음.

## 회사에서 마지막으로 확인할 항목

사내 실제 인증서/CA 신뢰, 서버 IP와 hosts, Docker 내부 gateway DNS, 일반 OCR 긴 한글·표·다단 품질, PaddleOCRVL 실제 예제/응답, 긴 생성과 동시 부하, query instruction 서버 중복 여부를 확인해야 합니다. 회사 endpoint는 개발 PC에서 접근할 수 없으므로 모의 API 시험과 현장 성공 기록을 구분했습니다. 두 Docker 저장소 간 실제 교차 이식도 현장 확인 대상입니다.

번들은 사용자 DB·문서·API 키·인증서·개인키 및 선택형 모델 이미지를 포함하지 않습니다. 공식 기반 RAGFlow 이미지에 원래 포함된 파서 자산까지 모두 제거한 이미지는 아닙니다. 설치 순서는 `COMPANY-DEPLOYMENT.ko.md`를 따르십시오.
