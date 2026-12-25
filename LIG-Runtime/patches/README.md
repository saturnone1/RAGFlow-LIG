# Runtime patch ownership

공식 RAGFlow v0.27.2 소스는 `RAGFlow/`에 원본 그대로 보관합니다. 컨테이너 빌드에서만 `manifest.json`의 원본 SHA-256과 결과 SHA-256을 검증한 뒤 LIG 변경을 적용합니다. 전체 파일 검증이 완료되기 전에는 어떤 파일도 수정하지 않습니다.

`changes.patch`는 같은 변경의 코드 검토용 unified diff입니다. 실제 빌드는 `manifest.json`의 줄 단위 변경을 사용하며 임의 버전이나 이미 변경된 파일에는 적용하지 않습니다.

설정 전파는 공유 DB 트랜잭션과 암호 문서 설정 보존을 포함합니다. 폐쇄망 팀 멤버 추가는 등록된 활성 계정만 허용하고 소유자 권한과 중복 등록 잠금을 유지합니다. Python 작업기 상태 검사는 Redis heartbeat 갱신 이후 기록된 로컬 heartbeat의 신선도까지 확인합니다.

개인 OCR 장치가 꺼졌거나 연결이 끊기면 해당 작업은 실패 처리하지 않고 Redis pending에 남겨 실행 슬롯을 반환합니다. 기본 재인계 간격은 `TASK_PENDING_CLAIM_IDLE_SECONDS=300`초이며, 원래 task ID를 이용한 동일 OCR job 재접속으로 중복 제출을 방지합니다. 문서 취소는 기존 취소 경로를 유지합니다.

재임베딩은 데이터셋별 한 배치씩 순환하며 기존 검색을 유지합니다. 전환된 과거 색인은 `LIG_INDEX_RETIRE_GRACE_SECONDS`(기본 600초) 이후 검색 reader lease가 없을 때만 삭제합니다. 이 유예시간은 처리량/자원 상한이 아니며, 여러 API Pod의 검색도 공유 Redis lease로 보호합니다. 현재 색인과 전환 원본은 삭제하지 않습니다.

패치를 변경할 때는 임시 업스트림 복사본에 적용·수정한 뒤 `python LIG-Runtime/refresh-patches.py <임시 경로>`로 검토용 diff와 해시 명세를 함께 갱신합니다. 원본 `RAGFlow/`는 수정하지 않습니다. 모델 추론 없는 동시 사용자 검증은 `LIG-Runtime/tests/multiuser/`를 사용합니다.
