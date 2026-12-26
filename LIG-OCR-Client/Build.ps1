[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$runtimeImage='lig/ragflow:v1.1.0-lig.3'
& docker image inspect $runtimeImage --format '{{.Id}}'
if($LASTEXITCODE -ne 0){throw "서버 이미지 $runtimeImage 가 없습니다. LIG-Deployment\lig-ragflow.ps1 ragflow-build 로 먼저 만들거나 에어갭 번들로 반입하십시오."}
& docker build --build-arg "RUNTIME_IMAGE=$runtimeImage" -t lig/ocr-client:v1.1.0-lig.1 $PSScriptRoot
if($LASTEXITCODE -ne 0){throw 'OCR 클라이언트 이미지 빌드 실패'}
