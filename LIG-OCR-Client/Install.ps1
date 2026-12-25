[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('deepdoc','paddleocr-vl')][string]$Engine,
    [Parameter(Mandatory)][string]$ClientIP,
    [string]$ServerIP,
    [switch]$DeepDocGPU,
    [int]$Workers = 1
)
$ErrorActionPreference = 'Stop'
if ($Workers -lt 1) { throw 'Workers는 1 이상이어야 합니다.' }
$parsed = $null
if (-not [Net.IPAddress]::TryParse($ClientIP,[ref]$parsed) -or $parsed.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetwork -or [Net.IPAddress]::IsLoopback($parsed) -or $parsed.Equals([Net.IPAddress]::Any)) { throw '클라이언트의 LAN 고정 IPv4 주소를 입력하십시오.' }
if ($ServerIP) {
    $serverAddress = $null
    if (-not [Net.IPAddress]::TryParse($ServerIP,[ref]$serverAddress)) { throw 'ServerIP는 실제 RAGFlow 서버 IP여야 합니다.' }
    if ($env:OS -ne 'Windows_NT') { throw 'ServerIP 방화벽 자동 설정은 Windows 전용입니다. Linux 방화벽은 별도로 설정하십시오.' }
    $principal=New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'ServerIP 방화벽 설정은 관리자 PowerShell에서 실행하십시오.' }
}
if ($DeepDocGPU -and $Engine -ne 'deepdoc') { throw 'DeepDocGPU는 DeepDOC 전용입니다. PaddleOCR-VL은 기본적으로 GPU를 사용합니다.' }
$image = if ($DeepDocGPU) { 'lig/ocr-client-gpu:v0.27.2-2' } else { 'lig/ocr-client:v0.27.2-2' }
function Invoke-Docker([string[]]$Arguments) { & docker @Arguments; if ($LASTEXITCODE -ne 0) { throw 'Docker 명령 실패. Docker Desktop/이미지 반입 상태를 확인하십시오.' } }
Invoke-Docker @('image','inspect',$image,'--format','{{.Id}}')
if($Engine -eq 'paddleocr-vl'){
    foreach($requiredImage in @('lig/paddleocr-vl-vlm:1.6-2','lig/paddleocr-vl-pipeline-cpu:1.6-1')){
        Invoke-Docker @('image','inspect',$requiredImage,'--format','{{.Id}}')
    }
}
$state = Join-Path $PSScriptRoot 'state'
$null = New-Item -ItemType Directory -Force -Path $state
# Windows 프로필 안에서도 다른 일반 계정이 개인키/토큰을 읽지 못하게 합니다.
if ($env:OS -eq 'Windows_NT') {
    $account = [Security.Principal.WindowsIdentity]::GetCurrent().Name
    & icacls $state '/reset' | Out-Null
    if($LASTEXITCODE -ne 0){throw '장치 폴더 ACL 초기화 실패'}
    & icacls $state '/inheritance:r' '/grant:r' "${account}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' | Out-Null
    if($LASTEXITCODE -ne 0){throw '장치 폴더 ACL 설정 실패'}
    foreach($name in @('tls.crt','tls.key','device.token')){
        $secretPath=Join-Path $state $name
        if(Test-Path -LiteralPath $secretPath){
            & icacls $secretPath '/reset' | Out-Null
            if($LASTEXITCODE -ne 0){throw '장치 비밀 파일 ACL 초기화 실패'}
        }
    }
}
$stateFiles=@('tls.crt','tls.key','device.token')
$present=@($stateFiles | Where-Object {Test-Path -LiteralPath (Join-Path $state $_)})
if($present.Count -gt 0 -and $present.Count -ne 3){throw 'state의 인증서·개인키·토큰 일부가 누락되었습니다. 기존 파일은 덮어쓰지 않습니다. 백업 후 새 state로 재설치하십시오.'}
$certArguments=@('run','--rm','--mount',"type=bind,source=$state,target=/state",'--entrypoint','/ragflow/.venv/bin/python',$image,'/opt/lig-ocr-client/certificates.py','--host',$ClientIP)
if($present.Count -eq 0){Invoke-Docker $certArguments}
Invoke-Docker ($certArguments+@('--validate'))
$envPath=Join-Path $PSScriptRoot '.env'
$identitySeed=if($env:OS -eq 'Windows_NT'){[Security.Principal.WindowsIdentity]::GetCurrent().User.Value}else{[Environment]::UserName}
$hashAlgorithm=[Security.Cryptography.SHA256]::Create()
try{$projectHash=([BitConverter]::ToString($hashAlgorithm.ComputeHash([Text.Encoding]::UTF8.GetBytes($identitySeed+'|'+[IO.Path]::GetFullPath($PSScriptRoot))))).Replace('-','').ToLowerInvariant().Substring(0,12)}finally{$hashAlgorithm.Dispose()}
$projectName='lig-private-ocr-'+$projectHash
$existingSettings=@()
if(Test-Path -LiteralPath $envPath){$existingSettings=@(Get-Content -LiteralPath $envPath | Where-Object {$_ -notmatch '^(OCR_ENGINE|OCR_CLIENT_IMAGE|OCR_DEEPDOC_GPU|OCR_CLIENT_IP|OCR_PROJECT_NAME)='})}
if($PSBoundParameters.ContainsKey('Workers')){$existingSettings=@($existingSettings | Where-Object {$_ -notmatch '^OCR_WORKERS='})}
$settings = @("OCR_ENGINE=$Engine","OCR_CLIENT_IMAGE=$image","OCR_CLIENT_IP=$ClientIP","OCR_PROJECT_NAME=$projectName","OCR_DEEPDOC_GPU=$(([bool]$DeepDocGPU).ToString().ToLowerInvariant())")+$existingSettings
if(-not ($settings | Where-Object {$_ -match '^OCR_WORKERS='})){$settings+="OCR_WORKERS=$Workers"}
if(-not ($settings | Where-Object {$_ -match '^OCR_BIND_IP='})){$settings+='OCR_BIND_IP=0.0.0.0'}
[IO.File]::WriteAllLines((Join-Path $PSScriptRoot '.env'), $settings, (New-Object Text.UTF8Encoding($false)))
$compose = @('compose','--project-name',$projectName,'--project-directory',$PSScriptRoot,'-f',(Join-Path $PSScriptRoot 'compose.yml'))
if ($DeepDocGPU) { $compose += @('-f',(Join-Path $PSScriptRoot 'compose.gpu.yml')) }
# 이 프로젝트의 OCR만 교체합니다. RAGFlow/다른 Docker 프로젝트와 볼륨은 건드리지 않습니다.
Invoke-Docker ($compose + @('--profile','paddleocr-vl','down'))
$profile = if ($Engine -eq 'paddleocr-vl') { @('--profile','paddleocr-vl') } else { @() }
Invoke-Docker ($compose + $profile + @('up','-d'))
if ($ServerIP) {
    $ruleName = 'LIG-Private-OCR-42320'
    $existing = Get-NetFirewallRule -Name $ruleName -ErrorAction SilentlyContinue
    if ($existing) { $existing | Remove-NetFirewallRule }
    $null = New-NetFirewallRule -Name $ruleName -DisplayName 'LIG 개인 OCR - 지정 RAGFlow 서버만' -Direction Inbound -Protocol TCP -LocalPort 42320 -RemoteAddress $ServerIP -Action Allow
}
Write-Host 'OCR 시작 요청 완료. 모델 준비 후 Register.ps1로 본인 계정에 등록하십시오.'
Write-Host 'IP가 바뀌면 새 state 디렉터리에 인증서를 재발급하고 장치를 재등록해야 합니다.'
