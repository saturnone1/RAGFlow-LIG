[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('deepdoc','paddleocr-vl')][string]$Engine,
    [string]$ServerUrl = 'https://ragflow.example.internal',
    [string]$ServerIP,
    [int]$Workers = 1,
    [string]$ApiKeyFile,
    [switch]$ReplaceApiKey
)
$ErrorActionPreference = 'Stop'
if ($Workers -lt 1) { throw 'Workers는 1 이상이어야 합니다.' }
$serverUri = [Uri]$ServerUrl
if (-not $serverUri.IsAbsoluteUri -or $serverUri.Scheme -notin @('http','https') -or $serverUri.UserInfo -or $serverUri.Query -or $serverUri.Fragment -or $serverUri.AbsolutePath -notin @('','/')) { throw '원격 서버의 HTTP/HTTPS 기본 주소만 입력하십시오. 사용자 정보·경로·쿼리는 허용하지 않습니다.' }
$extraHost = 'localhost:127.0.0.1'
if ($ServerIP) {
    $serverAddress = $null
    if (-not [Net.IPAddress]::TryParse($ServerIP,[ref]$serverAddress) -or $serverAddress.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetwork) { throw 'ServerIP는 실제 RAGFlow 서버의 IPv4 주소여야 합니다.' }
    $extraHost = "$($serverUri.DnsSafeHost):$ServerIP"
}
$image = 'lig/ocr-client:v1.1.0-lig.1'
function Invoke-Docker([string[]]$Arguments) { & docker @Arguments; if ($LASTEXITCODE -ne 0) { throw 'Docker 명령 실패. Docker Desktop/이미지 반입 상태를 확인하십시오.' } }
Invoke-Docker @('image','inspect',$image,'--format','{{.Id}}')
if($Engine -eq 'paddleocr-vl'){
    foreach($requiredImage in @('lig/paddleocr-vl-vlm:1.6-2','lig/paddleocr-vl-pipeline-cpu:1.6-1')){
        Invoke-Docker @('image','inspect',$requiredImage,'--format','{{.Id}}')
    }
}
$state = Join-Path $PSScriptRoot 'state'
$null = New-Item -ItemType Directory -Force -Path $state
# Windows 프로필 안에서도 다른 일반 계정이 API 키를 읽지 못하게 합니다.
if ($env:OS -eq 'Windows_NT') {
    $account = [Security.Principal.WindowsIdentity]::GetCurrent().Name
    & icacls $state '/reset' | Out-Null
    if($LASTEXITCODE -ne 0){throw '장치 폴더 ACL 초기화 실패'}
    & icacls $state '/inheritance:r' '/grant:r' "${account}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' | Out-Null
    if($LASTEXITCODE -ne 0){throw '장치 폴더 ACL 설정 실패'}
}
$keyPath = Join-Path $state 'api.key'
if ($ReplaceApiKey -or -not (Test-Path -LiteralPath $keyPath)) {
    if ($ApiKeyFile) {
        $key = (Get-Content -LiteralPath $ApiKeyFile -Raw -Encoding UTF8).Trim()
    } else {
        $secure = Read-Host '본인 RAGFlow 계정의 API 키 (관리자/타인 키 사용 금지)' -AsSecureString
        $pointer = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
        try { $key = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer).Trim() } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
    }
    if ($key -notmatch '^[\x21-\x7E]+$') { throw 'API 키는 공백 없는 출력 가능한 ASCII 한 토큰이어야 합니다.' }
    [IO.File]::WriteAllText($keyPath, $key, (New-Object Text.UTF8Encoding($false)))
    $key = $null
}
$envPath=Join-Path $PSScriptRoot '.env'
$identitySeed=if($env:OS -eq 'Windows_NT'){[Security.Principal.WindowsIdentity]::GetCurrent().User.Value}else{[Environment]::UserName}
$hashAlgorithm=[Security.Cryptography.SHA256]::Create()
try{$projectHash=([BitConverter]::ToString($hashAlgorithm.ComputeHash([Text.Encoding]::UTF8.GetBytes($identitySeed+'|'+[IO.Path]::GetFullPath($PSScriptRoot))))).Replace('-','').ToLowerInvariant().Substring(0,12)}finally{$hashAlgorithm.Dispose()}
$projectName='lig-private-ocr-'+$projectHash
$existingSettings=@()
if(Test-Path -LiteralPath $envPath){$existingSettings=@(Get-Content -LiteralPath $envPath | Where-Object {$_ -notmatch '^(OCR_ENGINE|OCR_CLIENT_IMAGE|OCR_PROJECT_NAME|OCR_EXTRA_HOST|OCR_CLIENT_IP|OCR_BIND_IP)='})}
if($PSBoundParameters.ContainsKey('Workers')){$existingSettings=@($existingSettings | Where-Object {$_ -notmatch '^OCR_WORKERS='})}
$settings = @("OCR_ENGINE=$Engine","OCR_CLIENT_IMAGE=$image","OCR_PROJECT_NAME=$projectName","OCR_EXTRA_HOST=$extraHost")+$existingSettings
if(-not ($settings | Where-Object {$_ -match '^OCR_WORKERS='})){$settings+="OCR_WORKERS=$Workers"}
[IO.File]::WriteAllLines($envPath, $settings, (New-Object Text.UTF8Encoding($false)))
$workerLine = @($settings | Where-Object {$_ -match '^OCR_WORKERS='})[-1]
$inferenceConcurrency = [int](($workerLine -split '=',2)[1])
if ($inferenceConcurrency -lt 1) { throw 'OCR_WORKERS는 1 이상이어야 합니다.' }
# 서버 바이너리(ragflow_server --personal-ocr)가 읽는 설정입니다. 알 수 없는 항목은 거부됩니다.
$client = [ordered]@{
    server_url = $serverUri.GetLeftPart([UriPartial]::Authority)
    api_key_file = '/state/api.key'
    engine = $Engine
    name = "$([Environment]::MachineName) $Engine"
    inference_concurrency = $inferenceConcurrency
}
if ($Engine -eq 'deepdoc') { $client.model_dir = '/ragflow/internal/rag/res/deepdoc' }
[IO.File]::WriteAllText((Join-Path $state 'client.json'), ($client | ConvertTo-Json), (New-Object Text.UTF8Encoding($false)))
$compose = @('compose','--project-name',$projectName,'--project-directory',$PSScriptRoot,'-f',(Join-Path $PSScriptRoot 'compose.yml'))
# 이 프로젝트의 OCR만 교체합니다. RAGFlow/다른 Docker 프로젝트와 볼륨은 건드리지 않습니다.
Invoke-Docker ($compose + @('--profile','paddleocr-vl','down'))
$profile = if ($Engine -eq 'paddleocr-vl') { @('--profile','paddleocr-vl') } else { @() }
Invoke-Docker ($compose + $profile + @('up','-d'))
Write-Host 'OCR 시작 요청 완료. 실행기가 서버로 먼저 연결해 본인 계정에 장치를 등록하고 작업을 가져옵니다(열린 포트 없음).'
Write-Host '서버 문서 설정의 OCR 선택이 "내 PC"로 되어 있으면 이 PC가 문서를 처리합니다. 서버 주소·API 키가 바뀌면 -ReplaceApiKey 로 다시 설치하십시오.'
