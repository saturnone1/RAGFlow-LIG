[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
& docker image inspect lig/ragflow-ui:v0.27.2-4 --format '{{.Id}}'
if($LASTEXITCODE -ne 0){throw '기본 UI 이미지 lig/ragflow-ui:v0.27.2-4가 없습니다. 저장소에는 이 이미지의 빌드 정의가 없습니다. 태그 archive/ragflow-v0.27.2-9a3c29a에서 만들거나 에어갭 번들 등으로 먼저 반입하십시오.'}
& docker build -t lig/ocr-client:v0.27.2-2 $PSScriptRoot
if($LASTEXITCODE -ne 0){throw 'OCR 클라이언트 이미지 빌드 실패'}
