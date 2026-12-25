$ErrorActionPreference='Stop'
$temporaryDirectory=Join-Path ([IO.Path]::GetTempPath()) ('lig-hosts-test-'+[Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temporaryDirectory | Out-Null
$script=Join-Path $PSScriptRoot 'Set-RagflowHosts.ps1'
foreach ($encoding in @([Text.UTF8Encoding]::new($false),[Text.UTF8Encoding]::new($true),[Text.Encoding]::Unicode)) {
    $target=Join-Path $temporaryDirectory ([Guid]::NewGuid().ToString('N'))
    $original="# 한글 주석`r`n127.0.0.1 localhost`r`n"
    [IO.File]::WriteAllText($target,$original,$encoding)
    & $script -HostsPath $target -ServerIP '192.168.0.11' -WhatIf
    if([IO.File]::ReadAllText($target) -ne $original){throw 'WhatIf modified hosts'}
    & $script -HostsPath $target -ServerIP '192.168.0.11'
    $first=[IO.File]::ReadAllText($target)
    & $script -HostsPath $target -ServerIP '192.168.0.11'
    if([IO.File]::ReadAllText($target) -ne $first){throw 'Not idempotent'}
    & $script -HostsPath $target -ServerIP '192.168.0.12'
    if([IO.File]::ReadAllText($target) -notmatch '192\.168\.0\.12'){throw 'IP update failed'}
    & $script -HostsPath $target -Remove
    if([IO.File]::ReadAllText($target) -ne $original){throw 'Remove or encoding preservation failed'}
}
$target=Join-Path $temporaryDirectory 'conflict'
[IO.File]::WriteAllText($target,"192.168.0.1 ragflow.mits3.internal`n")
$rejected=$false
try{& $script -HostsPath $target -ServerIP '192.168.0.11'}catch{$rejected=$true}
if(-not $rejected){throw 'Existing unmanaged entry was overwritten'}
Write-Host "PASS: UTF-8/BOM/UTF-16, WhatIf, idempotence, IP update, removal, conflict. Temporary fixtures: $temporaryDirectory"
