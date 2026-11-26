[CmdletBinding(SupportsShouldProcess)]
param(
    [Parameter(Mandatory)][string]$CertificateFile,
    [Parameter(Mandatory)][string]$ExpectedSha256,
    [switch]$Remove
)
$ErrorActionPreference = 'Stop'
$pem = [IO.File]::ReadAllText((Resolve-Path -LiteralPath $CertificateFile))
if ($pem.Contains('PRIVATE KEY')) { throw '서버 개인키를 클라이언트에 배포하면 안 됩니다. 공개 인증서만 지정하십시오.' }
$cert = New-Object Security.Cryptography.X509Certificates.X509Certificate2((Resolve-Path -LiteralPath $CertificateFile).Path)
$sha = [Security.Cryptography.SHA256]::Create()
try { $fingerprint = ([BitConverter]::ToString($sha.ComputeHash($cert.RawData))).Replace('-','').ToLowerInvariant() } finally { $sha.Dispose() }
if ($fingerprint -ne $ExpectedSha256.Replace(':','').Replace(' ','').ToLowerInvariant()) { throw '서버 관리자가 별도 전달한 인증서 SHA-256과 일치하지 않습니다.' }
if (-not $Remove -and ($cert.NotAfter -le (Get-Date) -or $cert.NotBefore -gt (Get-Date))) { throw '만료되었거나 아직 유효하지 않은 인증서입니다.' }
$store = New-Object Security.Cryptography.X509Certificates.X509Store('Root','CurrentUser')
try {
    $store.Open([Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
    if ($PSCmdlet.ShouldProcess("CurrentUser Root / $fingerprint", $(if($Remove){'신뢰 해제'}else{'원격 PC 공개 인증서 신뢰 등록'}))) {
        if ($Remove) { $store.Remove($cert) } else { $store.Add($cert) }
    }
} finally { $store.Close(); $cert.Dispose() }
Write-Host 'Windows 사용자 인증서 저장소 처리 완료. Docker/Python 신뢰 저장소는 별도입니다.'
