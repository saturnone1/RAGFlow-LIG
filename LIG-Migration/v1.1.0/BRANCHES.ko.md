# 세 갈래 브랜치 구조 (항목 #432)

기준일 2026-12-30. 원격에는 올리지 않았다. 파일별 결과는 `branch-classification.tsv`에 있다.

## 브랜치

| 브랜치 | 내용 | 소스 위치 |
|---|---|---|
| `base/v1.1.0` | 공식 v1.1.0(`43ee1ef65`) 그대로. 커밋하지 않는다 | 저장소 루트 |
| `improve/v1.1.0` | base 위에 업스트림 PR 이식분과 자체 개선 | 저장소 루트 |
| `lig/v1.1.0` | 기존 `main` 전체 + improve를 부모로 연결 | `RAGFlow/` |

`main`은 공식 저장소와 공통 조상이 없고 소스가 `RAGFlow/` 아래에 있다. 그래서 `main`의 이력을 고치지 않고, 내용이 `main`과 같은 병합 커밋 하나로 improve를 연결했다. 백업 태그는 `backup/main-before-branch-split-20261230`이다.

확인 필요 항목은 아직 improve에 없고 lig에만 있다. 결정되면 improve로 옮긴다.

## 작업 순서

- 범용 수정은 `improve/v1.1.0`에 커밋한 뒤 lig로 병합한다: `git merge -X subtree=RAGFlow improve/v1.1.0`
- LIG 전용 수정은 `lig/v1.1.0`에만 커밋한다. lig에서 improve로는 병합하지 않는다.
- lig의 `RAGFlow/`가 바뀌면 이 디렉터리의 patches.json과 overlay도 다시 기록한다(README.ko.txt).
- 업스트림 PR은 `upstream/main`에서 `pr/<주제>` 브랜치를 만들고 improve의 커밋 하나를 `git cherry-pick`한다. improve를 통째로 올리지 않는다.
- 새 공식 버전이 나오면 `base/<버전>`, `improve/<버전>`을 새로 만든다. 업스트림에 들어간 커밋은 옮기지 않는다.

## 분류 결과

v1.1.0과 `RAGFlow/`의 차이는 748개 파일이다(내용 변경 722, 실행 권한만 26).

| 분류 | 파일 | 패치 | overlay | 기록 없음 |
|---|---:|---:|---:|---:|
| B. improve에 전부 있음 | 189 | 157 | 30 | 2 |
| B와 C가 섞임(B 부분만 improve) | 8 | 6 | 2 | 0 |
| B와 확인 필요가 섞임(B 부분만 improve) | 30 | 29 | 1 | 0 |
| C. LIG 전용 | 129 | 68 | 45 | 16 |
| 확인 필요 | 392 | 238 | 126 | 28 |
| 합계 | 748 | 498 | 204 | 46 |

patches.json 500건 중 나머지 2건은 `RAGFlow-MCP-LIG/src`의 파일이며 C다. overlay 204건은 모두 위 표에 있다. "기록 없음" 46개는 LIG-UI에서 복사하는 브랜드 파일 16개, 줄바꿈만 다른 4개, 실행 권한만 다른 26개다.
`RAGFlow/` 밖의 LIG-*, RAGFlow-MCP-LIG, 루트 문서와 CI는 모두 C다. A는 base 브랜치이며 변경 파일이 없다.

### LIG 전용(C)

| 묶음 | 파일 | 그중 B와 섞임 |
|---|---:|---:|
| C1 개인 PC OCR | 49 | 1 |
| C2 LIG 브랜드·폐쇄망 화면 | 40 | 2 |
| C3 한국어·서울 시간대 기본값 | 8 | 1 |
| C4 HWP/HWPX | 3 | 0 |
| C5 팀 읽기 전용 권한·직접 멤버 추가 | 12 | 1 |
| C6 LIG DB·배포 설정 | 25 | 3 |

### 확인 필요

