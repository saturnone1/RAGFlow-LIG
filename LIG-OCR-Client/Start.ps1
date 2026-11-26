$ErrorActionPreference='Stop'
$settings=@{}
foreach($line in (Get-Content -LiteralPath (Join-Path $PSScriptRoot '.env'))){
    if($line -match '^([A-Z0-9_]+)=(.*)$'){$settings[$matches[1]]=$matches[2].Trim()}
}
if($settings.OCR_ENGINE -notin @('deepdoc','paddleocr-vl')){throw 'Install.ps1로 엔진을 먼저 설치하십시오.'}
if($settings.OCR_ENGINE -eq 'deepdoc' -and $settings.OCR_DEEPDOC_GPU -notin @('true','false')){throw 'GPU 선택 기록이 없습니다. Install.ps1로 CPU/GPU 설치를 명시적으로 선택하십시오.'}
foreach($name in @('tls.crt','tls.key','device.token')){if(-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot "state\$name"))){throw '인증서·개인키·토큰이 없습니다. 설치 상태를 확인하십시오.'}}
if(-not $settings.OCR_CLIENT_IP -or -not $settings.OCR_CLIENT_IMAGE){throw '장치 IP/이미지 설정이 없습니다. Install.ps1로 설치 상태를 갱신하십시오.'}
$state=Join-Path $PSScriptRoot 'state'
& docker run --rm --mount "type=bind,source=$state,target=/state,readonly" --entrypoint /ragflow/.venv/bin/python $settings.OCR_CLIENT_IMAGE /opt/lig-ocr-client/certificates.py --host $settings.OCR_CLIENT_IP --validate
if($LASTEXITCODE -ne 0){throw '인증서·개인키·장치 토큰 검증 실패. 기존 파일을 보존하고 갱신 절차를 진행하십시오.'}
if($settings.OCR_PROJECT_NAME -notmatch '^lig-private-ocr-[a-f0-9]{12}$'){throw '개인 OCR 프로젝트 이름이 없습니다. Install.ps1로 설치 상태를 갱신하십시오.'}
$arguments=@('compose','--project-name',$settings.OCR_PROJECT_NAME,'--project-directory',$PSScriptRoot,'-f',(Join-Path $PSScriptRoot 'compose.yml'))
if($settings.OCR_ENGINE -eq 'deepdoc' -and $settings.OCR_DEEPDOC_GPU -eq 'true'){$arguments+=@('-f',(Join-Path $PSScriptRoot 'compose.gpu.yml'))}
if($settings.OCR_ENGINE -eq 'paddleocr-vl'){$arguments+=@('--profile','paddleocr-vl')}
& docker @arguments up -d --pull never
if($LASTEXITCODE -ne 0){throw '개인 OCR 시작 실패. 이미지·GPU 드라이버·Docker 로그를 확인하십시오.'}
