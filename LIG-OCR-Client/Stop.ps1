$ErrorActionPreference='Stop'
$projectLine=@(Get-Content -LiteralPath (Join-Path $PSScriptRoot '.env') | Where-Object {$_ -match '^OCR_PROJECT_NAME='})
if($projectLine.Count -ne 1){throw '개인 OCR 프로젝트 이름을 확인할 수 없습니다. 다른 설치를 임의로 종료하지 않습니다.'}
$projectName=($projectLine[0] -split '=',2)[1].Trim()
if($projectName -notmatch '^lig-private-ocr-[a-f0-9]{12}$'){throw '개인 OCR 프로젝트 이름이 잘못되었습니다.'}
& docker compose --project-name $projectName --project-directory $PSScriptRoot -f (Join-Path $PSScriptRoot 'compose.yml') --profile paddleocr-vl down
if($LASTEXITCODE -ne 0){throw '개인 OCR 종료 실패'}
Write-Host '개인 OCR 컨테이너만 종료했습니다. 인증서·장치 토큰과 원격 RAGFlow 데이터는 유지됩니다.'
