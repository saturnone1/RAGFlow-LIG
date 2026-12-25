$ErrorActionPreference='Stop'
$fixture=Join-Path ([IO.Path]::GetTempPath()) ('lig-register-test-'+[Guid]::NewGuid().ToString('N'))
$null=New-Item -ItemType Directory -Path (Join-Path $fixture 'state') -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Register.ps1') -Destination $fixture
[IO.File]::WriteAllText((Join-Path $fixture '.env'),'OCR_ENGINE=deepdoc')
[IO.File]::WriteAllText((Join-Path $fixture 'state\tls.crt'),'synthetic certificate')
[IO.File]::WriteAllText((Join-Path $fixture 'state\device.token'),'synthetic-device-token-not-a-real-secret')
function global:Read-Host { param($Prompt,[switch]$AsSecureString); return ConvertTo-SecureString 'synthetic-user-token' -AsPlainText -Force }
function global:Invoke-RestMethod {
    param($Method,$Uri,$Headers,$ContentType,$Body,$MaximumRedirection)
    if($MaximumRedirection -ne 0){throw 'Redirects were allowed'}
    if($Headers.Authorization -ne 'Bearer synthetic-user-token'){throw 'Wrong owner credential'}
    $payload=[Text.Encoding]::UTF8.GetString($Body)|ConvertFrom-Json
    if($payload.url -ne 'https://192.168.10.5:42320'){throw 'Wrong device endpoint'}
    return @{code=0;data=@{certificate_sha256='synthetic-fingerprint'}}
}
try{
    & (Join-Path $fixture 'Register.ps1') -ClientIP 192.168.10.5
    foreach($url in @('http://ragflow.mits3.internal','https://user:secret@ragflow.mits3.internal','https://ragflow.mits3.internal/redirect','https://ragflow.mits3.internal?next=attacker')){
        $rejected=$false
        try{& (Join-Path $fixture 'Register.ps1') -ClientIP 192.168.10.5 -ServerUrl $url}catch{$rejected=$true}
        if(-not $rejected){throw 'Unsafe server URL accepted'}
    }
    Write-Host 'PASS: 개인 API 키 사용, 비밀을 담은 리다이렉트 차단, HTTPS 기본 주소 검증. 실제 서버·인증서는 변경하지 않았습니다.'
} finally {
    Remove-Item Function:\Read-Host,Function:\Invoke-RestMethod
}
