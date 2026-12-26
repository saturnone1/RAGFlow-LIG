$ErrorActionPreference='Stop'
$temporaryDirectory=Join-Path ([IO.Path]::GetTempPath()) ('lig-company-config-test-'+[Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temporaryDirectory | Out-Null
$scriptPath=Join-Path $temporaryDirectory 'Configure-Company.ps1'
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Configure-Company.ps1') -Destination $scriptPath
$target=Join-Path $temporaryDirectory '.env.operator'
[IO.File]::WriteAllText($target,'')
& $scriptPath -HttpOnly -WhatIf
if((Get-Item -LiteralPath $target).Length -ne 0){throw 'WhatIf modified configuration'}
& $scriptPath -HttpOnly
$configuration=Get-Content -LiteralPath $target -Raw
foreach($required in @('LIG_REMOTE_MODELS_ONLY=true','LIG_HTTPS_ENABLED=false','LIG_PUBLIC_HOST=ragflow.example.internal','SVR_WEB_HTTPS_PORT=0.0.0.0:443','PADDLEOCR_DIRECT_WORKERS=2','PADDLEOCR_REQUEST_TIMEOUT=0')){
    if(-not $configuration.Contains($required)){throw "Missing company setting: $required"}
}
$rejected=$false
try{& $scriptPath -HttpOnly}catch{$rejected=$true}
if(-not $rejected -or (Get-Content -LiteralPath $target -Raw) -ne $configuration){throw 'Existing operator settings were overwritten'}
Write-Host "PASS: remote-only profile, HTTPS host/port, unlimited OCR, WhatIf, operator configuration preservation. Fixtures: $temporaryDirectory"
