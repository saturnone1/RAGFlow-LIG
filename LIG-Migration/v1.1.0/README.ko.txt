LIG-Migration v1.1.0 (공식 RAGFlow v1.1.0 = 43ee1ef 기준)
==========================================================
v1.0.0 디렉터리에는 v1.1.0 도구가 읽는 targets.json만 남겼다. 나머지는 git 태그 release/ragflow-v1.0.0-lig-canonical 에서 복구한다. 이 디렉터리는 v1.1.0 위에 LIG 개선을 얹은 결과(RAGFlow/)를 재현한다.

도구
- merge3.mjs          v1.0.0(base) / v1.1.0(theirs) / LIG(ours) 3-way 병합. 충돌은 conflicts.json 으로 보고(작업 후 삭제).
- prepare-record.mjs  공식 v1.1.0 과 RAGFlow/ 를 비교해 targets.json, overlay/ 를 생성.
- apply.mjs record|apply  patches.json(파일별 sha256 고정 패치) 기록/적용. 공식 소스와 작업 트리는 반드시 분리.
- verify-patches.mjs  공식 v1.1.0 에서 patches.json+overlay+brand 를 적용해 RAGFlow/ 와 동일한지, 기록되지 않은 변경이 없는지 확인.
재현: node prepare-record.mjs <v1.1.0 소스> && node apply.mjs record <v1.1.0 소스> <RAGFlow> && node verify-patches.mjs <v1.1.0 소스>
검증 결과: 422 패치, 169 overlay 모두 RAGFlow/ 와 일치, 기록 누락 변경 없음.

이식된 개선
- DB: api_key 컬럼 TEXT 확장(internal/migration/lig_schema.go). 번호 순서 밖의 멱등 검사로 마이그레이션 시작·--migrate 때 실행하며 데이터는 그대로 둔다. 이전 LIG 빌드가 번호 v000002 로 남긴 database_version 기록은 제거한다(업스트림이 같은 번호를 쓰므로 번호는 업스트림 몫)
- 임베딩 모델 전환(reembedding 빌더를 internal/ingestion/ingestor/server.go 에 재연결)
- 임베더 그룹 failover: 업스트림 방식(gp- 참조, 멤버 비활성 후 다음 멤버 재해석, over-limit 은 failover 대상 아님)을 embedding.Encoder(NewGroupEncoder)로 이식. 인제스트 resolver 와 reembedding 빌더가 모두 사용한다. 빌더는 배치마다 계획 차원을 검증하므로 차원이 다른 멤버로 넘어가면 혼합 색인 없이 빌드가 실패한다.
- UI 브랜드: 업스트림 컴포넌트 안에서 표시. 사이드바 로고 자리에 LIG 서명(BrandMark, "LIG" 글자만 잘라 표시, 접근성 이름은 제품명), 홈은 최근 항목과 템플릿만 표시한다.
- 개인 OCR / PaddleOCR 드라이버, PDF 암호 처리 및 엄격한 PDF 검증(PreparePDF)
- Office·HWP 문서 암호 처리(internal/documentcrypt, Python LIG-Runtime 대체): OOXML Agile/Standard, 레거시 DOC·XLS RC4/CryptoAPI 복호화(메모리에서만, documentsecret 암호 사용), HWPX 암호 해제·텍스트 추출, HWP 5 텍스트 추출, .hwp/.hwpx 를 텍스트 형식으로 판정(utility/file.go), 파서 직전 연결(ingestion/component/parser.go), 암호 버튼 확장(dataset-action-cell). 미지원: 레거시 PPT·XOR 난독화, 암호화 HWP 5, IRM
- 사용자/팀/MCP/권한: 팀 구성원은 데이터셋 Read/Run/Use 만 허용
- UI: LIG 브랜드 로그인 화면, 팀 설정 TeamAccessGuide, 직접 멤버 추가 흐름
- 팀 멤버 목록 스크롤 결함 수정(setting-team, 50명 테스트 추가)

