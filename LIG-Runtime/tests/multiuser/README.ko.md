# 모델 추론 없는 동시 사용자 검증

이 Compose는 `lig-multiuser-review` 전용 DB·Redis·MinIO·Infinity와 서버를 생성합니다. 기존 운영 컨테이너/볼륨에 연결하지 않습니다. `mock-embedding`은 문자열을 해시한 숫자 배열만 반환하며 모델 가중치를 읽지 않습니다.

1. `lig/ragflow-ui:v0.27.2-lig.20261111` 이미지를 준비합니다(빌드 정의 LIG-UI/Dockerfile은 삭제됐으므로 태그 `archive/ragflow-v0.27.2-9a3c29a`에서 복구).
2. `docker compose -f LIG-Runtime/tests/multiuser/compose.yaml up -d`
3. 서버 준비 후 `docker compose -f LIG-Runtime/tests/multiuser/compose.yaml exec -T api /ragflow/.venv/bin/python /tests/run.py`. 기존 테스트 계정으로 부하를 다시 확인할 때는 끝에 `--load-only`를 추가합니다.
4. UI 확인 주소: `http://127.0.0.1:42380`. 테스트 계정은 `isolated-0@example.com`부터 `isolated-5@example.com`, 비밀번호는 `isolated-ui-only-20261111`입니다. 외부에 노출하지 마십시오.
5. 검증 후 `docker compose -f LIG-Runtime/tests/multiuser/compose.yaml down -v`로 이 테스트 프로젝트만 제거합니다.

6개 계정, 12개 동시 요청, 개인/팀 조회·소유자 전용 수정 권한·모델 목록·동시 저장·MCP 동시 요청과 다른 계정 세션 재사용을 검사합니다. 실제 모델 품질이나 회사 네트워크 성능을 측정하는 테스트는 아닙니다.

`/tests/ingestion.py`는 두 사용자의 동시 문서 처리·재임베딩·기존 검색 유지·reader lease로 보호한 과거 색인 정리를 확인합니다. `/tests/offline.py`는 OCR 대기 작업 4개가 있어도 다른 사용자 문서가 완료되고 장치 복귀 후 자동 재인계되는지 확인합니다. OCR fixture의 공개 인증서만 `docker compose cp mock-ocr:/tmp/ocr-state/tls.crt <임시 인증서 경로>`로 복사한 뒤 `docker compose cp <임시 인증서 경로> api:/tmp/mock-ocr-public.crt`로 전달해야 합니다. 이 fixture는 실제 OCR을 실행하지 않습니다. 모든 명령은 이 문서의 Compose 파일을 `-f`로 지정하여 실행합니다.

OCR 대기는 Redis pending으로 보존되어 실행 슬롯을 반환하며, 기존 `TASK_PENDING_CLAIM_IDLE_SECONDS`(기본 300초) 경과 후 재시도합니다. 재시도는 문서 취소를 존중하고 실패 횟수로 계산하지 않습니다. 접수 응답이 유실되어도 task/PDF별 동일 job ID를 사용하므로 중복 OCR을 제출하지 않습니다.

재임베딩은 데이터셋당 한 배치씩 순환합니다. 과거 색인은 기본 600초의 전환 유예시간과 진행 중인 검색의 공유 reader lease가 모두 종료된 뒤 정리합니다. `LIG_INDEX_RETIRE_GRACE_SECONDS`로 유예시간을 변경할 수 있으며 CPU·RAM·작업 수 상한이 아닙니다. 중단된 검색 프로세스의 lease는 자동 만료됩니다.
