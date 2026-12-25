[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('deepdoc','paddleocr-vl')][string]$Engine,
    [Parameter(Mandatory)][string]$Destination,
    [switch]$DeepDocGPU
)
$ErrorActionPreference='Stop'
if($DeepDocGPU -and $Engine -ne 'deepdoc'){throw 'DeepDocGPU는 deepdoc에서만 사용합니다.'}
$destinationPath=[IO.Path]::GetFullPath($Destination)
if(Test-Path -LiteralPath $destinationPath){if(@(Get-ChildItem -LiteralPath $destinationPath -Force).Count){throw '비어 있는 새 출력 폴더를 지정하십시오. 기존 배포/개인키는 덮어쓰지 않습니다.'}}
else{$null=[IO.Directory]::CreateDirectory($destinationPath)}
[string[]]$images=if($DeepDocGPU){@('lig/ocr-client-gpu:v0.27.2-2')}else{@('lig/ocr-client:v0.27.2-2')}
if($Engine -eq 'paddleocr-vl'){$images+=@('lig/paddleocr-vl-vlm:1.6-2','lig/paddleocr-vl-pipeline-cpu:1.6-1')}
foreach($image in $images){& docker image inspect $image --format '{{.Id}}';if($LASTEXITCODE -ne 0){throw "이미지를 먼저 준비하십시오: $image"}}
foreach($name in @('Install.ps1','Register.ps1','Start.ps1','Stop.ps1','Import.ps1','compose.yml','compose.gpu.yml','README.ko.md')){
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination (Join-Path $destinationPath $name)
}
# 공개 접속 도구만 포함합니다. state/.env/인증서/개인키/토큰은 복사하지 않습니다.
$access=Join-Path (Split-Path -Parent $PSScriptRoot) 'LIG-Deployment\Client-Access'
$null=[IO.Directory]::CreateDirectory((Join-Path $destinationPath 'Client-Access'))
foreach($name in @('Install-RagflowCertificate.ps1','Set-RagflowHosts.ps1')){Copy-Item -LiteralPath (Join-Path $access $name) -Destination (Join-Path $destinationPath "Client-Access\$name")}
$archiveName='ocr-images.tar.gz'
$archive=Join-Path $destinationPath $archiveName
# Docker의 바이너리 출력을 문자열 파이프를 거치지 않고 바로 압축합니다.
# 비압축 tar를 디스크에 추가로 저장하지 않아 대형 VL 이미지 반입 공간을 줄입니다.
$startInfo=New-Object Diagnostics.ProcessStartInfo
$startInfo.FileName=(Get-Command docker -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
$startInfo.Arguments='save '+($images -join ' ')
$startInfo.UseShellExecute=$false
$startInfo.CreateNoWindow=$true
$startInfo.RedirectStandardOutput=$true
$startInfo.RedirectStandardError=$true
$process=New-Object Diagnostics.Process
$process.StartInfo=$startInfo
$outputStream=$null
$gzip=$null
$completed=$false
try {
    $outputStream=[IO.File]::Create($archive)
    $gzip=New-Object IO.Compression.GZipStream($outputStream,[IO.Compression.CompressionLevel]::Optimal,$false)
    if(-not $process.Start()){throw 'Docker 이미지 내보내기를 시작할 수 없습니다.'}
    $errorRead=$process.StandardError.ReadToEndAsync()
    $process.StandardOutput.BaseStream.CopyTo($gzip,1MB)
    $process.WaitForExit()
    $diagnostic=$errorRead.GetAwaiter().GetResult()
    if($process.ExitCode -ne 0){throw "OCR 이미지 저장 실패: $diagnostic"}
    $completed=$true
} finally {
    if($null -ne $gzip){$gzip.Dispose()}
    if($null -ne $outputStream){$outputStream.Dispose()}
    $process.Dispose()
    if(-not $completed -and (Test-Path -LiteralPath $archive)){Remove-Item -LiteralPath $archive}
}
$manifest=@{engine=$Engine;deepdocGPU=[bool]$DeepDocGPU;images=$images;archive=$archiveName;sha256=(Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()}
[IO.File]::WriteAllText((Join-Path $destinationPath 'ocr-images.json'),($manifest|ConvertTo-Json -Depth 4),(New-Object Text.UTF8Encoding($false)))
Write-Host '개인 OCR 추가 패키지 생성 완료. 서버 번들과 별도로 반입하고 Import.ps1을 실행하십시오.'
