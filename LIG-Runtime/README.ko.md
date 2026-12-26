# LIG-Runtime

v1.1.0 서버는 Go 바이너리이며 어떤 v1.1.0 이미지에도 이 폴더의 Python 코드는 들어가지 않습니다. 서버 진입점·상태 확인·마이그레이션·OCR·키 처리는 공식 `entrypoint.sh`, `ragflow_server`, `LIG-Migration/v1.1.0/overlay`가 담당합니다.

남겨 둔 모듈은 Go에 대응 기능이 아직 없는 것입니다.

- `lig_runtime/document_password.py`: Office(OOXML/CFB) 암호 해제
- `lig_runtime/document_compatibility.py`: 확장자·파서 호환 표와 HWP/HWPX 텍스트 변환 경계
- `tests/test_document_compatibility.py`, `tests/test_legacy_office_fixtures.py`

Go로 옮겨지면 이 폴더를 삭제합니다. 기존 암호 키 재암호화 도구(`document_key_rotation`)는 Go에 이식되지 않았으므로 키 회전은 `PREVIOUS_KEYS` 방식만 지원합니다.