미이식 / 업스트림으로 대체
- 소유자 결정으로 PR #13에서 복원한 홈 캐러셀, 슬라이드 조회, 배너 데이터와 전용 테스트를 제거했다. 홈 상단의 서명과 환영 제목도 제외한다. verify-locales.mjs에서 두 섹션 순서와 배너 재도입 여부를 검사한다.
- api_key: 업스트림 varchar(4096)을 적용하지 않고 TEXT 유지(의도적 차이). 이미 TEXT 로 운영된 LIG DB 에 4096 상한을 되돌리면 그보다 긴 키가 잘리거나(비엄격 모드) 마이그레이션이 중단되어(엄격 모드) 데이터 손실 위험이 있다. 번호 마이그레이션은 하나의 최고 번호 기준이라 LIG 가 번호를 가지면 이후 업스트림 단계(실제로 업스트림 main 은 v000002 sync_log_identity 를 이미 사용)와 충돌하거나 건너뛰게 되므로, 번호 밖 멱등 검사(lig_schema.go)로 두었다
- 데이터셋 삭제: 업스트림 방식(DB 우선, 커밋 후 외부 정리, 엔진 정리 실패는 로그만)과 일치. LIG 고유 차이는 인덱스 세대 때문에 필요한 것만 유지(삭제 배치 단일 lease, EmbeddingMigration 행 삭제, 모든 세대 저장소 DropDatasetStores). 업스트림과 중복이던 ingestion task/log 재삭제와 PipelineOperationLog 삭제는 제거
- 모델 제거는 업스트림 soft-inactive, 데이터셋 사이드바 조정은 업스트림 SecondarySidebar 로 대체
- txt-preview/오류 처리, date.ts parseDate 제거(ISO 기본)는 업스트림에 수렴
- fileReadQueryScope 빠른 경로 제거
- header/global-navbar/mobile-menu-footer 는 되살리지 않음. LIG 히어로(영상) 홈 배너와 BrandHeaderLogo·lig-header/lig-home CSS 제거(로그인 화면의 LIG 영상 쉘은 유지)
- LIG-UI 중 v1.1.0 도구가 읽는 것은 overlay/src/brand 의 5개 파일, overlay/public/brand, assets-manifest.json 뿐이며 이것만 남겼다. v0.27.2 이미지 빌드 전용이던 Dockerfile, Dockerfile.gpu, patches, scripts와 그 외 overlay는 삭제했다. 복구는 태그 archive/ragflow-v0.27.2-9a3c29a.
- 업스트림 삭제로 소실된 LIG 패치: cmd/ragflow_server_test.go, dataset_artifact_keyword_integration_test.go, use-copy-builtin-pipeline.ts, version-dialog/index.test.tsx, document-view-switch/index.tsx, compilation-templates/edit-next/utils.test.ts
- 삭제 유지: ingestion/task/embedder_{limit,ratelimit,count_once}_test.go, login-next/{card.tsx,bg.tsx,index.less}
- 업스트림 테스트 중 팀원 쓰기를 가정한 것은 소유자/거부 기준으로 수정
- 미검토: 채팅 mode 6/7 제거, OpenSearch 2.19+, docker 스크립트 변경(별도 확인 필요)

검증 결과
- Go(WSL, build.sh --test ./cmd/... ./internal/...): 161개 패키지 통과(이후 정합 작업은 embedding, reembedding, ingestion/task, indexstate, migration, service/dataset 패키지 재검증)
- Web: 변경 관련 jest 통과(app-sidebar; help-menu.test 1건은 LIG 가 수정하지 않은 업스트림 파일의 실패로, 테스트가 'sidebar.version' 문구를 기대하지만 컴포넌트는 버전 값을 그대로 렌더링한다), 변경 파일에 tsc 오류 없음, vite build 성공, tsc 오류는 공식 v1.1.0 기준 오류의 부분집합, oxlint 오류 없음
- 공식 v1.1.0 에서도 동일하게 실패하는 web 테스트는 그대로 둠

미검증
- 회사 서버, 실제 GPU, 실제 MySQL/Infinity/MinIO 통합, 이미지 빌드(요청에 따라 생략),
  브라우저 렌더링(스크롤 수정은 클래스 기반 jest 검증), 공식 clang 대신 g++ 로 빌드한 리눅스 토크나이저 라이브러리
- v1.0.0 에도 같은 스크롤 결함 존재(추정): .teamWrapper 에 height:100%; min-height:0, Card 에 flex-1 min-h-0 적용 권장(v1.0.0 디렉터리는 수정하지 않음)
