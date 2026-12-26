$ErrorActionPreference='Stop'
$fixture=Join-Path ([IO.Path]::GetTempPath()) ('lig-client-install-test-'+[Guid]::NewGuid().ToString('N'))
$null=New-Item -ItemType Directory -Path $fixture
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Install.ps1') -Destination $fixture
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Start.ps1') -Destination $fixture
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Stop.ps1') -Destination $fixture
$state=Join-Path $fixture 'state'
$null=New-Item -ItemType Directory -Path $state
[IO.File]::WriteAllText((Join-Path $state 'tls.crt'),'synthetic certificate; Docker is mocked')
[IO.File]::WriteAllText((Join-Path $state 'tls.key'),'synthetic key')
[IO.File]::WriteAllText((Join-Path $state 'device.token'),'synthetic token')
[IO.File]::WriteAllText((Join-Path $fixture '.env'),"OCR_WORKERS=3`nPADDLEOCR_VL_GPU_MEMORY_UTILIZATION=0.70`n")
$global:ligClientDockerCalls=@()
function global:docker {
    $global:ligClientDockerCalls+=,@($args)
    $global:LASTEXITCODE=0
}
try {
    & (Join-Path $fixture 'Install.ps1') -Engine deepdoc -ClientIP 192.168.10.5
    $config=Get-Content (Join-Path $fixture '.env') -Raw
    if(-not $config.Contains('OCR_WORKERS=3') -or -not $config.Contains('GPU_MEMORY_UTILIZATION=0.70')){throw '설치가 사용자 튜닝 값을 덮어썼습니다.'}
    & (Join-Path $fixture 'Install.ps1') -Engine paddleocr-vl -ClientIP 192.168.10.5 -Workers 2
    $config=Get-Content (Join-Path $fixture '.env') -Raw
    if(-not $config.Contains('OCR_WORKERS=2') -or -not $config.Contains('OCR_ENGINE=paddleocr-vl')){throw '명시 설정이 적용되지 않았습니다.'}
    & (Join-Path $fixture 'Install.ps1') -Engine deepdoc -ClientIP 192.168.10.5
    & (Join-Path $fixture 'Start.ps1')
    if(($global:ligClientDockerCalls[-1] -join ' ') -notmatch 'compose.yml.*up -d --pull never' -or ($global:ligClientDockerCalls[-1] -join ' ') -match 'compose.gpu.yml'){throw 'DeepDOC 재시작은 CPU 구성만 사용해야 합니다.'}
    $projectLine=@(Get-Content (Join-Path $fixture '.env') | Where-Object {$_ -match '^OCR_PROJECT_NAME='})[0]
    $projectName=($projectLine -split '=',2)[1]
    & (Join-Path $fixture 'Stop.ps1')
    if(($global:ligClientDockerCalls[-1] -join ' ') -notmatch [Regex]::Escape($projectName)){throw '종료 대상이 개인 프로젝트와 다릅니다.'}
    $other=Join-Path $fixture 'other-user-copy'
    $null=New-Item -ItemType Directory -Path (Join-Path $other 'state') -Force
    Copy-Item -LiteralPath (Join-Path $fixture 'Install.ps1') -Destination $other
    foreach($name in @('tls.crt','tls.key','device.token')){Copy-Item -LiteralPath (Join-Path $state $name) -Destination (Join-Path $other "state\$name")}
    & (Join-Path $other 'Install.ps1') -Engine deepdoc -ClientIP 192.168.10.6
    if((Get-Content (Join-Path $other '.env') | Where-Object {$_ -match '^OCR_PROJECT_NAME='}) -eq $projectLine){throw '다른 설치 폴더가 같은 Compose 프로젝트를 공유합니다.'}
    $before=$global:ligClientDockerCalls.Count
    Remove-Item -LiteralPath (Join-Path $state 'tls.key')
    $failed=$false
    try{& (Join-Path $fixture 'Install.ps1') -Engine deepdoc -ClientIP 192.168.10.5}catch{$failed=$true}
    if(-not $failed){throw '개인키 누락을 거부하지 않았습니다.'}
    if(@($global:ligClientDockerCalls[$before..($global:ligClientDockerCalls.Count-1)] | Where-Object {($_ -join ' ') -match 'down'}).Count){throw '인증서 오류 때 실행 중 컨테이너를 종료했습니다.'}
    if($global:ligClientDockerCalls | Where-Object {($_ -join ' ') -match 'down -v|prune|ragflow-cpu'}){throw '다른 서비스나 볼륨을 건드리는 명령이 있습니다.'}
    Write-Host 'PASS: 개인 OCR 설치 격리, 사용자 설정 보존, 명시적 동시 수 변경. 실제 Docker/방화벽/신뢰 저장소는 변경하지 않았습니다.'
} finally {
    Remove-Item Function:\docker
    Remove-Variable ligClientDockerCalls -Scope Global
}
