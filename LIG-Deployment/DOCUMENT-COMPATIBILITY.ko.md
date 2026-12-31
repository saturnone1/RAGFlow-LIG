# 문서 호환성 및 암호 키 운영

> 현재(v1.1.0 Go 서버) 지원 범위: 파일 열기 암호가 있는 PDF, Office(OOXML Agile/Standard, 레거시 DOC·XLS RC4), HWPX는 문서 암호 저장소(`documentsecret`)에 저장한 암호로 파싱 직전에 메모리에서 해제·변환하고, 일반 HWP 5는 텍스트로 변환합니다(`internal/documentcrypt`). 업로드 전 확장자·청킹 방식 조합 검사는 이식하지 않았습니다. v1.1.0 업로드는 확장자를 파일 형식으로 판정해 기본 파서를 자동 선택하며, 지원하지 않는 형식은 업로드에서 거부됩니다. 아래 표는 v0.27.2 내장 청킹 방식의 참고 계약입니다.

이 문서는 LIG RAGFlow v0.27.2 오버레이의 실제 업로드·청킹 계약을 설명합니다. 업로드 API는 파일을 저장하기 전에 확장자와 청킹 방식의 조합을 검사하며, 실패 응답과 웹 화면에 사용할 수 있는 방식 또는 변환 형식을 함께 표시합니다. 확장자만 허용된다고 청킹 품질까지 보장되는 것은 아니므로 실제 문서 표본으로 결과를 검수해야 합니다.

아래 표는 내장 청킹 방식의 계약입니다. 사용자 정의 ingestion pipeline은 자체 파일 단계의 suffix 계약을 사용하므로 이 표로 선제 차단하지 않습니다.

## 청킹 방식별 확장자

| 청킹 방식 | 직접 처리하는 확장자 |
| --- | --- |
| `naive`, `knowledge_graph` | `doc`, `docx`, `pdf`, `csv`, `xls`, `xlsx`, `html`, `htm`, `epub`, `json`, `jsonl`, `ldjson`, `txt`, `md`, `markdown`, `mdx`, `py`, `js`, `java`, `c`, `cpp`, `h`, `php`, `go`, `ts`, `sh`, `cs`, `kt`, `sql` |
| `book` | `doc`, `docx`, `pdf`, `txt`, `htm`, `html` |
| `laws` | `doc`, `docx`, `pdf`, `txt`, `md`, `markdown`, `mdx`, `htm`, `html` |
| `manual` | `doc`, `docx`, `pdf` |
| `paper` | `pdf` |
| `presentation` | `ppt`, `pptx`, `pdf` |
| `table` | `xls`, `xlsx`, `txt`, `csv` |
| `qa` | `xls`, `xlsx`, `txt`, `csv`, `pdf`, `md`, `markdown`, `mdx`, `docx` |
| `one` | `doc`, `docx`, `pdf`, `xls`, `xlsx`, `txt`, `md`, `markdown`, `mdx`, `htm`, `html` |
| `resume` | `pdf`, `docx`, `txt` |
| `tag` | `xls`, `xlsx`, `txt`, `csv` |
| `email` | `eml` |
| `picture` | `jpg`, `jpeg`, `png`, `tif`, `gif`, `webp`, `avif`, `apng`, `ico`, `icon`, `pcx`, `tga`, `psd`, `mp4`, `mov`, `avi`, `flv`, `mpeg`, `mpg`, `webm`, `wmv`, `3gp`, `3gpp`, `mkv` |
| `audio` | `da`, `wave`, `wav`, `mp3`, `aac`, `flac`, `ogg`, `aiff`, `au`, `midi`, `wma`, `realaudio`, `vqf`, `oggvorbis`, `ape` |

HWP 5와 HWPX는 `.hwp`/`.hwpx` 확장자가 텍스트 형식(`txt`)으로 판정되며, 파서 단계에서 UTF-8 텍스트로 변환한 뒤 `naive`(일반) 방식으로 처리합니다. PPT/PPTX, 이미지·영상, 음성, EML은 업로드 시 각각 `presentation`, `picture`, `audio`, `email` 방식으로 자동 선택됩니다.

현재 업로드 형식 목록에 있더라도 실제 파서가 없는 `msg`, `rtf`, `wps`, `pages`, `numbers`, `key`, `yml`, `yaml`, `xml`, `ini`, `hlp` 등은 사전검증에서 거부하고 EML, DOCX, PDF, XLSX, CSV, PPTX, TXT 또는 Markdown 변환을 안내합니다. 파일 확장자를 바꾸는 것만으로는 변환되지 않습니다.

## 파일 열기 암호와 제외 범위

문서 목록의 암호 버튼(PDF, DOC/DOCX, XLS/XLSX, PPT/PPTX, HWP/HWPX에 표시)으로 파일 열기 암호를 저장합니다. 암호는 AES-256-GCM으로 봉인해 `document_secret`에 저장하며(이전 `lig_document_secret` 기록은 `--migrate` 시 자동 복사 및 호환 복호화) API 응답에는 돌려주지 않습니다. 원본 파일은 바꾸지 않고, 파싱할 때만 메모리에서 복호화합니다(임시 파일·복호화본 캐시 없음). 암호가 없는 문서는 암호 저장소를 읽지 않습니다. 업로드 직후 암호 입력 안내(`pdf_status`)는 PDF에만 있고, 다른 형식은 파싱이 암호 필요·암호 불일치 오류로 실패하면 암호 버튼으로 저장한 뒤 다시 파싱하십시오.

