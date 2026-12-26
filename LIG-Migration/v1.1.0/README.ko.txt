LIG-Migration v1.1.0 (공식 RAGFlow v1.1.0 = 43ee1ef 기준)
==========================================================
v1.0.0 디렉터리에는 v1.1.0 도구가 읽는 targets.json만 남겼다. 나머지는 git 태그 release/ragflow-v1.0.0-lig-canonical 에서 복구한다. 이 디렉터리는 v1.1.0 위에 LIG 개선을 얹은 결과(RAGFlow/)를 재현한다.

도구
- merge3.mjs          v1.0.0(base) / v1.1.0(theirs) / LIG(ours) 3-way 병합. 충돌은 conflicts.json 으로 보고(작업 후 삭제).
- prepare-record.mjs  공식 v1.1.0 과 RAGFlow/ 를 비교해 targets.json, overlay/ 를 생성.
- apply.mjs record|apply  patches.json(파일별 sha256 고정 패치) 기록/적용. 공식 소스와 작업 트리는 반드시 분리.
- verify-patches.mjs  공식 v1.1.0 에서 patches.json+overlay+brand 를 적용해 RAGFlow/ 와 동일한지, 기록되지 않은 변경이 없는지 확인.
재현: node prepare-record.mjs <v1.1.0 소스> && node apply.mjs record <v1.1.0 소스> <RAGFlow> && node verify-patches.mjs <v1.1.0 소스>
검증 결과: 290 패치, 149 overlay 모두 RAGFlow/ 와 일치, 기록 누락 변경 없음.

이식된 개선
- DB: api_key 컬럼 TEXT 확장(번호 마이그레이션 v000002, 기존 LIG 데이터 보존, 백필 상한 65535 바이트)
- 임베딩 모델 전환(reembedding 빌더를 internal/ingestion/ingestor/server.go 에 재연결)
- 개인 OCR / PaddleOCR 드라이버, PDF 암호 처리 및 엄격한 PDF 검증(PreparePDF)
- 사용자/팀/MCP/권한: 팀 구성원은 데이터셋 Read/Run/Use 만 허용
- UI: LIG 브랜드 로그인/홈 히어로, 팀 설정 TeamAccessGuide, 직접 멤버 추가 흐름
- 팀 멤버 목록 스크롤 결함 수정(setting-team, 50명 테스트 추가)

미이식 / 업스트림으로 대체
- 업스트림 임베더 그룹 failover 는 LIG embedding.Encoder 에 미이식
- api_key varchar(4096)(업스트림) -> TEXT + v000002 로 대체
- 데이터셋 삭제는 업스트림 DB 우선 + 커밋 후 외부 정리(엔진 정리 실패는 로그만), 단일 배치 lease
- 모델 제거는 업스트림 soft-inactive, 데이터셋 사이드바 조정은 업스트림 SecondarySidebar 로 대체
- txt-preview/오류 처리, date.ts parseDate 제거(ISO 기본)는 업스트림에 수렴
- fileReadQueryScope 빠른 경로 제거
- header/global-navbar/mobile-menu-footer 의 LIG 브랜드 서명은 업스트림에서 파일이 삭제되어 미이식(사이드바는 /logo.svg 유지, 시각 결정 필요)
- 홈 배너 캐러셀(+테스트, 훅) 삭제, LIG 브랜드 히어로 유지
- 업스트림 삭제로 소실된 LIG 패치: cmd/ragflow_server_test.go, dataset_artifact_keyword_integration_test.go, use-copy-builtin-pipeline.ts, version-dialog/index.test.tsx, document-view-switch/index.tsx, compilation-templates/edit-next/utils.test.ts
- 삭제 유지: ingestion/task/embedder_{limit,ratelimit,count_once}_test.go, login-next/{card.tsx,bg.tsx,index.less}
- 업스트림 테스트 중 팀원 쓰기를 가정한 것은 소유자/거부 기준으로 수정
- 미검토: 채팅 mode 6/7 제거, OpenSearch 2.19+, docker 스크립트 변경(별도 확인 필요)

검증 결과
- Go(WSL, build.sh --test ./cmd/... ./internal/...): 161개 패키지 통과
- Web: 변경 관련 jest 통과, vite build 성공, tsc 오류는 공식 v1.1.0 기준 오류의 부분집합, oxlint 오류 없음
- 공식 v1.1.0 에서도 동일하게 실패하는 web 테스트는 그대로 둠

미검증
- 회사 서버, 실제 GPU, 실제 MySQL/Infinity/MinIO 통합, 이미지 빌드(요청에 따라 생략),
  브라우저 렌더링(스크롤 수정은 클래스 기반 jest 검증), 공식 clang 대신 g++ 로 빌드한 리눅스 토크나이저 라이브러리
- v1.0.0 에도 같은 스크롤 결함 존재(추정): .teamWrapper 에 height:100%; min-height:0, Card 에 flex-1 min-h-0 적용 권장(v1.0.0 디렉터리는 수정하지 않음)
