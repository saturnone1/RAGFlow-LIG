[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$CertificateFile,
    [string]$PrivateKeyFile,
    [switch]$HttpOnly,
    [string]$Hostname = 'ragflow.mits3.internal',
    [int]$HttpsPort = 443
)
$ErrorActionPreference = 'Stop'
if ($Hostname -notmatch '^(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$' -or $HttpsPort -lt 1 -or $HttpsPort -gt 65535) { throw '호스트 이름 또는 HTTPS 포트가 잘못되었습니다.' }
if (-not $HttpOnly) {
    foreach ($file in @($CertificateFile,$PrivateKeyFile)) {
        if ([string]::IsNullOrWhiteSpace($file) -or -not (Test-Path -LiteralPath $file -PathType Leaf)) { throw '원격 서버용 PEM 공개 인증서와 개인키 파일을 지정하십시오. 개인 서버 인증서도 사용 가능합니다.' }
    }
    if ((Get-Content -LiteralPath $CertificateFile -Raw) -notmatch '-----BEGIN CERTIFICATE-----' -or (Get-Content -LiteralPath $PrivateKeyFile -Raw) -notmatch '-----BEGIN (RSA |EC )?PRIVATE KEY-----') { throw 'PEM 형식 인증서와 개인키가 필요합니다.' }
}
$target = Join-Path $PSScriptRoot '.env.operator'
if ((Test-Path -LiteralPath $target) -and (Get-Item -LiteralPath $target).Length -gt 0) { throw '운영 설정이 이미 존재합니다. .env.operator를 직접 검토·수정하십시오. 자동 덮어쓰기는 하지 않습니다.' }
if ($PSCmdlet.ShouldProcess($PSScriptRoot, '회사 원격 모델 전용 프로필 및 HTTPS 구성')) {
    if (-not $HttpOnly) {
        $tlsDirectory = Join-Path $PSScriptRoot 'tls'
        New-Item -ItemType Directory -Path $tlsDirectory -Force | Out-Null
        Copy-Item -LiteralPath $CertificateFile -Destination (Join-Path $tlsDirectory 'tls.crt')
        Copy-Item -LiteralPath $PrivateKeyFile -Destination (Join-Path $tlsDirectory 'tls.key')
        if ($env:OS -eq 'Windows_NT') {
            $account=[Security.Principal.WindowsIdentity]::GetCurrent().Name
            & icacls $tlsDirectory '/inheritance:r' '/grant:r' "${account}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' | Out-Null
            if($LASTEXITCODE -ne 0){throw '서버 TLS 개인키 ACL 설정 실패'}
        }
    }
    $enabled = if ($HttpOnly) { 'false' } else { 'true' }
    $configuration = @(
        '# 서버별 운영 설정입니다. 배포 manifest 대상이 아니며 업그레이드 시 보존하십시오.',
        'LIG_REMOTE_MODELS_ONLY=true',
        'LIG_CLIENT_OCR_ONLY=true',
        'LIG_CLIENT_OCR_NETWORKS=10.0.0.0/8,172.16.0.0/12,192.168.0.0/16',
        "LIG_HTTPS_ENABLED=$enabled",
        "LIG_PUBLIC_HOST=$Hostname",
        "SVR_WEB_HTTPS_PORT=0.0.0.0:$HttpsPort",
        'PADDLEOCR_API_MODE=company-image',
        'PADDLEOCR_DIRECT_WORKERS=2',
        'PADDLEOCR_DIRECT_RENDER_DPI=144',
        'PADDLEOCR_REQUEST_TIMEOUT=0',
        'TASK_EXECUTOR_WORKERS=3',
        'MAX_CONCURRENT_TASKS=1',
        'MAX_CONCURRENT_CHUNK_BUILDERS=1',
        'MAX_CONCURRENT_EMBEDDERS=4',
        'EMBEDDING_BATCH_SIZE=8'
    ) -join "`n"
    [IO.File]::WriteAllText($target, $configuration + "`n", [Text.UTF8Encoding]::new($false))
    Write-Host '설정 완료. install.ps1(최초) 또는 start.ps1(기존 설치)로 적용하십시오. 인증서 SAN·개인키 일치는 nginx 시작 시 검사합니다.'
}