파싱 실패 사유는 구분해 표시합니다: 암호 필요, 암호 불일치, 손상/형식 불일치, 미지원 보호 방식. 오류 메시지에는 암호가 들어가지 않습니다.

지원: OOXML(DOCX/XLSX/PPTX) Agile(SHA-1/256/384/512, AES-128/192/256, 무결성 HMAC 검증)과 ECMA-376 Standard(AES-128/192/256), 레거시 DOC·XLS의 RC4와 RC4 CryptoAPI(40~128비트), HWPX 암호(AES-256-CBC, PBKDF2), 암호 없는 HWP 5 텍스트 변환.

다음 항목은 지원하지 않으며 명확한 오류로 거절합니다.

- 암호화된 바이너리 HWP: 검증된 공개 복호화 경로가 없으므로 HWPX 또는 DOCX로 다시 저장
- HWP 배포용 문서·인증서 암호 HWP, Office 편집·시트 보호: 파일 열기 암호가 아닌 사용 권한 제한 또는 인증서 방식
- 소유자 암호가 없는 PDF 권한 제한: 제한을 우회하지 않으며, 올바른 소유자(권한) 암호를 입력한 경우에만 처리
- Microsoft IRM/MIP/AIP, FASOO DRM 등 계정·인증서·권한 서버 기반 보호
- 레거시 PPT 암호(RC4 CryptoAPI)와 XOR 난독화 DOC/XLS: PPTX/DOCX/XLSX로 다시 저장

실제 회사 문서(암호 Office·HWP)로는 아직 검증하지 않았습니다. 검증에 쓴 것은 공개 MIT 샘플(msoffcrypto-tool)과 합성 문서입니다.

HWP/HWPX 변환은 문단, 표, 각주·미주·머리말·꼬리말 텍스트와 포함 객체의 경로 목록을 보존합니다. 글꼴·정밀 배치·도형·수식의 시각적 의미, 변경 추적, 매크로, 포함 파일 본문과 이미지 OCR은 보존하지 않습니다. 이러한 요소가 검색 근거라면 PDF로 내보내거나 별도 OCR/VLM 경로를 사용하십시오.

악성 또는 손상 문서의 자원 고갈을 줄이기 위해 HWPX ZIP 항목 수·개별/전체 확장 크기·XML 크기/요소 수·암호화 항목 수·PBKDF 반복량·경로 중복을 제한하고, HWP 입력 크기·OLE 스트림 수·본문 섹션 수·레코드 수·확장 본문 크기를 제한합니다. 현재 상한은 운영 안전장치이며 정상 문서가 거부되면 임의로 해제하지 말고 문서 구조와 실제 메모리 사용량을 먼저 확인하십시오.

## 암호 키 회전

키 회전 또는 기존 키 승계에만 필요한 선택 설정입니다. 새 설치에서는 `DOCUMENT_PASSWORD_KEY`를 비워 두면(이전 `LIG_DOCUMENT_PASSWORD_KEY*`도 호환 지원) 서버가 Kvrocks 공통 비밀에서 키를 파생하며, 설정되어 있으면 항상 그 키를 우선 사용합니다. 키 없이 운영 중인 설치에 새 키를 지정하면 기존 기록을 읽지 못하므로 회전은 키를 이미 지정한 설치에서만 하십시오. `.env.secret`의 다음 세 값을 모든 RAGFlow API/작업자 노드에 동일하게 배포합니다.

```dotenv
DOCUMENT_PASSWORD_KEY=<base64 32-byte active key>
DOCUMENT_PASSWORD_KEY_ID=primary
DOCUMENT_PASSWORD_PREVIOUS_KEYS=
```

키 값은 Git, 진단 파일, 에어갭 이미지/번들에 넣지 말고 별도 암호화 백업에 보관합니다.

키 회전: 새 32바이트 base64 키를 만들어 `DOCUMENT_PASSWORD_KEY`와 새 `DOCUMENT_PASSWORD_KEY_ID`로 지정하고, 기존 키는 `DOCUMENT_PASSWORD_PREVIOUS_KEYS=<이전ID>:<이전키>` 로 옮긴 뒤 `.\lig-ragflow.ps1 start`로 서버를 재시작합니다. v1.1.0 Go 서버는 이전 키 목록의 키로도 저장된 문서 암호를 복호화하므로 이전 키를 계속 보관해야 하며, 이전 키를 지우기 전에 저장된 모든 암호가 새 키로 다시 저장됐는지 확인하는 재암호화 도구는 없습니다(v0.27.2 Python 도구는 제거됨). 다중 서버에서는 모든 노드에 새 활성 키와 이전 키를 먼저 배포한 뒤 재시작하십시오.

복구할 때는 서비스와 DB 쓰기를 중지하고 Docker 데이터/DB 백업과 같은 시점의 `.env.secret`을 함께 복원합니다. 키 회전 직전 자동 백업은 `LIG-Deployment\.env.secret.<UTC 시각>.bak`이며 Git에서 제외됩니다. DB만 이전 시점으로 복구하거나 `.env.secret`만 되돌리면 일부 문서 토큰의 키 ID가 맞지 않을 수 있으므로, 현재 키와 필요한 이전 키를 모두 넣은 뒤 `audit`이 0이 될 때까지 재봉인하십시오.
