# 본인 PC 전용 OCR 클라이언트

본인 PC에서 서버로 접속해 개인 OCR 작업을 가져와 처리합니다. 이미지는 서버와 같은 Go 바이너리(`ragflow_server --personal-ocr`)이며 CPU 전용입니다. 클라이언트가 서버로 먼저 접속하는 pull 방식(protocol 2)이므로 PC에서 열어야 하는 수신 포트나 방화벽 규칙이 없습니다.

- 이미지: `lig/ocr-client:v1.1.0-lig.1` (`lig/ragflow:v1.1.0-lig.4` 기반)
- 인증: 서버 UI에서 발급한 본인 개인 API 키. 서버 인증서는 검증하지 않으므로 인증서 신뢰 설정이 필요 없습니다.
- 엔진: `deepdoc`(기본, 이미지 내장 모델) 또는 `paddleocr-vl`.

## 1. 사전 준비와 이미지 반입

이미지 빌드는 `lig/ragflow:v1.1.0-lig.4`이 있는 PC에서 `Build.ps1`로 하고, 오프라인 PC에는 `Export.ps1` 결과 폴더를 옮겨 `Import.ps1`로 반입합니다.

## 2. 설치

```powershell
# 서버 주소는 origin만 허용합니다(경로·쿼리·사용자 정보 불가).
.\Install.ps1 -ServerUrl https://ragflow.example.internal -ApiKeyFile .\my.key
# 사내 DNS가 없으면 hosts 대신 컨테이너에 주소를 지정합니다.
.\Install.ps1 -ServerUrl https://ragflow.example.internal -ServerIP 10.0.0.10 -ApiKeyFile .\my.key
# PaddleOCR-VL 사용
.\Install.ps1 -Engine paddleocr-vl -ApiKeyFile .\my.key
```

`Install.ps1`은 `state/api.key`, `.env`, `state/client.json`을 만들고 이 폴더의 Compose 프로젝트만 다시 시작합니다. 이미 키가 있으면 `-ReplaceApiKey` 없이는 바꾸지 않습니다. 이전 버전에서 만든 Windows 방화벽 규칙 `LIG-Private-OCR-42320`은 더 이상 필요 없으므로 관리자 권한으로 직접 삭제하십시오.

## 3. UI에서 선택

서버에 로그인해 본인 계정의 OCR 장치가 표시되는지 확인하고, 데이터셋의 OCR 엔진으로 선택합니다. 장치는 클라이언트가 `/v1/client_ocr/devices`에 스스로 등록합니다.

## 운영

- 시작/정지: `Start.ps1`, `Stop.ps1`. 키나 `client.json`이 없으면 `Start.ps1`이 실패합니다.
- 동시 처리 수는 `-Workers`로 지정합니다.
- 계정·폴더별로 Compose 프로젝트가 분리됩니다.
- 설치 점검: `Test-Install.ps1`, `Test-Transfer.ps1`(docker 호출 없이 계약만 확인).

이미지 빌드와 실제 기동은 이 저장소 변경에서 검증하지 않았습니다.
