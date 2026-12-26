$ErrorActionPreference='Stop'
$settings=@{}
foreach($line in (Get-Content -LiteralPath (Join-Path $PSScriptRoot '.env'))){
    if($line -match '^([A-Z0-9_]+)=(.*)$'){$settings[$matches[1]]=$matches[2].Trim()}
}
if($settings.OCR_ENGINE -notin @('deepdoc','paddleocr-vl')){throw 'Install.ps1로 엔진을 먼저 설치하십시오.'}
foreach($name in @('client.json','api.key')){if(-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot "state\$name"))){throw '설정 또는 API 키 파일이 없습니다. Install.ps1로 설치 상태를 갱신하십시오.'}}
if(-not $settings.OCR_CLIENT_IMAGE){throw '이미지 설정이 없습니다. Install.ps1로 설치 상태를 갱신하십시오.'}
if($settings.OCR_PROJECT_NAME -notmatch '^lig-private-ocr-[a-f0-9]{12}$'){throw '개인 OCR 프로젝트 이름이 없습니다. Install.ps1로 설치 상태를 갱신하십시오.'}
$arguments=@('compose','--project-name',$settings.OCR_PROJECT_NAME,'--project-directory',$PSScriptRoot,'-f',(Join-Path $PSScriptRoot 'compose.yml'))
if($settings.OCR_ENGINE -eq 'paddleocr-vl'){$arguments+=@('--profile','paddleocr-vl')}
& docker @arguments up -d --pull never
if($LASTEXITCODE -ne 0){throw '개인 OCR 시작 실패. 이미지·Docker 로그(PaddleOCR-VL은 GPU 드라이버 포함)를 확인하십시오.'}
