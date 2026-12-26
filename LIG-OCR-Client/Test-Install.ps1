$ErrorActionPreference='Stop'
$fixture=Join-Path ([IO.Path]::GetTempPath()) ('lig-client-install-test-'+[Guid]::NewGuid().ToString('N'))
$null=New-Item -ItemType Directory -Path $fixture
foreach($name in @('Install.ps1','Start.ps1','Stop.ps1')){Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination $fixture}
$state=Join-Path $fixture 'state'
$keyFile=Join-Path $fixture 'synthetic.key'
[IO.File]::WriteAllText($keyFile,'synthetic-user-token-not-a-real-secret')
[IO.File]::WriteAllText((Join-Path $fixture '.env'),"OCR_WORKERS=3`nPADDLEOCR_VL_GPU_MEMORY_UTILIZATION=0.70`n")
$global:ligClientDockerCalls=@()
function global:docker {
    $global:ligClientDockerCalls+=,@($args)
    $global:LASTEXITCODE=0
}
try {
    & (Join-Path $fixture 'Install.ps1') -Engine deepdoc -ApiKeyFile $keyFile
    $config=Get-Content (Join-Path $fixture '.env') -Raw
    if(-not $config.Contains('OCR_WORKERS=3') -or -not $config.Contains('GPU_MEMORY_UTILIZATION=0.70')){throw '설치가 사용자 튜닝 값을 덮어썼습니다.'}
    $client=Get-Content (Join-Path $state 'client.json') -Raw | ConvertFrom-Json
    if($client.server_url -ne 'https://ragflow.example.internal' -or $client.engine -ne 'deepdoc' -or $client.api_key_file -ne '/state/api.key' -or $client.inference_concurrency -ne 3 -or $client.model_dir -ne '/ragflow/internal/rag/res/deepdoc'){throw 'client.json이 ragflow_server --personal-ocr 설정과 맞지 않습니다.'}
    $allowed=@('server_url','api_key_file','engine','name','model_dir','paddle_url','dpi','cpu_cores','inference_concurrency','page_concurrency')
    if(@($client.PSObject.Properties.Name | Where-Object {$_ -notin $allowed}).Count){throw 'client.json에 실행기가 거부하는 항목이 있습니다.'}
    if((Get-Content (Join-Path $state 'api.key') -Raw) -ne 'synthetic-user-token-not-a-real-secret'){throw 'API 키가 저장되지 않았습니다.'}
    if($config -match 'OCR_CLIENT_IP|OCR_BIND_IP' -or $global:ligClientDockerCalls | Where-Object {($_ -join ' ') -match 'certificates.py|--entrypoint'}){throw '폐기된 인증서/수신 포트 설정이 남아 있습니다.'}
    if(-not $config.Contains('OCR_CLIENT_IMAGE=lig/ocr-client:v1.1.0-lig.1')){throw '이미지 이름이 v1.1.0-lig.1 계열이 아닙니다.'}
    & (Join-Path $fixture 'Install.ps1') -Engine paddleocr-vl -ServerUrl http://192.0.2.11 -ServerIP 192.0.2.11 -Workers 2
    $config=Get-Content (Join-Path $fixture '.env') -Raw
    if(-not $config.Contains('OCR_WORKERS=2') -or -not $config.Contains('OCR_ENGINE=paddleocr-vl') -or -not $config.Contains('OCR_EXTRA_HOST=192.0.2.11:192.0.2.11')){throw '명시 설정이 적용되지 않았습니다.'}
    $client=Get-Content (Join-Path $state 'client.json') -Raw | ConvertFrom-Json
    if($client.engine -ne 'paddleocr-vl' -or $client.inference_concurrency -ne 2 -or $client.PSObject.Properties.Name -contains 'model_dir'){throw 'PaddleOCR-VL 설정이 올바르지 않습니다.'}
    if((Get-Content (Join-Path $state 'api.key') -Raw) -ne 'synthetic-user-token-not-a-real-secret'){throw '재설치가 기존 API 키를 바꿨습니다.'}
    & (Join-Path $fixture 'Install.ps1') -Engine deepdoc
    & (Join-Path $fixture 'Start.ps1')
    if(($global:ligClientDockerCalls[-1] -join ' ') -notmatch 'compose.yml.*up -d --pull never' -or ($global:ligClientDockerCalls[-1] -join ' ') -match '--profile'){throw 'DeepDOC 재시작은 PaddleOCR-VL 프로필 없이 실행해야 합니다.'}
    $projectLine=@(Get-Content (Join-Path $fixture '.env') | Where-Object {$_ -match '^OCR_PROJECT_NAME='})[0]
    $projectName=($projectLine -split '=',2)[1]
    & (Join-Path $fixture 'Stop.ps1')
    if(($global:ligClientDockerCalls[-1] -join ' ') -notmatch [Regex]::Escape($projectName)){throw '종료 대상이 개인 프로젝트와 다릅니다.'}
    $other=Join-Path $fixture 'other-user-copy'
    $null=New-Item -ItemType Directory -Path $other -Force
    Copy-Item -LiteralPath (Join-Path $fixture 'Install.ps1') -Destination $other
    & (Join-Path $other 'Install.ps1') -Engine deepdoc -ApiKeyFile $keyFile
    if((Get-Content (Join-Path $other '.env') | Where-Object {$_ -match '^OCR_PROJECT_NAME='}) -eq $projectLine){throw '다른 설치 폴더가 같은 Compose 프로젝트를 공유합니다.'}
    foreach($url in @('ftp://ragflow.example.internal','https://user:secret@ragflow.example.internal','https://ragflow.example.internal/redirect','https://ragflow.example.internal?next=attacker')){
        $rejected=$false
        try{& (Join-Path $fixture 'Install.ps1') -Engine deepdoc -ServerUrl $url}catch{$rejected=$true}
        if(-not $rejected){throw "안전하지 않은 서버 주소를 허용했습니다: $url"}
    }
    $before=$global:ligClientDockerCalls.Count
    Remove-Item -LiteralPath (Join-Path $state 'api.key')
    $failed=$false
    try{& (Join-Path $fixture 'Start.ps1')}catch{$failed=$true}
    if(-not $failed){throw 'API 키 누락을 거부하지 않았습니다.'}
    if($global:ligClientDockerCalls.Count -ne $before){throw '설정 오류 때 Docker 명령이 실행됐습니다.'}
    if($global:ligClientDockerCalls | Where-Object {($_ -join ' ') -match 'down -v|prune|ragflow-cpu'}){throw '다른 서비스나 볼륨을 건드리는 명령이 있습니다.'}
    Write-Host 'PASS: 개인 OCR 설치 격리, client.json 계약, 사용자 설정 보존, 서버 주소 검증. 실제 Docker/서버는 변경하지 않았습니다.'
} finally {
    Remove-Item Function:\docker
    Remove-Variable ligClientDockerCalls -Scope Global
}
