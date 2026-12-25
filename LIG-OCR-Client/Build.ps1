[CmdletBinding()]
param([switch]$DeepDocGPU)
$ErrorActionPreference='Stop'
& docker image inspect lig/ragflow-ui:v0.27.2-4 --format '{{.Id}}'
if($LASTEXITCODE -ne 0){throw '먼저 저장소의 LIG-Deployment/lig-ragflow.ps1 build로 기본 UI 이미지를 준비하십시오.'}
if($DeepDocGPU){
    # 서버 GPU 배포는 시작하지 않고, 클라이언트용 CUDA 런타임 기반 이미지만 빌드합니다.
    $root=Split-Path -Parent $PSScriptRoot
    & docker build -f (Join-Path $root 'LIG-UI/Dockerfile.gpu') -t lig/ragflow-ui-gpu:v0.27.2-3 $root
    if($LASTEXITCODE -ne 0){throw 'GPU 기반 이미지 빌드 실패'}
    & docker build --build-arg RUNTIME_IMAGE=lig/ragflow-ui-gpu:v0.27.2-3 -t lig/ocr-client-gpu:v0.27.2-2 $PSScriptRoot
}else{
    & docker build -t lig/ocr-client:v0.27.2-2 $PSScriptRoot
}
if($LASTEXITCODE -ne 0){throw 'OCR 클라이언트 이미지 빌드 실패'}
