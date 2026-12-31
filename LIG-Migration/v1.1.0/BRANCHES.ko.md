# 세 갈래 브랜치 구조 (항목 #432, #434)

기준일 2026-12-31. 소유자의 #432 최종 결정과 #434 브랜치 구조 개편을 반영했다. v1.1.0 파일별 분류 결과는 `branch-classification.tsv`에 있다.

## 브랜치 계층

```text
upstream (공식 RAGFlow 원본, 수정 금지)
   └─▶ improve (일반 개선·업스트림 PR 후보, 저장소 루트)
          └─▶ main (LIG 제품 정본, RAGFlow/ 서브트리 + LIG 전용 구성)
```

| 브랜치 | 역할 | 기준 커밋 | 소스 위치 | 비고 |
|---|---|---|---|---|
| `upstream` | 공식 `infiniflow/ragflow` `main` 미러 | `74473e963` | 저장소 루트 | 임의 커밋·LIG 변경 금지. 공식 업데이트 수신 전용 |
| `improve` | 업스트림 개선 계층 (범용 수정·업스트림 PR 후보) | `5b3c77b0b` | 저장소 루트 | `main`의 조상 관계 유지. 기존 `improve/v1.1.0`에서 승격 |
| `main` | LIG 제품 정본 (LIG 전용 변경·배포 구성 포함) | `6b3128ad0`+ | `RAGFlow/` + 루트 `LIG-*` | 보호 브랜치(PR 필수·상태 검사 필요, 직접/강제 push 불가) |

### 버전 스냅샷 및 백업 태그

기존 v1.1.0 기준 브랜치와 태그는 삭제하지 않고 역사·릴리스·패치 재현 기준으로 보존한다.