| 묶음 | 파일 | 그중 B와 섞임 | 이유 | 제안 |
|---|---:|---:|---|---|
| Q1 임베딩 모델 전환·색인 세대 | 126 | 7 | 임베딩 모델 전환과 색인 세대 관리. 기능은 범용이나 DB 테이블·엔진·삭제 흐름까지 바꾼다. | 업스트림에 제안할 뜻이 있으면 B, 아니면 C |
| Q2 PDF 암호 처리 | 48 | 3 | PDF 암호 저장·해제와 PDF 엔진 변경. 범용이나 Q3, C4와 같은 파일(parser.go)을 쓴다. | B로 옮기되 Office·HWP 호출부를 먼저 분리 |
| Q3 Office 문서 암호 해제 | 12 | 0 | OOXML·레거시 Office 해제는 범용, 같은 패키지의 hancom.go는 HWP 전용. | Office 부분만 B, HWP는 C |
| Q4 PaddleOCR HTTP 드라이버 | 23 | 0 | 외부 PaddleOCR HTTP 서버용 드라이버와 설정 화면. 사내 서버 규격에 맞춘 것인지 코드만으로 알 수 없다. | 공개 PaddleOCR 규격이면 B |
| Q5 웹 요청 계층 통합·오류 처리 | 99 | 15 | request.ts를 next-request.ts로 통합하고 미리보기 취소·오류 표시를 고침. 범용이나 서로 의존해 한 번에 옮겨야 한다. | B(별도 작업으로 묶어서 이식) |
| Q6 한국어 템플릿·번역 | 42 | 2 | 업스트림 템플릿 JSON에 ko 문구 추가, 나머지 ko.ts·en.ts 문구. 지시의 "한국어는 LIG 전용"과 업스트림의 다국어 지원이 겹친다. | 번역은 B, LIG 기능 문구는 C |
| Q7 Jest 설정 | 5 | 0 | Jest 변환 설정과 umi-request 제거. Q5와 함께 움직인다. | Q5와 같은 쪽 |
| Q8 미완료 작업 재전달 상한 | 6 | 3 | 30회 뒤 재전달을 끝내는 LIG 방식. 업스트림 #20958은 자체 상한(TaskMaxDeliver)을 쓴다. 개인 OCR PC 대기 때문에 LIG는 상한을 두지 않는다. | C |
| Q9 업로드 크기 무제한 옵션 | 3 | 0 | 값 0이면 업로드 크기 제한을 끔. 범용이나 업스트림의 제한 정책과 반대다. | C, 원하면 B로 제안 |
| N1 줄바꿈만 다름 | 4 | 0 | 내용은 같고 줄바꿈만 CRLF/LF로 다름. | 의도한 변경이 아니면 원본으로 되돌림 |
| N2 업스트림 시험 자료 삭제 | 30 | 0 | 업스트림 비교 시험 자료와 시험이 빠짐. 이유가 문서에 없다. | 의도한 삭제가 아니면 되돌림 |
| N3 실행 권한만 빠짐 | 24 | 0 | 스크립트의 실행 권한(755)이 644로 바뀜. Windows에서 가져올 때 빠진 것으로 추정. | 되돌림. restart_ingestor.sh 등은 Linux에서 바로 실행되지 않는다 |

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

## 검증

- improve의 Go 변경 패키지는 `go vet`(CGO 끔, 테스트 코드 포함)을 통과했다. CGO가 필요한 PDF 엔진 코드는 컴파일하지 않았다.
- 단위 테스트는 base와 improve를 같은 PC에서 비교했다. improve에서만 실패한 테스트는 없다. `internal/entity/models`, `internal/service`, `internal/service/chunk`, `internal/handler`, `internal/ingestion/component`는 토크나이저 자료(cl100k_base)가 없어 base와 improve 모두 중간에 멈춘다. 앞의 네 패키지는 관련 테스트를 따로 골라 통과를 확인했고, `internal/ingestion/component`는 확인하지 못했다.
- 웹은 바뀐 TypeScript 파일의 문법과 import 경로만 확인했다. 타입 검사, Jest, 빌드는 하지 않았다.
- 전체 빌드와 Docker 빌드는 하지 않았다.
- 병합 연결 직후 lig의 파일 내용은 `main`과 완전히 같았다. 그 뒤 추가한 것은 이 문서와 TSV뿐이다.
- improve에 새 커밋이 생겼을 때 `-X subtree=RAGFlow` 병합이 `RAGFlow/` 아래에 충돌 없이 들어가는 것을 임시 커밋으로 확인했다.
- improve에 `LIG_`, LIG 브랜드, 사내 주소, LIG 전용 패키지 참조가 없다.
