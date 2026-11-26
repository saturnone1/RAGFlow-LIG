[CmdletBinding()]
param([string]$Hostname='ragflow.mits3.internal',[string]$OutputDirectory=(Join-Path $PSScriptRoot 'tls-new'))
$ErrorActionPreference='Stop'
$null=New-Item -ItemType Directory -Force -Path $OutputDirectory
$directory=(Resolve-Path -LiteralPath $OutputDirectory).Path
$tool=Join-Path (Split-Path -Parent $PSScriptRoot) 'LIG-OCR-Client\certificates.py'
& docker run --rm --mount "type=bind,source=$directory,target=/state" --mount "type=bind,source=$tool,target=/certificate-tool.py,readonly" --entrypoint /ragflow/.venv/bin/python lig/ragflow-ui:v0.27.2-4 /certificate-tool.py --host $Hostname
if($LASTEXITCODE -ne 0){throw '서버 인증서 생성 실패'}
if($env:OS -eq 'Windows_NT'){
    $account=[Security.Principal.WindowsIdentity]::GetCurrent().Name
    & icacls $directory '/inheritance:r' '/grant:r' "${account}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' | Out-Null
    if($LASTEXITCODE -ne 0){throw '서버 개인키 ACL 설정 실패'}
}
Write-Host '출력된 SHA-256과 tls.crt만 클라이언트에 전달하십시오. tls.key/device.token은 전달하지 마십시오.'
Write-Host 'Configure-Company.ps1 -CertificateFile <tls.crt> -PrivateKeyFile <tls.key> 로 서버에 적용하십시오.'
