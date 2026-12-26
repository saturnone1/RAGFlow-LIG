[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$testDirectory=Join-Path ([IO.Path]::GetTempPath()) ('lig-ocr-transfer-test-'+[guid]::NewGuid().ToString('N'))
$null=New-Item -ItemType Directory -Path $testDirectory
$global:LigOcrTransferDockerCalls=New-Object 'Collections.Generic.List[object]'
$global:LigOcrTransferStopAfterInspect=0
function docker {
    $global:LigOcrTransferDockerCalls.Add(@($args))
    if($global:LigOcrTransferStopAfterInspect -and $global:LigOcrTransferDockerCalls.Count -eq $global:LigOcrTransferStopAfterInspect){throw 'synthetic export inspection stop'}
    $global:LASTEXITCODE=0
    'synthetic image inspected'
}
try {
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Import.ps1') -Destination (Join-Path $testDirectory 'Import.ps1')
    $archive=Join-Path $testDirectory 'ocr-images.tar.gz'
    $manifest=Join-Path $testDirectory 'ocr-images.json'
    [IO.File]::WriteAllBytes($archive,[byte[]](1,2,3,4))
    $data=@{archive='ocr-images.tar.gz';images=@('synthetic/ocr:test');sha256=(Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()}
    $data|ConvertTo-Json|Set-Content -LiteralPath $manifest -Encoding UTF8
    & (Join-Path $testDirectory 'Import.ps1')
    if($global:LigOcrTransferDockerCalls.Count -ne 2 -or $global:LigOcrTransferDockerCalls[0][0] -ne 'load' -or $global:LigOcrTransferDockerCalls[0][2] -ne $archive){throw 'Valid archive was not sent directly to docker load.'}
    $global:LigOcrTransferDockerCalls.Clear()
    [IO.File]::WriteAllBytes($archive,[byte[]](4,3,2,1))
    $rejected=$false
    try { & (Join-Path $testDirectory 'Import.ps1') } catch { $rejected=$true }
    if(-not $rejected -or $global:LigOcrTransferDockerCalls.Count){throw 'Modified archive reached Docker.'}
    $data.archive='../unexpected.tar.gz'
    $data|ConvertTo-Json|Set-Content -LiteralPath $manifest -Encoding UTF8
    $rejected=$false
    try { & (Join-Path $testDirectory 'Import.ps1') } catch { $rejected=$true }
    if(-not $rejected -or $global:LigOcrTransferDockerCalls.Count){throw 'Unsafe archive name reached Docker.'}
    $global:LigOcrTransferStopAfterInspect=3
    $stopped=$false
    try { & (Join-Path $PSScriptRoot 'Export.ps1') -Engine paddleocr-vl -Destination (Join-Path $testDirectory 'export') } catch {
        if($_.Exception.Message -ne 'synthetic export inspection stop'){throw}
        $stopped=$true
    }
    $expected=@('lig/ocr-client:v1.1.0-lig.1','lig/paddleocr-vl-vlm:1.6-2','lig/paddleocr-vl-pipeline-cpu:1.6-1')
    if(-not $stopped -or $global:LigOcrTransferDockerCalls.Count -ne 3){throw 'Export did not inspect all three VL images.'}
    for($index=0;$index -lt $expected.Count;$index++){
        if($global:LigOcrTransferDockerCalls[$index][2] -ne $expected[$index]){throw 'VL image names were concatenated instead of exported separately.'}
    }
    Write-Host 'PASS: compressed archive import, hash/path rejection and separate VL image list.'
} finally {
    # Only exact files created by this test are removed.
    foreach($name in @('Import.ps1','ocr-images.tar.gz','ocr-images.json')){
        $file=Join-Path $testDirectory $name
        if(Test-Path -LiteralPath $file){Remove-Item -LiteralPath $file}
    }
    $exportDirectory=Join-Path $testDirectory 'export'
    if(Test-Path -LiteralPath $exportDirectory){Remove-Item -LiteralPath $exportDirectory}
    Remove-Item -LiteralPath $testDirectory
    Remove-Variable -Name LigOcrTransferDockerCalls -Scope Global
    Remove-Variable -Name LigOcrTransferStopAfterInspect -Scope Global
}
