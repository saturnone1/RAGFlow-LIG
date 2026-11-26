param([string]$BaseUrl='http://127.0.0.1:42300', [switch]$SetDefaults)
$ErrorActionPreference='Stop'
function Read-PrivateValue([string]$Prompt) {
    $secure=Read-Host $Prompt -AsSecureString
    $pointer=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
    try { return [Runtime.InteropServices.Marshal]::PtrToStringBSTR($pointer) }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($pointer) }
}
$uri=[Uri]$BaseUrl
if ($uri.Scheme -notin @('http','https') -or $uri.UserInfo -or $uri.Query -or $uri.Fragment) { throw '올바른 RAGFlow 서버 URL을 입력하십시오.' }
$registry=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'company-models.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$headers=@{Authorization='Bearer '+(Read-PrivateValue '등록 대상 팀 소유자의 RAGFlow 개인 API 키')}
$gateway=Read-PrivateValue '사내 LLM gateway API 키'
$embedding=Read-PrivateValue '사내 임베딩 API 키'
function Invoke-ModelApi([string]$Path,[string]$Method='GET',$Body=$null) {
    $arguments=@{Uri=$BaseUrl.TrimEnd('/')+'/api/v1/'+$Path;Method=$Method;Headers=$headers;TimeoutSec=300}
    if ($null -ne $Body) { $arguments.ContentType='application/json; charset=utf-8'; $arguments.Body=[Text.Encoding]::UTF8.GetBytes(($Body|ConvertTo-Json -Depth 15 -Compress)) }
    try { $response=Invoke-RestMethod @arguments }
    catch { throw "모델 API 요청 실패: $Method $Path. 인증·DNS·서버 로그를 확인하십시오. 키와 응답 본문은 출력하지 않습니다." }
    if ($response.code -ne 0) { throw "모델 API 처리 실패: $Method $Path. UI에서 등록·검증 상태를 확인하십시오." }
    return $response.data
}
try {
    $providers=@(Invoke-ModelApi 'providers')
    foreach ($name in @($registry.models | Where-Object enabled | Select-Object -ExpandProperty provider -Unique)) {
        if (-not ($providers | Where-Object name -eq $name)) { Invoke-ModelApi 'providers' 'PUT' @{provider_name=$name} | Out-Null }
    }
    foreach ($model in @($registry.models | Where-Object enabled)) {
        $provider=[Uri]::EscapeDataString($model.provider)
        $instances=@(Invoke-ModelApi "providers/$provider/instances")
        if ($instances | Where-Object instance_name -eq $model.instance) { Write-Host "기존 설정 보존: $($model.instance)"; continue }
        $key=if ($model.credential -eq 'embedding') { $embedding } else { $gateway }
        $base=$model.base_url
        if ($model.type -eq 'ocr') {
            $key=@{paddleocr_api_url=$base;paddleocr_access_token=$key;paddleocr_algorithm=$model.algorithm;paddleocr_api_mode=$model.api_mode;paddleocr_direct_workers=2;paddleocr_direct_render_dpi=144;paddleocr_request_timeout=0}
            $base=''
        }
        $maxTokens=if($model.max_tokens){$model.max_tokens}else{8192}
        $body=@{instance_name=$model.instance;api_key=$key;base_url=$base;model_info=@(@{model_name=$model.model;model_type=@($model.type);max_tokens=$maxTokens})}
        Invoke-ModelApi "providers/$provider/instances" 'POST' $body | Out-Null
        Write-Host "등록 완료: $($model.instance)"
    }
    if ($SetDefaults) {
        $added=@(Invoke-ModelApi 'models')
        foreach ($target in @(@{instance='gemma-4-31B-it-raw_relay-default_think_off';type='chat'},@{instance='company-qwen3-embedding-8b';type='embedding'})) {
            $match=@($added | Where-Object instance_name -eq $target.instance)
            if ($match.Count -ne 1) { throw "기본 모델을 특정할 수 없습니다: $($target.instance)" }
            Invoke-ModelApi 'models/default' 'PATCH' @{model_type=$target.type;model_id=$match[0].model_id} | Out-Null
        }
    }
    Write-Host '완료. 모델 가중치는 다운로드하지 않았습니다. 회사 OCR/VL은 기본 비활성입니다. 개인 OCR은 본인 PC에서 별도로 설치·등록하십시오.'
} finally { $gateway=$null; $embedding=$null; $headers.Clear() }