| 참조 | 종류 | 커밋 | 역할 |
|---|---|---|---|
| `base/v1.1.0` | 브랜치 | `43ee1ef65` | 공식 v1.1.0 스냅샷. 커밋하지 않는다 |
| `lig/v1.1.0` | 브랜치 | `d1d9191ee` | v1.1.0 LIG 이식·분류 완료 스냅샷(`main` PR #33 병합 원본) |
| `archive/improve-v1.1.0` | 원격 태그 | `5b3c77b0b` | 기존 `improve/v1.1.0` 스냅샷 보존용. 최상위 `improve` 생성 시 Git ref 경로 충돌(D/F conflict)을 해소하기 위해 태그로 백업한 뒤 `improve/v1.1.0` 브랜치만 정리했다 |

`main`은 공식 저장소와 공통 조상이 없고 소스가 `RAGFlow/` 아래에 있다. 그래서 `main`의 이력을 고치지 않고, 내용이 `main`과 같은 병합 커밋 하나로 `improve` 계층을 부모로 연결했다.

로컬 백업 태그(원격 미푸시): `backup/main-before-branch-split-20261230`, `backup/*-v1.1.0-before-432-decisions-20261231`, `backup/*-before-433-20261231`, `backup/*-before-434-20261231`.

확인 필요로 남은 항목은 없다.

## 작업 흐름

### 1. 공식 업데이트 받기 (`upstream` 동기화)

- 로컬 `upstream` 브랜치는 `origin/upstream`을 추적하고, 공식 저장소는 원격 `upstream`(`https://github.com/infiniflow/ragflow.git`)에서 가져온다.
- 공식 업데이트 동기화(fast-forward 전용, 직접 커밋 금지):
  ```bash
  git fetch upstream
  git checkout refs/heads/upstream
  git merge --ff-only upstream/main
  git push origin upstream
  ```
- 로컬 브랜치명(`refs/heads/upstream`)과 원격명(`upstream`)이 같으므로 체크아웃이나 참조 시 필요하면 `refs/heads/upstream`, `upstream/main`으로 구분한다.

### 2. 일반 개선 및 `main` 반영 (`improve` → `main`)

- 범용 수정·개선은 `improve` 기반 작업 브랜치에서 작성해 `improve`에 반영한다.
- `improve` 변경을 제품 정본(`main`)에 반영할 때는 `main` 기반 작업 브랜치에서 서브트리 병합 후 `main` 대상 PR을 연다:
  ```bash
  git checkout -b merge/improve-to-main origin/main
  git merge -X subtree=RAGFlow origin/improve
  ```
- `main`에서 `improve`로는 병합하지 않는다. `improve`에는 LIG 고유 이름·설정·AIS·HWP 코드를 넣지 않는다.

### 3. 업스트림 PR 흐름

- 업스트림 PR은 `upstream/main`(또는 `origin/upstream`)에서 `pr/<주제>` 브랜치를 만들고 `improve`의 커밋을 하나씩 `git cherry-pick`한다. `improve`를 통째로 올리지 않는다.

### 4. LIG 전용 변경 (`main`)

- LIG 전용 수정은 `main` 기반 작업 브랜치에서 커밋하고 `main` 대상 PR로 병합한다(`main` 직접/강제 push 불가).
- `main`의 `RAGFlow/`가 바뀌면 이 디렉터리의 `patches.json`과 `overlay`도 다시 기록한다(`README.ko.txt`).

### 5. 버전 스냅샷 관리

- `base/v1.1.0`, `lig/v1.1.0`, `archive/improve-v1.1.0`은 v1.1.0 릴리스 기준과 `LIG-Migration/v1.1.0/` 패치 재현을 위해 유지한다.
- 새 공식 버전으로 이식할 때도 `base/<버전>`, `lig/<버전>`, `archive/improve-<버전>` 식으로 기준을 남기고, 업스트림에 이미 들어간 커밋은 `improve`에서 제외한다.

## 분류 결과

처음 분류한 748개에 새로 바뀐 6개를 더한 754개 파일의 최종 상태다. B, B+C, C를 합친 595개가 v1.1.0과 `RAGFlow/`의 차이다.

| 분류 | 파일 | 패치 | overlay | 기록 없음 |
|---|---:|---:|---:|---:|
| B. improve와 lig가 같음 | 412 | 329 | 81 | 2 |
| B+C. 공용 부분은 improve, LIG 부분은 lig에만 있음 | 34 | 20 | 14 | 0 |
| C. LIG 전용 | 149 | 77 | 56 | 16 |
| 복원. v1.1.0과 같음 | 159 | - | - | - |

patches.json 428건 중 나머지 2건은 `RAGFlow-MCP-LIG/src`의 파일이며 C다. "기록 없음"은 LIG-UI에서 복사하는 브랜드 파일 16개와 실행 권한만 다른 2개다.
`RAGFlow/` 밖의 LIG-*, RAGFlow-MCP-LIG, 루트 문서와 CI는 모두 C다.

### 최종 결정

| 묶음 | 결정 | 결과 |
|---|---|---|
| Q1 임베딩 모델 전환·색인 세대 | 삭제, 업스트림 동작을 따름 | lig에서 삭제. 섞인 파일은 Q1 부분만 되돌림 |
| Q2 PDF 암호 처리 | B | PDF 엔진, 암호 저장, 입력 화면 순서로 improve에 커밋 |
| Q3 Office 문서 암호 해제 | Office는 B, HWP/HWPX는 C | `hancom.go`와 그 시험은 lig에만 있음 |
| Q4 PaddleOCR HTTP 드라이버 | 범용은 B, AIS는 C | `WithProviderMetadataOnly`(Q9)도 함께 B |
| Q5 웹 요청 계층 통합·오류 처리 | B | 작은 커밋 여러 개로 나눔. `umi-request` 제거 포함 |
| Q6 한국어 템플릿·번역 | 번역은 B, LIG 기능 문구는 C | `ko.ts`, `en.ts`에 LIG 문구만 차이로 남음 |
| Q7 Jest 설정 | B | |
| Q8 재전달 상한 | C | improve는 업스트림의 `TaskMaxDeliver`를 씀 |
| Q9 업로드 크기 무제한 | C | |
| N1, N2, N3 | 복원 | CRLF 파일 4개는 루트 `.gitattributes`의 `-text`로 보호 |

### 처음 분류에서 바로잡은 것

- `chat_pipeline.go`, `bootstrap/args.go`, `document_run_test.go`는 C가 아니라 Q1이어서 복원했다.
- `service/chunk`의 시험 12개와 `dataset/metadata_config_test.go`는 Q1이 아니라 팀 권한 시험(C5)이어서 남겼다. `tenant_model_instance_test.go`는 C6, `retry.go`는 Q8이다.
- `ingestion/component`의 시험 7개와 PaddleOCR 인스턴스를 정확히 고르는 코드는 C1이 아니라 Q2·Q4여서 improve로 옮겼다.
- `pdf_parser_common.go`의 변경은 개인 PC OCR만 써서 C1로 남겼다.

### Q1 삭제로 없어진 기능

- 그림자 색인을 이용한 모델 전환과 진행률·취소, 전환 중 쓰기 대기
- 사용 중인 모델의 변경·삭제 차단
- 주인 없는 청크 테이블 조회·삭제 명령, 데이터셋을 지울 때 모든 색인 세대 삭제
- 같은 묶음의 작은 수정: 모델 제공자 삭제·변경 트랜잭션, 생략된 `model_info`의 기존 모델 유지, 파일 이름 변경 트랜잭션, Infinity 삭제 실패 뒤 오류 처리, 설정 창 접근성·저장 중 비활성화

앞의 세 가지는 업스트림 동작을 따른다는 결정의 결과다. 작은 수정은 색인 세대와 무관하므로 필요하면 improve에 따로 이식할 수 있다.

`index_generation > 0`인 데이터셋은 올린 뒤 이전 테이블을 읽으므로 문서를 다시 처리해야 한다. 올리기 전 확인 질의는 `../../LIG-Release/SERVER.ko.md`에 있다.

### improve와 lig의 문서 암호 정렬

문서 암호는 `improve`와 `lig` 모두 `document_secret` 테이블과 `DOCUMENT_PASSWORD_KEY*` 설정으로 정렬했다. 기존 LIG 배포의 `lig_document_secret` 테이블과 `LIG_DOCUMENT_PASSWORD_*`·`LIG_PDF_PASSWORD_KEY` 환경변수, 옛 암호문 형식(`v1`~`v4`)·`parser_config` 기록 호환은 `RAGFlow/internal/documentsecret/legacy.go`와 `RAGFlow/internal/migration/lig_schema.go`에 격리해, `--migrate` 시 `lig_document_secret`을 `document_secret`으로 자동 복사하고 옛 키·형식을 손실 없이 복호화한다.

## improve의 커밋

업스트림 PR 이식분(다시 PR을 올리지 않는다): #24395(OIDC, `../../LIG-Deployment/upstream-pr-24395.json`)와 `upstream-prs.json`의 18건. 18건 중 16건은 업스트림에 병합됐고 #24435, #23330은 기록 시점에 열려 있었다.

- #23650, #20958은 LIG 이식본이 LIG 인코더와 재전달 정책에 의존해 업스트림 원본 커밋을 사용했다. 그래서 improve에는 업스트림의 재전달 상한이 있고 lig에는 없다.
- #23330의 `LIG_QWEN_QUERY_INSTRUCTION` 설정은 improve에서 뺐다.

자체 개선(PR 후보):

| 커밋 제목 | `upstream/main`(74473e963)에 바로 적용 |
|---|---|
| fix(build): mark build_ee.sh and docker/migration.sh executable | 가능 |
| fix(models): bind embeddings to their inputs and skip undefined async routing | 가능 |
| fix(web): keep long team member lists scrollable | 충돌 있음 |
| fix(handler): clear the write deadline for long model-backed requests | 충돌 있음 |
| fix(web): validate dataflow results and open the selected timeline step | 충돌 있음 |
| feat(web): translate control labels that were fixed in English | 충돌 많음. 화면별로 나눠야 함 |

최종 결정으로 추가한 커밋(제목 기준):

- `perf(pdf): reuse open PDFium documents and open encrypted PDFs in memory`
- `feat(document): store document passwords and parse password-protected PDFs`
- `feat(document): decrypt password-protected Office documents in memory`
- `feat(i18n): complete the Korean translation of templates and settings`
- `feat(models): support configurable PaddleOCR HTTP endpoints`
- `test(web): transform ESM packages and hoist mocks after TypeScript stripping`
- `fix(web): keep LaTeX rows and escaped equations when rendering answers`
- `fix(web): correct nested forms and agent log rendering`
- `fix(web): cancel stale document previews and show load failures`
- `fix(web): bind requests and the model cache to the signed-in session`
- `feat(web): ask for the password of protected documents`
- `feat(web): distinguish loading, failure and empty states`
- `refactor(web): remove unused parameters and tighten types`
- `refactor(web): send every request through the axios client`
- `chore: remove a tokenizer library committed by mistake`
- `fix(models): select the exact PaddleOCR instance for PDF parsing`
- `fix(web): fall back to the English title when searching templates`
- `test(handler): cover dataset search past the server write timeout`
- `fix(web): format GPUStack token counts when no page language is set`

`chore: remove a tokenizer library committed by mistake`는 앞 커밋에 잘못 들어간 로컬 빌드 산출물(2.3MB)을 지운다. 이력을 고치지 않는 원칙에 따라 새 커밋으로 지웠다.

## 검증

2026-12-31에 WSL에서 확인했다.

- Go: improve와 lig 모두 `go vet`(CGO 포함, `cmd`와 `internal`)을 통과했다. 단위 테스트는 lig 162개 패키지가 모두 통과했다. improve는 전체 실행에서 `ingestion/component`만 실패해 고친 뒤 그 패키지와 `handler`를 다시 돌려 통과했다. N2로 복원한 비교 시험도 여기에 포함된다.
- 타입 검사: 오류가 base 69건, improve 10건, lig 10건이다. improve와 lig에서 새로 생긴 오류 파일은 없다.
- Jest: 전부 통과하지는 않는다. 실패한 시험은 base 50건(24개 모음), improve 50건(24개 모음), lig 70건(27개 모음)이었다. 그 뒤 improve와 lig에서 각각 12건을 고치고 해당 시험만 다시 돌렸다. improve와 lig에 남은 실패는 base나 이번 결정을 반영하기 전 브랜치에서도 실패하던 것이다.
- 기록: 공식 v1.1.0에 patches.json과 overlay를 적용한 결과가 `RAGFlow/`와 같다.
- 번역 키: 한국어 누락 0건. 배포 계약 테스트 18건 중 15건 통과, 3건은 환경이 없어 건너뜀.
- improve에 LIG 이름·설정·AIS·HWP 코드가 새로 들어가지 않았고, 두 브랜치 모두 v1.1.0 대비 추가된 코드에 Q1 식별자가 없다.
- 하지 않은 것: 웹·서버·Docker 전체 빌드, 실제 MySQL·Infinity·OCR 서버, 브라우저 확인, 기존 DB의 업그레이드.
