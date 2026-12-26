# LIG-Runtime

v1.1.0 서버는 Go 바이너리이며 어떤 v1.1.0 이미지에도 이 폴더의 Python 코드는 들어가지 않습니다. 서버 진입점·상태 확인·마이그레이션·OCR·키 처리는 공식 `entrypoint.sh`, `ragflow_server`, `LIG-Migration/v1.1.0/overlay`가 담당합니다.

남겨 둔 모듈은 Go에 대응 기능이 아직 없는 것입니다.

- `lig_runtime/document_password.py`: Office(OOXML/CFB) 암호 해제
- `lig_runtime/document_compatibility.py`: 확장자·파서 호환 표와 HWP/HWPX 텍스트 변환 경계
- `tests/test_document_compatibility.py`, `tests/test_legacy_office_fixtures.py`

Go로 옮겨지면 이 폴더를 삭제합니다. 기존 암호 키 재암호화 도구(`document_key_rotation`)는 Go에 이식되지 않았으므로 키 회전은 `PREVIOUS_KEYS` 방식만 지원합니다.

## 이식 평가 (v1.1.0 Go 서버 기준)

- `document_password.py`(Office 암호 해제, HWP/HWPX 변환)와 `document_compatibility.py`는 업스트림 v1.1.0에 대응 기능이 없고, 이식하지 않았다. Office 암호 해제는 MS-OFFCRYPTO(Agile/Standard) 키 유도와 복호화를 Go로 새로 구현해야 하고(`go.mod`에는 CFB 읽기용 `mscfb`만 있으며 복호화 라이브러리는 없음), HWP는 OLE 레코드·압축 해제, HWPX는 ODF 매니페스트 기반 암호 해제와 텍스트 추출을 새로 만들어야 한다. 여기에 업로드 핸들러·파서 연결(공식 파일 패치)과 암호화 문서 픽스처가 필요하다. 변경량이 크고 보안 민감 코드라 실제 문서 표본 없이 이식하지 않는다.
- `document_key_rotation`(저장된 암호 재암호화)도 이식하지 않았다. v1.1.0 `documentsecret.Keyring`은 `LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS`의 이전 키로 기존 기록을 계속 복호화하므로 키 교체 때 데이터 손실이 없고, 이전 키를 폐기하려면 암호를 다시 저장하면 새 키로 다시 봉인된다. 재봉인 도구는 시작·마이그레이션 경로(공식 파일 패치)에 쓰기 작업을 넣어야 하고 다중 인스턴스에서 잘못된 이전 키 목록으로 실행하면 암호 기록을 잃을 수 있어 필요성 대비 위험이 크다.
