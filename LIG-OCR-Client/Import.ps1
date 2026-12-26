$ErrorActionPreference='Stop'
$manifest=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'ocr-images.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if($manifest.archive -ne 'ocr-images.tar.gz'){throw 'OCR 이미지 아카이브 이름이 올바르지 않습니다.'}
$archive=Join-Path $PSScriptRoot $manifest.archive
$actual=(Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
if($actual -ne $manifest.sha256){throw 'OCR 이미지 파일 SHA-256 불일치. 반입 파일을 다시 확인하십시오.'}
& docker load --input $archive
if($LASTEXITCODE -ne 0){throw 'OCR 이미지 가져오기 실패'}
foreach($image in $manifest.images){& docker image inspect $image --format '{{.Id}}';if($LASTEXITCODE -ne 0){throw "필수 OCR 이미지 누락: $image"}}
Write-Host '이미지 가져오기 완료. Install.ps1로 이 PC의 설정과 본인 API 키를 저장하십시오.'
