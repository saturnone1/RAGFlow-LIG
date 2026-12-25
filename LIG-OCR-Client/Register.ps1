[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$ClientIP,
    [string]$ServerUrl = 'https://ragflow.mits3.internal'
)
$ErrorActionPreference = 'Stop'
$serverUri=[Uri]$ServerUrl
if (-not $serverUri.IsAbsoluteUri -or $serverUri.Scheme -ne 'https' -or $serverUri.UserInfo -or $serverUri.Query -or $serverUri.Fragment -or $serverUri.AbsolutePath -notin @('','/')) { throw '원격 서버의 HTTPS 기본 주소만 입력하십시오. 사용자 정보·경로·쿼리는 허용하지 않습니다.' }
$parsedIP=$null
if(-not [Net.IPAddress]::TryParse($ClientIP,[ref]$parsedIP) -or $parsedIP.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetwork){throw '클라이언트 LAN IPv4 주소를 입력하십시오.'}
$lines = Get-Content -LiteralPath (Join-Path $PSScriptRoot '.env')
$engine = (($lines | Where-Object { $_ -like 'OCR_ENGINE=*' }) -split '=',2)[1]
if ($engine -notin @('deepdoc','paddleocr-vl')) { throw 'Install.ps1을 먼저 실행하십시오.' }
$state = Join-Path $PSScriptRoot 'state'
$secure = Read-Host '본인 RAGFlow 계정의 API 키 (관리자/타인 키 사용 금지)' -AsSecureString
$ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
try {
    $key = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)
    $body = @{
        engine=$engine
        url="https://${ClientIP}:42320"
        certificate=[IO.File]::ReadAllText((Join-Path $state 'tls.crt'))
        token=[IO.File]::ReadAllText((Join-Path $state 'device.token')).Trim()
    } | ConvertTo-Json -Compress
    try {
        $result = Invoke-RestMethod -MaximumRedirection 0 -Method Post -Uri ($ServerUrl.TrimEnd('/')+'/v1/client_ocr/devices') -Headers @{Authorization="Bearer $key"} -ContentType 'application/json; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($body))
    } catch { throw '장치 등록 요청 실패. 서버 주소·인증서 신뢰·장치 준비 상태를 확인하십시오. 리다이렉트는 허용하지 않습니다.' }
    if ($result.code -ne 0) { throw 'OCR 장치 등록 실패' }
    Write-Host "본인 계정에 $engine 등록 완료. 서버가 검증한 장치 인증서 SHA-256: $($result.data.certificate_sha256)"
} finally {
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)
    $key=$null; $body=$null
}
